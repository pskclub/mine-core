package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type txRow struct {
	ID   uint
	Name string
}

func (txRow) TableName() string { return "tx_rows" }

func openTxDB(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	// a file, not ":memory:": every pooled connection to ":memory:" is its own
	// empty database, and database/sql discards the connection a cancelled
	// transaction ran on — the count afterwards would find no table at all
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "tx.db")), &gorm.Config{
		TranslateError: true, SkipDefaultTransaction: true, Logger: gormlogger.Discard,
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if len(models) == 0 {
		models = []any{&txRow{}}
	}
	require.NoError(t, db.AutoMigrate(models...))
	return db
}

// newTxAppWith builds an App whose log goes nowhere: the tests that provoke 5xx
// or stale-ctx lines would otherwise print them into the test output. Tests that
// assert on a line wrap the ctx with a capturing logger instead.
func newTxAppWith(t *testing.T, env map[string]string, extra ...Option) (*App, IContext) {
	t.Helper()
	e := mustEnv(t, env)
	opts := append([]Option{WithLogger(NewLoggerTo(io.Discard, e)), WithSQL("default", openTxDB(t))}, extra...)
	app, ierr := NewApp(e, opts...)
	require.Nil(t, ierr)
	return app, app.NewContext(context.Background())
}

func newTxApp(t *testing.T) (*App, IContext) {
	t.Helper()
	return newTxAppWith(t, map[string]string{"ENV": "test"})
}

// countSavepoints counts SAVEPOINT statements on ctx's default connection;
// GORM sends them through the Raw callback whether issued by SavePoint or Exec.
func countSavepoints(t *testing.T, ctx IContext) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	require.NoError(t, ctx.DB().Callback().Raw().After("gorm:raw").Register("test:sp", func(db *gorm.DB) {
		if strings.HasPrefix(db.Statement.SQL.String(), "SAVEPOINT") {
			n.Add(1)
		}
	}))
	return &n
}

func countTxRows(t *testing.T, app *App) int64 {
	t.Helper()
	var n int64
	require.NoError(t, app.NewContext(context.Background()).DB().Model(&txRow{}).Count(&n).Error)
	return n
}

func TestDBTransaction_commitsEveryWriteMadeThroughClosureCtx(t *testing.T) {
	app, ctx := newTxApp(t)

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "a"}).Error)
		require.NoError(t, ctx.DB().Create(&txRow{Name: "b"}).Error)
		return nil
	})

	assert.Nil(t, err, "a closure that returns nil must commit")
	assert.EqualValues(t, 2, countTxRows(t, app), "both writes went through the closure ctx, so both must be committed")
}

func TestDBTransaction_businessErrorRollsBackAndComesBackUnchanged(t *testing.T) {
	app, ctx := newTxApp(t)
	taken := New(409, "TAKEN", "taken")

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "a"}).Error)
		return taken
	})

	assert.Same(t, taken, err, "a business error must reach the client as-is, not be re-wrapped as a database error")
	assert.Equal(t, 409, err.GetStatus(), "the status the service chose must survive the rollback")
	assert.EqualValues(t, 0, countTxRows(t, app), "an error from the closure must roll back its writes")
}

// A commit failure cannot be provoked on sqlite, so the mapper the commit path
// goes through is tested directly.
func TestDBTxToIError_rawErrorBecomesDatabaseError(t *testing.T) {
	_, ctx := newTxApp(t)
	boom := errors.New("boom")

	got := dbTxToIError(ctx, boom)
	require.NotNil(t, got)
	assert.Equal(t, "DATABASE_ERROR", got.GetCode(), "a driver error must not leak its own text as the error code")
	assert.Equal(t, 500, got.GetStatus(), "a driver failure is the server's fault")
	assert.True(t, errors.Is(got, boom), "the driver error must stay reachable as the cause for logs and Sentry")

	taken := New(409, "TAKEN", "")
	assert.Same(t, taken, dbTxToIError(ctx, taken), "an IError already says what went wrong and must pass through untouched")
	assert.Nil(t, dbTxToIError(ctx, nil), "no error must stay no error")
}

func TestDBTransaction_panicRollsBackAndRepanics(t *testing.T) {
	app, ctx := newTxApp(t)

	assert.PanicsWithValue(t, "boom", func() {
		_ = DBTransaction(ctx, func(ctx IContext) IError {
			require.NoError(t, ctx.DB().Create(&txRow{Name: "a"}).Error)
			panic("boom")
		})
	}, "a panic belongs to the caller; the transaction must not swallow it")
	assert.EqualValues(t, 0, countTxRows(t, app), "a panicking closure must not leave its writes committed")
}

func TestDBTransaction_typedNilIErrorCommits(t *testing.T) {
	app, ctx := newTxApp(t)

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "a"}).Error)
		var e *Error
		return e
	})

	assert.Nil(t, err, "a typed-nil *Error means success; treating it as a failure would roll back good work")
	assert.EqualValues(t, 1, countTxRows(t, app), "the write must be committed")
}

func TestDBTransaction_closureCtxIsInTransaction_outerIsNot(t *testing.T) {
	_, outer := newTxApp(t)
	var kept IContext

	err := DBTransaction(outer, func(ctx IContext) IError {
		kept = ctx
		assert.True(t, InDBTransaction(ctx), "the closure ctx carries the transaction")
		assert.False(t, InDBTransaction(outer), "the ctx the caller passed in must stay outside the transaction")
		return nil
	})

	require.Nil(t, err)
	assert.False(t, InDBTransaction(kept), "a transaction that has ended must not report itself as open")
}

func TestDBTransaction_ctxUsedAfterEndFailsInsteadOfWritingOutside(t *testing.T) {
	app, ctx := newTxApp(t)
	var kept IContext

	err := DBTransaction(ctx, func(ctx IContext) IError {
		kept = ctx
		return nil
	})
	require.Nil(t, err)

	writeErr := kept.DB().Create(&txRow{Name: "late"}).Error
	assert.ErrorIs(t, writeErr, errTxEnded, "a write through a stale tx ctx must say why it failed")
	assert.EqualValues(t, 0, countTxRows(t, app), "falling back to the pool would write outside any transaction, silently")
}

