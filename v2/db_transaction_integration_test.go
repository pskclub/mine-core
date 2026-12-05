//go:build integration

package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// sqlite cannot show what these need: postgres aborts the whole transaction on
// a failed statement until it rolls back to a savepoint, and enforces read-only.
//
//	TEST_DATABASE_URL=postgres://user:pass@127.0.0.1:5432/db?sslmode=disable make test-integration
func newPostgresTxApp(t *testing.T) (*App, IContext) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	cfg := &gorm.Config{TranslateError: true, SkipDefaultTransaction: true, Logger: gormlogger.Discard}

	// a schema per test, as coretest does: parallel runs and leftovers from a
	// crashed run cannot see each other's rows
	schema := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	admin, err := gorm.Open(postgres.Open(dsn), cfg)
	require.NoError(t, err, "postgres must be reachable at TEST_DATABASE_URL")
	require.NoError(t, admin.Exec(fmt.Sprintf(`CREATE SCHEMA %q`, schema)).Error)
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		admin.Exec(fmt.Sprintf(`DROP SCHEMA %q CASCADE`, schema))
		for _, g := range []*gorm.DB{db, admin} {
			if s, err := g.DB(); err == nil {
				_ = s.Close()
			}
		}
	})
	require.NoError(t, db.AutoMigrate(&txRow{}))

	e := mustEnv(t, map[string]string{"ENV": "test"})
	app, ierr := NewApp(e, WithLogger(NewLoggerTo(io.Discard, e)), WithSQL("default", db))
	require.Nil(t, ierr)
	return app, app.NewContext(context.Background())
}

func TestDBSavepoint_postgresAbortedStatementContained(t *testing.T) {
	app, ctx := newPostgresTxApp(t)
	var spErr IError

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{ID: 1, Name: "A"}).Error)
		spErr = DBSavepoint(ctx, func(ctx IContext) IError {
			if err := ctx.DB().Create(&txRow{ID: 1, Name: "dup"}).Error; errors.Is(err, gorm.ErrDuplicatedKey) {
				return New(409, "DUPLICATE", "")
			} else if err != nil {
				return ctx.NewError(err, dbTxError())
			}
			return nil
		})
		// postgres refuses every statement here unless the savepoint was rolled back to
		require.NoError(t, ctx.DB().Create(&txRow{ID: 2, Name: "B"}).Error)
		return nil
	})

	require.NotNil(t, spErr)
	assert.Equal(t, "DUPLICATE", spErr.GetCode(), "the unique violation must come back from the savepoint that hit it")
	assert.Nil(t, err, "a failed statement contained by a savepoint must not abort the outer transaction")
	assert.Equal(t, []string{"A", "B"}, txRowNames(t, app))
}

func TestDBTransaction_postgresTxOptionsReachBeginTx(t *testing.T) {
	app, ctx := newPostgresTxApp(t)

	err := DBTransaction(ctx, func(ctx IContext) IError {
		if err := ctx.DB().Create(&txRow{Name: "A"}).Error; err != nil {
			return ctx.NewError(err, dbTxError())
		}
		return nil
	}, WithDBTxOptions(sql.TxOptions{ReadOnly: true}))

	require.NotNil(t, err, "a write in a read-only transaction must fail, or the options never reached BeginTx")
	assert.Equal(t, "DATABASE_ERROR", err.GetCode())
	// matched on text so the test needs no direct pgx import (go.mod lists it indirect)
	cause := errors.Unwrap(err)
	require.NotNil(t, cause, "the driver error must stay reachable as the cause")
	assert.Contains(t, cause.Error(), "SQLSTATE 25006", "25006 is read_only_sql_transaction: only the ReadOnly option could have caused it")
	assert.EqualValues(t, 0, countTxRows(t, app))
}

func TestOutsideDBTransaction_writeSurvivesRollback(t *testing.T) {
	app, ctx := newPostgresTxApp(t)

	err := DBTransaction(ctx, func(ctx IContext) IError {
		require.NoError(t, ctx.DB().Create(&txRow{ID: 1, Name: "inside"}).Error)
		// an audit row of a failed attempt: must outlive the rollback below
		require.NoError(t, OutsideDBTransaction(ctx).DB().Create(&txRow{ID: 2, Name: "audit"}).Error)
		return New(409, "NOPE", "")
	})

	require.NotNil(t, err)
	assert.Equal(t, []string{"audit"}, txRowNames(t, app), "the outside write commits on its own connection; the inside one rolls back")
}

func TestDBTransaction_postgresIsolationReachesBeginTx(t *testing.T) {
	for _, tc := range []struct {
		level sql.IsolationLevel
		want  string
	}{
		{sql.LevelSerializable, "serializable"},
		{sql.LevelRepeatableRead, "repeatable read"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			_, ctx := newPostgresTxApp(t)
			var got string

			err := DBTransaction(ctx, func(ctx IContext) IError {
				if err := ctx.DB().Raw("SHOW transaction_isolation").Scan(&got).Error; err != nil {
					return ctx.NewError(err, dbTxError())
				}
				return nil
			}, WithDBTxOptions(sql.TxOptions{Isolation: tc.level}))

			require.Nil(t, err)
			// postgres defaults to read committed, so only the option could produce this
			assert.Equal(t, tc.want, got, "the requested isolation level must reach BeginTx")
		})
	}
}