func TestDBTransaction_otherAppIgnoresFrame(t *testing.T) {
	appA, ctxA := newTxApp(t)
	appB, _ := newTxApp(t)

	err := DBTransaction(ctxA, func(ctx IContext) IError {
		ctxB := appB.NewContext(ctx)
		assert.False(t, InDBTransaction(ctxB), "a transaction belongs to its own App's connection only")
		require.NoError(t, ctxB.DB().Create(&txRow{Name: "b"}).Error)
		return New(409, "TAKEN", "taken")
	})

	require.NotNil(t, err)
	assert.EqualValues(t, 1, countTxRows(t, appB), "App B wrote through its own pool, outside A's transaction, so A's rollback must not touch it")
	assert.EqualValues(t, 0, countTxRows(t, appA), "nothing was written to A")
}

func TestDBTransaction_cancelledCtxRollsBack(t *testing.T) {
	app, _ := newTxApp(t)
	cctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	called := false

	err := DBTransaction(app.NewContext(cctx), func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "a"}).Error)
		AfterDBCommit(ctx, func(IContext) { called = true })
		cancel()
		_ = ctx.DB().Create(&txRow{Name: "b"}).Error
		return nil
	})

	require.NotNil(t, err, "a commit after the ctx is cancelled must not report success")
	assert.Equal(t, "DATABASE_ERROR", err.GetCode(), "a cancelled commit is a raw driver error and must be mapped")
	assert.EqualValues(t, 0, countTxRows(t, app), "cancelling the ctx must roll the transaction back")
	// fn returned nil, so only the failed COMMIT stands between the callback and
	// running: a side effect for rows that never committed cannot be taken back
	assert.False(t, called, "a failed commit must not run the callbacks fn registered")
}

func TestDBTransaction_newContextFromClosureCtxJoins(t *testing.T) {
	app, ctx := newTxApp(t)

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, app.NewContext(ctx).DB().Create(&txRow{Name: "a"}).Error)
		return New(409, "TAKEN", "taken")
	})

	require.NotNil(t, err)
	assert.EqualValues(t, 0, countTxRows(t, app), "a context minted from the closure ctx (as jobstore does) must write inside the transaction")
}

type logWrapCtx struct {
	IContext
	log ILogger
}

func (w logWrapCtx) Log() ILogger { return w.log }

func TestDBTransaction_wrapperMethodsSurvive(t *testing.T) {
	_, ctx := newTxApp(t)
	capture, lines := newCapture()

	err := DBTransaction(logWrapCtx{IContext: ctx, log: capture}, func(ctx IContext) IError {
		ctx.Log().Info("x")
		return nil
	})

	require.Nil(t, err)
	got := linesAt(lines, "info")
	require.Len(t, got, 1, "the wrapper's logger (a job run's captured log) must still be the one the closure writes to")
	assert.Equal(t, "x", got[0].msg)
}

func TestDBTransaction_noDefaultDB(t *testing.T) {
	e := mustEnv(t, map[string]string{"ENV": "test"})
	app, ierr := NewApp(e, WithLogger(NewLoggerTo(io.Discard, e)))
	require.Nil(t, ierr)
	called := false

	err := DBTransaction(app.NewContext(context.Background()), func(ctx IContext) IError {
		called = true
		return nil
	})

	require.NotNil(t, err, "a transaction with no database to run on must fail, not pretend to succeed")
	assert.Equal(t, "DATABASE_ERROR", err.GetCode())
	assert.False(t, called, "fn must not run when its writes would have nowhere to go")
}

func TestDBS_outsideTransactionUnchanged(t *testing.T) {
	_, ctx := newTxApp(t)

	assert.IsType(t, &sql.DB{}, ctx.DB().Statement.ConnPool, "outside a transaction DB() must keep handing out the pool, as it did before")
}

func TestDBTransaction_nestedJoinsWithoutSavepoint(t *testing.T) {
	app, ctx := newTxApp(t)
	savepoints := countSavepoints(t, ctx)

	err := DBTransaction(ctx, func(ctx IContext) IError {
		if err := DBTransaction(ctx, func(ctx IContext) IError {
			require.NoError(t, ctx.DB().Create(&txRow{Name: "inner"}).Error)
			return nil
		}); err != nil {
			return err
		}
		require.NoError(t, ctx.DB().Create(&txRow{Name: "outer"}).Error)
		return nil
	})

	require.Nil(t, err)
	assert.EqualValues(t, 2, countTxRows(t, app), "inner and outer commit together")
	assert.EqualValues(t, 0, savepoints.Load(), "joining must not open a savepoint: that is DBSavepoint's job")
}

func TestDBTransaction_nestedErrorReturnedRollsBackAll(t *testing.T) {
	app, ctx := newTxApp(t)

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "outer"}).Error)
		return DBTransaction(ctx, func(ctx IContext) IError {
			require.NoError(t, ctx.DB().Create(&txRow{Name: "inner"}).Error)
			return New(400, "INNER", "")
		})
	})

	require.NotNil(t, err)
	assert.Equal(t, "INNER", err.GetCode(), "the inner business error must reach the caller")
	assert.EqualValues(t, 0, countTxRows(t, app), "one transaction means one rollback for inner and outer alike")
}

func TestDBTransaction_swallowedNestedErrorStillRollsBack(t *testing.T) {
	app, ctx := newTxApp(t)
	capture, lines := newCapture()
	innerErr := New(400, "INNER", "")

	err := DBTransaction(logWrapCtx{IContext: ctx, log: capture}, func(ctx IContext) IError {
		_ = DBTransaction(ctx, func(ctx IContext) IError {
			require.NoError(t, ctx.DB().Create(&txRow{Name: "half"}).Error)
			return innerErr
		})
		require.NoError(t, ctx.DB().Create(&txRow{Name: "outer"}).Error)
		return nil
	})

	require.NotNil(t, err, "a swallowed joined failure must not turn into success")
	assert.Same(t, innerErr, err, "the caller must learn what actually failed")
	assert.EqualValues(t, 0, countTxRows(t, app), "a joined call that failed must not let its half-written rows commit")
	var warns []capturedLine
	for _, l := range *lines {
		if l.level == "warn" {
			warns = append(warns, l)
		}
	}
	require.Len(t, warns, 1, "the swallowed error must leave one trace, or the rollback looks like a framework bug")
	assert.Contains(t, warns[0].msg, "rolled back")
	attrs := argMap(warns[0].args)
	assert.Equal(t, "INNER", attrs["code"], "the line must name the swallowed error, or nobody can tell which step doomed the transaction")
	assert.NotEmpty(t, attrs["tx_id"], "the line must carry the tx id to tie it to the transaction's other lines")
}

// argMap turns slog-style key/value args into a map for asserting on attributes.
func argMap(args []any) map[string]any {
	m := map[string]any{}
	for i := 0; i+1 < len(args); i += 2 {
		if k, ok := args[i].(string); ok {
			m[k] = args[i+1]
		}
	}
	return m
}

func TestDBTransaction_returnedErrorWinsOverRollbackOnly(t *testing.T) {
	_, ctx := newTxApp(t)
	outerErr := New(409, "OUTER", "")

	err := DBTransaction(ctx, func(ctx IContext) IError {
		_ = DBTransaction(ctx, func(ctx IContext) IError { return New(400, "INNER", "") })
		return outerErr
	})

	assert.Same(t, outerErr, err, "an error fn returns itself is the caller's chosen answer; rollback-only only fills the gap when fn returns nil")
}

func TestTxFrame_markRollbackOnlyKeepsFirst(t *testing.T) {
	f := &txFrame{}
	first, second := New(400, "FIRST", ""), New(400, "SECOND", "")

	f.markRollbackOnly(first)
	f.markRollbackOnly(second)

	assert.Same(t, first, f.rollbackError(), "the first failure is the cause; later ones are consequences")
}

func TestDBTransaction_nestedOptsIgnored(t *testing.T) {
	app, ctx := newTxAppWith(t, map[string]string{"ENV": "dev"})
	capture, lines := newCapture()

	err := DBTransaction(logWrapCtx{IContext: ctx, log: capture}, func(ctx IContext) IError {
		return DBTransaction(ctx, func(ctx IContext) IError {
			require.NoError(t, ctx.DB().Create(&txRow{Name: "a"}).Error)
			return nil
		}, WithDBTxOptions(sql.TxOptions{ReadOnly: true}))
	})

	require.Nil(t, err, "a read-only request cannot apply mid-transaction, so it must not make the write fail")
	assert.EqualValues(t, 1, countTxRows(t, app))
	require.Len(t, linesAt(lines, "warn"), 1, "dev must hear that the option was dropped")
}

func TestDBTransaction_nestedOptsQuietOutsideDev(t *testing.T) {
	app, ctx := newTxAppWith(t, map[string]string{"ENV": "prod"})
	capture, lines := newCapture()

	err := DBTransaction(logWrapCtx{IContext: ctx, log: capture}, func(ctx IContext) IError {
		return DBTransaction(ctx, func(ctx IContext) IError {
			require.NoError(t, ctx.DB().Create(&txRow{Name: "a"}).Error)
			return nil
		}, WithDBTxOptions(sql.TxOptions{ReadOnly: true}))
	})

	require.Nil(t, err)
	assert.EqualValues(t, 1, countTxRows(t, app))
	assert.Empty(t, linesAt(lines, "warn"), "the warning is a dev hint; in production it would repeat on every request through a shared service")
}

func TestDBTransaction_endedCtxDoesNotRunFn(t *testing.T) {
	_, ctx := newTxApp(t)
	var kept IContext
	require.Nil(t, DBTransaction(ctx, func(ctx IContext) IError { kept = ctx; return nil }))
	called := false

	err := DBTransaction(kept, func(ctx IContext) IError { called = true; return nil })

	require.NotNil(t, err)
	assert.Equal(t, "DATABASE_ERROR", err.GetCode(), "using a dead transaction is a bug of ours, not the client's")
	assert.True(t, errors.Is(err, errTxEnded), "the cause must say the transaction had ended")
	assert.False(t, called, "fn must not run against a transaction that can no longer take its writes")
}

func TestDBTransaction_staleCtxLogsOncePerTransaction(t *testing.T) {
	_, ctx := newTxApp(t)
	capture, lines := newCapture()
	var kept IContext
	require.Nil(t, DBTransaction(logWrapCtx{IContext: ctx, log: capture}, func(ctx IContext) IError { kept = ctx; return nil }))

	_ = kept.DB()
	_ = kept.DB()

	var errs []capturedLine
	for _, l := range *lines {
		if l.level == "error" {
			errs = append(errs, l)
		}
	}
	require.Len(t, errs, 1, "a goroutine hammering a dead ctx must not write one Error line per query")
	require.Len(t, errs[0].args, 2)
	assert.Equal(t, "tx_id", errs[0].args[0])
	assert.NotEmpty(t, errs[0].args[1], "the line must carry the tx id to find the transaction it belonged to")
}

func TestDBTransaction_ctxFromPanickingClosureFailsAfterwards(t *testing.T) {
	app, ctx := newTxApp(t)
	var kept IContext

	require.Panics(t, func() {
		_ = DBTransaction(ctx, func(ctx IContext) IError {
			kept = ctx
			panic("boom")
		})
	})

	require.NotNil(t, kept)
	assert.ErrorIs(t, kept.DB().Create(&txRow{Name: "late"}).Error, errTxEnded, "a panic skips the code after Transaction, but the ctx must still be dead")
	assert.EqualValues(t, 0, countTxRows(t, app), "nothing may be written outside the rolled-back transaction")
}

func TestDBTransaction_otherConnectionStaysOutside(t *testing.T) {
	app, ctx := newTxAppWith(t, map[string]string{"ENV": "test"}, WithSQL("other", openTxDB(t)))

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "default"}).Error)
		require.NoError(t, ctx.DBS("other").Create(&txRow{Name: "other"}).Error)
		return New(409, "TAKEN", "")
	})

	require.NotNil(t, err)
	var other int64
	require.NoError(t, app.NewContext(context.Background()).DBS("other").Model(&txRow{}).Count(&other).Error)
	assert.EqualValues(t, 1, other, "the transaction covers the default connection only, so the other write must survive the rollback")
	assert.EqualValues(t, 0, countTxRows(t, app), "the default write was inside the transaction")
}

func txRowNames(t *testing.T, app *App) []string {
	t.Helper()
	var names []string
	require.NoError(t, app.NewContext(context.Background()).DB().Model(&txRow{}).Order("id").Pluck("name", &names).Error)
	return names
}

func TestDBSavepoint_innerFailureContained(t *testing.T) {
	app, ctx := newTxApp(t)
	var spErr IError

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "A"}).Error)
		spErr = DBSavepoint(ctx, func(ctx IContext) IError {
			require.NoError(t, ctx.DB().Create(&txRow{Name: "B"}).Error)
			return New(400, "SP", "")
		})
		return nil
	})

	require.NotNil(t, spErr)
	assert.Equal(t, "SP", spErr.GetCode(), "the savepoint's own error must come back unchanged")
	assert.Nil(t, err, "a failure the savepoint contained must not doom the outer transaction")
	assert.Equal(t, []string{"A"}, txRowNames(t, app), "only the savepoint's writes are undone; the outer write commits")
}

func TestDBSavepoint_successReleasesAndCommitsWithOuter(t *testing.T) {
	app, ctx := newTxApp(t)
	savepoints := countSavepoints(t, ctx)

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "A"}).Error)
		return DBSavepoint(ctx, func(ctx IContext) IError {
			require.NoError(t, ctx.DB().Create(&txRow{Name: "B"}).Error)
			return nil
		})
	})

	require.Nil(t, err)
	assert.Equal(t, []string{"A", "B"}, txRowNames(t, app), "a released savepoint commits with the outer transaction")
	assert.EqualValues(t, 1, savepoints.Load(), "inside a transaction DBSavepoint must open exactly one savepoint")
}

func TestDBSavepoint_rollbackOnlyInsideIsContained(t *testing.T) {
	app, ctx := newTxApp(t)
	joinErr := New(400, "JOIN", "")
	var spErr IError

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "A"}).Error)
		spErr = DBSavepoint(ctx, func(ctx IContext) IError {
			_ = DBTransaction(ctx, func(ctx IContext) IError {
				require.NoError(t, ctx.DB().Create(&txRow{Name: "half"}).Error)
				return joinErr
			})
			return nil
		})
		return nil
	})

	assert.Same(t, joinErr, spErr, "a swallowed join failure inside the savepoint must still fail the savepoint")
	assert.Nil(t, err, "rollback-only belongs to the frame it happened in")
	assert.Equal(t, []string{"A"}, txRowNames(t, app), "the join's half-written row is undone with the savepoint; the outer row commits")
}

func TestDBSavepoint_outsideTransactionOpensOne(t *testing.T) {
	app, ctx := newTxApp(t)
	var inTx bool

	err := DBSavepoint(ctx, func(ctx IContext) IError {
		inTx = InDBTransaction(ctx)
		require.NoError(t, ctx.DB().Create(&txRow{Name: "A"}).Error)
		return nil
	})

	require.Nil(t, err)
	assert.True(t, inTx, "with no transaction to nest in, DBSavepoint must open one rather than run bare")
	assert.Equal(t, []string{"A"}, txRowNames(t, app))
}

func TestDBSavepoint_panicRollsBackToSavepointAndRepanics(t *testing.T) {
	app, ctx := newTxApp(t)

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "A"}).Error)
		assert.PanicsWithValue(t, "boom", func() {
			_ = DBSavepoint(ctx, func(ctx IContext) IError {
				require.NoError(t, ctx.DB().Create(&txRow{Name: "B"}).Error)
				panic("boom")
			})
		}, "a panic belongs to the caller; the savepoint must not swallow it")
		return nil
	})

	require.Nil(t, err)
	assert.Equal(t, []string{"A"}, txRowNames(t, app), "a caller that recovers must find the savepoint's writes already undone")
}

func TestDBSavepoint_endedCtxDoesNotRunFn(t *testing.T) {
	_, ctx := newTxApp(t)
	var kept IContext
	require.Nil(t, DBTransaction(ctx, func(ctx IContext) IError { kept = ctx; return nil }))
	called := false

	err := DBSavepoint(kept, func(ctx IContext) IError { called = true; return nil })

	require.NotNil(t, err)
	assert.Equal(t, "DATABASE_ERROR", err.GetCode(), "using a dead transaction is a bug of ours, not the client's")
	assert.True(t, errors.Is(err, errTxEnded), "the cause must say the transaction had ended")
	assert.False(t, called, "fn must not run against a transaction that can no longer take its writes")
}

func TestDBSavepoint_statementFailureDoomsParent(t *testing.T) {
	app, ctx := newTxApp(t)
	called := false
	var spErr IError

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "A"}).Error)
		// only the savepoint's ctx is cancelled, so SAVEPOINT fails while the
		// transaction itself stays usable
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		spErr = DBSavepoint(app.NewContext(cctx), func(ctx IContext) IError { called = true; return nil })
		return nil
	})

	require.NotNil(t, spErr)
	assert.Equal(t, "DATABASE_ERROR", spErr.GetCode(), "a failed SAVEPOINT is a driver failure")
	assert.False(t, called, "fn must not run without the savepoint that would contain it")
	assert.Same(t, spErr, err, "without a savepoint nothing is contained, so the outer transaction must roll back")
	assert.EqualValues(t, 0, countTxRows(t, app))
}

func TestDBSavepoint_afterCommitMovesToParentOnReleaseOnly(t *testing.T) {
	_, ctx := newTxApp(t)
	cb := afterCommitCb{run: func(IContext) {}}

	err := DBTransaction(ctx, func(ctx IContext) IError {
		parent := frameFrom(ctx)
		require.Nil(t, DBSavepoint(ctx, func(ctx IContext) IError {
			f := frameFrom(ctx)
			require.NotSame(t, parent, f, "the savepoint runs fn in a frame of its own")
			assert.Same(t, parent, f.parent)
			f.afterCommit = append(f.afterCommit, cb)
			return nil
		}))
		assert.Len(t, parent.afterCommit, 1, "a released savepoint's callbacks wait for the outer commit")

		require.NotNil(t, DBSavepoint(ctx, func(ctx IContext) IError {
			f := frameFrom(ctx)
			f.afterCommit = append(f.afterCommit, cb)
			return New(400, "SP", "")
		}))
		assert.Len(t, parent.afterCommit, 1, "a rolled-back savepoint's callbacks must be dropped: their writes never happened")
		return nil
	})

	require.Nil(t, err)
}

// Only sqlite and postgres run in CI, so the statements for the other drivers
// v2 ships are pinned here against the names their dialectors report.
func TestSavepointSQL_perDialect(t *testing.T) {
	for _, tc := range []struct{ dialect, save, rollbackTo, release string }{
		{"postgres", "SAVEPOINT ", "ROLLBACK TO SAVEPOINT ", "RELEASE SAVEPOINT "},
		{"mysql", "SAVEPOINT ", "ROLLBACK TO SAVEPOINT ", "RELEASE SAVEPOINT "},
		{"sqlite", "SAVEPOINT ", "ROLLBACK TO SAVEPOINT ", "RELEASE SAVEPOINT "},
		{"sqlserver", "SAVE TRANSACTION ", "ROLLBACK TRANSACTION ", ""},
		{"oracle", "SAVEPOINT ", "ROLLBACK TO SAVEPOINT ", ""},
	} {
		save, rollbackTo, release := savepointSQL(tc.dialect)
		assert.Equal(t, tc.save, save, "%s: the savepoint must open with the database's own syntax", tc.dialect)
		assert.Equal(t, tc.rollbackTo, rollbackTo, "%s: a failed savepoint must be undone with the database's own syntax", tc.dialect)
		assert.Equal(t, tc.release, release, "%s: a database without RELEASE must not be sent one, or every successful savepoint dooms the parent", tc.dialect)
	}
}

func linesAt(lines *[]capturedLine, level string) []capturedLine {
	var out []capturedLine
	for _, l := range *lines {
		if l.level == level {
			out = append(out, l)
		}
	}
	return out
}

func TestAfterDBCommit_runsAfterCommitWithCtxOutsideTx(t *testing.T) {
	app, ctx := newTxApp(t)
	var order []string
	var inTx []bool
	var seen []int64

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "a"}).Error)
		for _, name := range []string{"first", "second"} {
			AfterDBCommit(ctx, func(cb IContext) {
				order = append(order, name)
				inTx = append(inTx, InDBTransaction(cb))
				var n int64
				require.NoError(t, cb.DB().Model(&txRow{}).Count(&n).Error)
				seen = append(seen, n)
			})
		}
		assert.Empty(t, order, "a callback must wait for the commit")
		return nil
	})

	require.Nil(t, err)
	assert.Equal(t, []string{"first", "second"}, order, "callbacks must run in registration order")
	assert.Equal(t, []bool{false, false}, inTx, "the callback ctx must be the outer one, or its writes join a finished transaction")
	assert.Equal(t, []int64{1, 1}, seen, "the callback must see the committed row")
	assert.EqualValues(t, 1, countTxRows(t, app))
}

func TestAfterDBCommit_notRunOnRollback(t *testing.T) {
	_, ctx := newTxApp(t)
	called := false

	err := DBTransaction(ctx, func(ctx IContext) IError {
		AfterDBCommit(ctx, func(IContext) { called = true })
		return New(409, "NOPE", "")
	})

	require.NotNil(t, err)
	assert.False(t, called, "a side effect must not happen for rows that were rolled back")
}

func TestAfterDBCommit_droppedWithRolledBackSavepoint(t *testing.T) {
	_, ctx := newTxApp(t)
	capture, lines := newCapture()
	var ran []string
	var spCtx IContext

	err := DBTransaction(logWrapCtx{IContext: ctx, log: capture}, func(ctx IContext) IError {
		AfterDBCommit(ctx, func(IContext) { ran = append(ran, "outer") })
		_ = DBSavepoint(ctx, func(ctx IContext) IError {
			spCtx = ctx
			AfterDBCommit(ctx, func(IContext) { ran = append(ran, "inner") })
			return New(409, "NOPE", "")
		})
		// the savepoint is over; its writes are gone, so a late callback is too
		AfterDBCommit(spCtx, func(IContext) { ran = append(ran, "late") })
		return nil
	})

	require.Nil(t, err)
	assert.Equal(t, []string{"outer"}, ran, "only the callback outside the rolled-back savepoint may run")
	warns := linesAt(lines, "warn")
	require.Len(t, warns, 1, "dropping the late callback must leave a trace")
	assert.Contains(t, warns[0].msg, "rolled back", "the line must say why the callback never ran")
}

func TestAfterDBCommit_keptWithReleasedSavepoint(t *testing.T) {
	_, ctx := newTxApp(t)
	var ran []string
	var spCtx IContext

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.Nil(t, DBSavepoint(ctx, func(ctx IContext) IError {
			spCtx = ctx
			AfterDBCommit(ctx, func(IContext) { ran = append(ran, "inner") })
			return nil
		}))
		// the savepoint's writes belong to the parent now, so does a late callback
		AfterDBCommit(spCtx, func(IContext) { ran = append(ran, "late") })
		return nil
	})

	require.Nil(t, err)
	assert.Equal(t, []string{"inner", "late"}, ran, "a released savepoint's callbacks, early and late, commit with the parent")
}

func TestAfterDBCommit_droppedOnEndedTransactionCtx(t *testing.T) {
	_, ctx := newTxApp(t)
	capture, lines := newCapture()
	var kept IContext
	require.Nil(t, DBTransaction(logWrapCtx{IContext: ctx, log: capture}, func(ctx IContext) IError { kept = ctx; return nil }))
	called := false

	AfterDBCommit(kept, func(IContext) { called = true })

	assert.False(t, called, "neither run now nor later: this transaction cannot be proven committed by this ctx")
	errs := linesAt(lines, "error")
	require.Len(t, errs, 1, "the dropped callback must be reported")
	assert.Contains(t, errs[0].msg, "already ended", "the line must say why the callback never ran")
}

func TestAfterDBCommit_runsImmediatelyOutsideTx(t *testing.T) {
	_, ctx := newTxApp(t)
	var got IContext

	AfterDBCommit(ctx, func(cb IContext) { got = cb })

	assert.Same(t, ctx, got, "with no transaction there is nothing to wait for, and the callback gets the ctx it was given")
}

func TestAfterDBCommit_panicLoggedOthersStillRun(t *testing.T) {
	_, ctx := newTxApp(t)
	capture, lines := newCapture()
	ranSecond := false

	err := DBTransaction(logWrapCtx{IContext: ctx, log: capture}, func(ctx IContext) IError {
		AfterDBCommit(ctx, func(IContext) { panic("boom") })
		AfterDBCommit(ctx, func(IContext) { ranSecond = true })
		return nil
	})

	assert.Nil(t, err, "the transaction committed, so a broken callback must not turn it into a failure")
	assert.True(t, ranSecond, "one broken callback must not cancel the rest")
	errs := linesAt(lines, "error")
	require.Len(t, errs, 1, "the panic must leave exactly one trace, or it vanishes or double-reports")
	assert.Equal(t, "after commit callback panicked", errs[0].msg, "the message is what operators grep for")
}

func TestAfterDBCommit_callbackCanStartNewTransaction(t *testing.T) {
	app, ctx := newTxApp(t)
	var nested, inner []string

	err := DBTransaction(ctx, func(ctx IContext) IError {
		AfterDBCommit(ctx, func(cb IContext) {
			nested = append(nested, "start")
			// outer ctx: runs at once, and a new transaction is a real new one
			AfterDBCommit(cb, func(IContext) { inner = append(inner, "immediate") })
			assert.Nil(t, DBTransaction(cb, func(ctx IContext) IError {
				require.NoError(t, ctx.DB().Create(&txRow{Name: "from-callback"}).Error)
				return nil
			}))
		})
		return nil
	})

	require.Nil(t, err)
	assert.Equal(t, []string{"start"}, nested, "the callback must run exactly once")
	assert.Equal(t, []string{"immediate"}, inner, "on the outer ctx AfterDBCommit has no transaction to wait for, so it runs at once")
	assert.Equal(t, []string{"from-callback"}, txRowNames(t, app), "a transaction opened in a callback is a new one and must commit its write")
}

func TestDeferAfterCommit(t *testing.T) {
	_, ctx := newTxApp(t)
	_, otherCtx := newTxApp(t)
	called := 0

	assert.False(t, deferAfterCommit(ctx, func(IContext) { called++ }, nil), "outside a transaction it must decline, not run")
	assert.Zero(t, called, "declining must leave running fn to the caller")

	err := DBTransaction(ctx, func(ctx IContext) IError {
		assert.True(t, deferAfterCommit(ctx, func(IContext) { called++ }, nil), "inside a transaction it must accept the callback")
		// a ctx of another App carrying this frame must not be accepted
		foreign := otherCtx.WithContext(ctx)
		assert.False(t, deferAfterCommit(foreign, func(IContext) { called++ }, nil), "a transaction belongs to its own App only")
		assert.Zero(t, called, "the callback must wait for the commit")
		return nil
	})

	require.Nil(t, err)
	assert.Equal(t, 1, called, "only the accepted callback runs, once, after the commit")
}

func TestDeferAfterCommit_droppedCallbacksCountAsHandled(t *testing.T) {
	_, ctx := newTxApp(t)
	var spCtx, ended IContext
	called := 0
	var dropped []string

	require.Nil(t, DBTransaction(ctx, func(ctx IContext) IError {
		_ = DBSavepoint(ctx, func(ctx IContext) IError {
			spCtx = ctx
			return New(409, "NOPE", "")
		})
		ended = ctx
		assert.True(t, deferAfterCommit(spCtx, func(IContext) { called++ }, func(IContext) { dropped = append(dropped, "savepoint") }), "true, or the caller would run the side effect itself for writes that were rolled back")
		assert.Empty(t, dropped, "a drop handler must wait for the transaction to end: it may touch the database, which still holds this transaction's locks")
		return nil
	}))
	assert.Equal(t, []string{"savepoint"}, dropped, "the drop handler of a callback dropped mid-transaction runs once the transaction ends")
	assert.True(t, deferAfterCommit(ended, func(IContext) { called++ }, func(IContext) { dropped = append(dropped, "ended") }), "true, or the caller would run the side effect itself for a transaction it cannot prove committed")

	assert.Zero(t, called, "a dropped callback must never run")
	assert.Equal(t, []string{"savepoint", "ended"}, dropped, "nothing else will run the drop handler of a callback registered after the end, so it runs at once")
}

func TestAfterDBCommit_savepointOnReleasedSavepointCtxReachesLiveAncestor(t *testing.T) {
	_, ctx := newTxApp(t)
	var ran []string
	var spCtx IContext

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.Nil(t, DBSavepoint(ctx, func(ctx IContext) IError { spCtx = ctx; return nil }))
		require.Nil(t, DBSavepoint(spCtx, func(ctx IContext) IError {
			AfterDBCommit(ctx, func(IContext) { ran = append(ran, "nested") })
			return nil
		}))
		return nil
	})

	require.Nil(t, err)
	assert.Equal(t, []string{"nested"}, ran, "a savepoint opened on a released one commits into the live ancestor; its callbacks must not land in the drained queue")
}

func TestAfterDBCommit_savepointOnRolledBackSavepointCtxDropsWithWarn(t *testing.T) {
	_, ctx := newTxApp(t)
	capture, lines := newCapture()
	var ran []string
	var spCtx IContext

	err := DBTransaction(logWrapCtx{IContext: ctx, log: capture}, func(ctx IContext) IError {
		_ = DBSavepoint(ctx, func(ctx IContext) IError { spCtx = ctx; return New(409, "NOPE", "") })
		require.Nil(t, DBSavepoint(spCtx, func(ctx IContext) IError {
			AfterDBCommit(ctx, func(IContext) { ran = append(ran, "nested") })
			return nil
		}))
		return nil
	})

	require.Nil(t, err)
	assert.Empty(t, ran, "the parent savepoint's writes are gone, so a side effect merged into it must not happen")
	warns := linesAt(lines, "warn")
	require.Len(t, warns, 1, "the drop must be reported, not silent")
	assert.Contains(t, warns[0].msg, "rolled back", "the line must say why the callback never ran")
}

func TestOutsideDBTransaction_returnsOuterCtx(t *testing.T) {
	_, ctx := newTxApp(t)

	assert.Same(t, ctx, OutsideDBTransaction(ctx), "outside a transaction there is nothing to leave")
	require.Nil(t, DBTransaction(ctx, func(inner IContext) IError {
		require.True(t, InDBTransaction(inner))
		out := OutsideDBTransaction(inner)
		assert.False(t, InDBTransaction(out), "a write through it must not join the transaction it is meant to escape")
		assert.Same(t, ctx, out, "it must be the very ctx the transaction was opened on")
		return nil
	}))
}

// txLogApp builds an App whose every line reaches the returned tap, at the given
// LOG_LEVEL; the written output is discarded.
func txLogApp(t *testing.T, level string) (IContext, *collectTaps) {
	t.Helper()
	tap := &collectTaps{}
	_, ctx := newTxAppWith(t, map[string]string{"ENV": "test", "LOG_LEVEL": level}, WithLogTap(tap.tap))
	return ctx, tap
}

func TestDBTransaction_logLinesCarryTxID(t *testing.T) {
	ctx, tap := txLogApp(t, "info")

	require.Nil(t, DBTransaction(ctx, func(ctx IContext) IError {
		ctx.Log().Info("inside")
		require.Nil(t, DBSavepoint(ctx, func(ctx IContext) IError {
			ctx.Log().Info("in savepoint")
			return nil
		}))
		return nil
	}))
	ctx.Log().Info("outside")

	inside, ok := tap.find("inside")
	require.True(t, ok)
	id, _ := inside.Attrs["tx_id"].(string)
	assert.NotEmpty(t, id, "a line written inside a transaction must name it")
	sp, ok := tap.find("in savepoint")
	require.True(t, ok)
	assert.Equal(t, id, sp.Attrs["tx_id"], "a savepoint is part of the same transaction")
	outside, ok := tap.find("outside")
	require.True(t, ok)
	assert.NotContains(t, outside.Attrs, "tx_id", "a line outside the transaction must not claim one")
}

func TestDBTransaction_contextMintedInsideCarriesTxID(t *testing.T) {
	tap := &collectTaps{}
	app, _ := newTxAppWith(t, map[string]string{"ENV": "test"}, WithLogTap(tap.tap))

	require.Nil(t, DBTransaction(app.NewContext(context.Background()), func(ctx IContext) IError {
		app.NewContext(ctx).Log().Info("minted")
		return nil
	}))

	line, ok := tap.find("minted")
	require.True(t, ok)
	assert.NotEmpty(t, line.Attrs["tx_id"], "jobstore-style contexts minted from the closure ctx are inside the transaction")
}

func TestDBTransaction_debugLifecycleLines(t *testing.T) {
	ctx, tap := txLogApp(t, "debug")

	require.Nil(t, DBTransaction(ctx, func(ctx IContext) IError {
		return DBTransaction(ctx, func(ctx IContext) IError { return nil })
	}))
	require.NotNil(t, DBTransaction(ctx, func(ctx IContext) IError { return New(409, "TAKEN", "") }))

	count := func(msg string) (n int) {
		for _, e := range tap.entries {
			if e.Message == msg {
				n++
			}
		}
		return
	}
	assert.Equal(t, 2, count("db tx begin"), "one line per real transaction: a joined call is not one")
	commit, ok := tap.find("db tx commit")
	require.True(t, ok)
	assert.Contains(t, commit.Attrs, "duration")
	assert.Equal(t, 1, count("db tx commit"))
	rb, ok := tap.find("db tx rollback")
	require.True(t, ok)
	assert.Equal(t, "DEBUG", rb.Level, "a business error rolling back is expected, not a warning")
	assert.Equal(t, "TAKEN", rb.Attrs["code"])
	assert.NotEmpty(t, rb.Attrs["tx_id"])
}

func TestDBTransaction_lifecycleLinesStayQuietAtInfo(t *testing.T) {
	ctx, tap := txLogApp(t, "info")

	require.Nil(t, DBTransaction(ctx, func(ctx IContext) IError { return nil }))

	_, ok := tap.find("db tx begin")
	assert.False(t, ok, "lifecycle lines are debug detail")
}

func TestDBTransaction_failedSavepointStatementWarnsNeutrally(t *testing.T) {
	ctx, tap := txLogApp(t, "info")

	err := DBTransaction(ctx, func(ctx IContext) IError {
		// the parent is doomed by a savepoint statement, not by a joined call
		ctx.(*txContext).frame.markRollbackOnly(New(500, "DATABASE_ERROR", ""))
		return nil
	})

	require.NotNil(t, err)
	var msg string
	for _, e := range tap.entries {
		if e.Level == "WARN" {
			msg = e.Message
		}
	}
	assert.NotContains(t, msg, "joined call", "the cause may be a savepoint statement, so the line must not name only a joined call")
	assert.Contains(t, msg, "rolled back")
}

// A service written before DBTransaction existed opens its own transaction with
// ctx.DB().Begin(). Inside a DBTransaction that Begin fails, but GORM's Commit
// does not look at the error Begin left: on the raw handle it would commit the
// caller's transaction half-way and fail every write after it.
func TestDBTransaction_beginCommitOnHandleDoesNotEndOuterTx(t *testing.T) {
	run := func(t *testing.T, ctx IContext, result IError) IError {
		return DBTransaction(ctx, func(ctx IContext) IError {
			require.NoError(t, ctx.DB().Create(&txRow{Name: "a"}).Error)
			tx := ctx.DB().Begin()
			assert.ErrorIs(t, tx.Error, gorm.ErrInvalidTransaction, "there is no transaction to begin on a transaction handle")
			assert.Error(t, tx.Commit().Error, "Commit on the handle must refuse: only DBTransaction may end the transaction")
			require.NoError(t, ctx.DB().Create(&txRow{Name: "b"}).Error, "the transaction must still be open after the refused Commit")
			return result
		})
	}

	t.Run("fn fails", func(t *testing.T) {
		app, ctx := newTxApp(t)
		taken := New(409, "TAKEN", "taken")

		err := run(t, ctx, taken)

		assert.Same(t, taken, err, "the business error must come back unchanged")
		assert.EqualValues(t, 0, countTxRows(t, app), "a refused Commit must not have committed row a early: the rollback must take both rows")
	})

	t.Run("fn succeeds", func(t *testing.T) {
		app, ctx := newTxApp(t)

		err := run(t, ctx, nil)

		assert.Nil(t, err, "a refused Commit inside fn is not a failure of the transaction itself")
		assert.EqualValues(t, 2, countTxRows(t, app), "both rows were written in the still-open transaction and must commit together")
	})
}

func TestDBTransaction_rollbackOnHandleDoesNotEndOuterTx(t *testing.T) {
	app, ctx := newTxApp(t)

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "a"}).Error)
		assert.Error(t, ctx.DB().Rollback().Error, "Rollback on the handle must refuse: return an error from fn to roll back")
		require.NoError(t, ctx.DB().Create(&txRow{Name: "b"}).Error, "the transaction must still be open after the refused Rollback")
		return nil
	})

	assert.Nil(t, err, "a refused Rollback inside fn is not a failure of the transaction itself")
	assert.EqualValues(t, 2, countTxRows(t, app), "the refused Rollback must not have undone row a, and the commit keeps both")
}

// With PrepareStmt the transaction's pool is a *gorm.PreparedStmtTX, so the
// guard sits inside it. Every savepoint statement — GORM's nested Transaction
// and DBSavepoint alike — must still go out unprepared (MySQL cannot prepare
// SAVEPOINT), and Commit must still be refused.
func TestDBTransaction_guardHoldsWithPrepareStmt(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "tx.db")), &gorm.Config{
		PrepareStmt: true, SkipDefaultTransaction: true, Logger: gormlogger.Discard,
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&txRow{}))
	e := mustEnv(t, map[string]string{"ENV": "test"})
	app, ierr := NewApp(e, WithLogger(NewLoggerTo(io.Discard, e)), WithSQL("default", db))
	require.Nil(t, ierr)
	ctx := app.NewContext(context.Background())
	// sqlite accepts a prepared SAVEPOINT, so the outcome alone cannot show the
	// statement went out unprepared; the pool it ran on can. Every statement runs
	// on this goroutine, so a plain map is safe.
	pools := map[string]string{}
	require.NoError(t, db.Callback().Raw().Before("gorm:raw").Register("test:sp-pool", func(db *gorm.DB) {
		if sql := db.Statement.SQL.String(); strings.Contains(sql, "SAVEPOINT") {
			pools[sql] = fmt.Sprintf("%T", db.Statement.ConnPool)
		}
	}))

	txErr := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{Name: "a"}).Error)
		assert.Error(t, ctx.DB().Commit().Error, "the prepared-statement wrapper must not let Commit through to the real transaction")
		nested := ctx.DB().Transaction(func(tx *gorm.DB) error {
			require.NoError(t, tx.Create(&txRow{Name: "undone"}).Error)
			return errors.New("inner failure")
		})
		assert.Error(t, nested, "the nested failure must come back to the caller")
		require.Nil(t, DBSavepoint(ctx, func(ctx IContext) IError {
			require.NoError(t, ctx.DB().Create(&txRow{Name: "b"}).Error)
			return nil
		}), "a savepoint that does not prepare its statements must succeed")
		assert.IsType(t, &gorm.PreparedStmtTX{}, ctx.DB().Statement.ConnPool,
			"DBSavepoint unwraps a cloned statement: the shared handle must keep preparing the transaction's other statements")
		return nil
	})

	require.Nil(t, txErr)
	var n int64
	require.NoError(t, db.Model(&txRow{}).Count(&n).Error)
	assert.EqualValues(t, 2, n, "the nested call must have been a savepoint: only its row is undone, a and b commit")
	for _, sql := range []string{"SAVEPOINT sp_1", "RELEASE SAVEPOINT sp_1"} {
		assert.Equal(t, "*core.txGuard", pools[sql], "DBSavepoint must unwrap the prepared-statement pool for %q, as GORM's SavePoint does", sql)
	}
	gormSavepoints := 0
	for sql, pool := range pools {
		if strings.HasPrefix(sql, "SAVEPOINT ") && sql != "SAVEPOINT sp_1" {
			gormSavepoints++
			assert.Equal(t, "*core.txGuard", pool, "GORM must still find the prepared-statement wrapper to unwrap it for %q", sql)
		}
	}
	assert.Equal(t, 1, gormSavepoints, "the probe must have seen the nested Transaction's SAVEPOINT, or the check above proves nothing")
}

// ctx.DB().DB() inside a transaction reached the pool (for Stats, Ping) before
// the handle was guarded, and must keep doing so.
func TestDBTransaction_handleStillReachesSQLDB(t *testing.T) {
	_, ctx := newTxApp(t)
	want, err := ctx.DB().DB()
	require.NoError(t, err)

	txErr := DBTransaction(ctx, func(ctx IContext) IError {
		got, err := ctx.DB().DB()
		require.NoError(t, err, "the guard must not hide the pool behind the transaction")
		assert.Same(t, want, got, "the handle's DB() must be the default connection's pool")
		return nil
	})
	require.Nil(t, txErr)
}

// A callback runs after seal, so the closure ctx it captured is already stale:
// registering on it must be refused like any other ended ctx, not queued onto a
// list nobody will drain again.
func TestAfterDBCommit_staleClosureCtxFromCallbackIsDropped(t *testing.T) {
	_, ctx := newTxApp(t)
	capture, lines := newCapture()
	ranLate := false

	err := DBTransaction(logWrapCtx{IContext: ctx, log: capture}, func(inner IContext) IError {
		AfterDBCommit(inner, func(IContext) {
			AfterDBCommit(inner, func(IContext) { ranLate = true })
		})
		return nil
	})

	require.Nil(t, err)
	assert.False(t, ranLate, "the closure ctx's transaction has ended; a callback on it cannot be tied to a commit")
	errs := linesAt(lines, "error")
	require.Len(t, errs, 1, "the drop must be reported, or the side effect vanishes without a trace")
	assert.Contains(t, errs[0].msg, "already ended", "the line must say why the callback never ran")
}

// A *gorm.DB built without a Context would make Session skip the statement clone
// and wrap the very statement GORM later commits on.
func TestGuardTxHandle_nilStatementContextStillClones(t *testing.T) {
	db := openTxDB(t)
	tx := db.Begin()
	require.NoError(t, tx.Error)
	t.Cleanup(func() { tx.Rollback() })
	tx.Statement.Context = nil
	raw := tx.Statement.ConnPool

	g := guardTxHandle(tx)

	assert.IsType(t, &txGuard{}, g.Statement.ConnPool, "the handed-out copy must be guarded")
	assert.Same(t, raw, tx.Statement.ConnPool, "the tx GORM commits must keep its raw pool, or its own Commit is refused and the transaction never ends")
	assert.NotSame(t, tx.Statement, g.Statement, "the guard must land on a cloned statement")
}

func TestTxFrame_markRollbackOnlyConcurrentKeepsOne(t *testing.T) {
	f := &txFrame{}
	const n = 64
	errs := make([]IError, n)
	seen := make([]IError, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		errs[i] = New(400, fmt.Sprintf("E%d", i), "")
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			f.markRollbackOnly(errs[i])
			seen[i] = f.rollbackError()
		}()
	}
	close(start)
	wg.Wait()

	won := f.rollbackError()
	require.NotNil(t, won)
	assert.Contains(t, errs, won, "the stored cause must be one of the failures reported")
	for i := range n {
		assert.Same(t, won, seen[i], "goroutine %d saw a different cause: a later failure overwrote the first", i)
	}
}

func TestAfterDBCommit_concurrentRegistrationInsideTxRunsEachOnce(t *testing.T) {
	_, ctx := newTxApp(t)
	const n = 64
	var counts [n]atomic.Int32

	err := DBTransaction(ctx, func(ctx IContext) IError {
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				AfterDBCommit(ctx, func(IContext) { counts[i].Add(1) })
			}()
		}
		close(start)
		wg.Wait()
		for i := range n {
			assert.Zero(t, counts[i].Load(), "callback %d ran before the commit", i)
		}
		return nil
	})

	require.Nil(t, err)
	for i := range n {
		assert.EqualValues(t, 1, counts[i].Load(), "callback %d registered from a goroutine must run exactly once after commit", i)
	}
}
