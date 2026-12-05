package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// DBTransaction runs fn in a SQL transaction on the "default" connection and
// hands fn a ctx that carries it: every ctx.DB() reached from that ctx — in fn,
// in the services fn calls, in a context app.NewContext(ctx) mints — writes
// inside the transaction, so services keep taking an IContext instead of a
// *gorm.DB threaded through every signature.
//
// fn returning nil commits; returning an error rolls back and the error comes
// back unchanged, so a business error keeps its code and status. A raw failure
// (begin, commit, a cancelled ctx) comes back as DATABASE_ERROR. A panic rolls
// back and is re-raised.
//
// The closure ctx is an IContext, not the caller's concrete type: assert it to
// IHTTPContext or IJobContext and the assertion fails — capture what you need
// from the outer ctx before calling. ctx.WithContext(context.Background())
// inside fn leaves the transaction, as does any connection other than
// "default" and any context belonging to a different App. Keeping the closure
// ctx past fn's return makes every query through it fail rather than write
// outside the transaction.
func DBTransaction(ctx IContext, fn func(ctx IContext) IError, opts ...DBTxOption) IError {
	if f := frameFrom(ctx); f != nil && f.tx.app == appFrom(ctx) {
		return joinDBTransaction(ctx, f, fn, len(opts) > 0)
	}
	cfg := dbTxConfig{}
	for _, o := range opts {
		o(&cfg)
	}
	db := ctx.DB()
	if db == nil {
		return ctx.NewError(errors.New("core: DBTransaction needs a \"default\" SQL connection"), dbTxError())
	}
	var txOpts []*sql.TxOptions
	if cfg.txOpts != nil {
		txOpts = append(txOpts, cfg.txOpts)
	}

	t := &dbTx{app: appFrom(ctx), outer: ctx, id: uuid.NewString(), begun: time.Now()}
	var frame *txFrame
	// in a defer, not only after Transaction returns: a panicking fn skips the
	// line after, and a ctx kept from that run must still refuse to write
	defer t.done.Store(true)
	committed := false
	// sealing before the callbacks makes a closure ctx they reach already stale.
	// Deferred so a panicking fn still runs the drop handlers: a job whose run
	// row sits outside the transaction must still be finished
	defer func() { t.finish(committed, frame.seal(t)) }()
	// set only when fn (or the check after it) decided to roll back, so a failed
	// COMMIT is not reported as a rollback
	var failed IError
	err := db.Transaction(func(tx *gorm.DB) error {
		// tx itself stays with GORM, which commits or rolls it back below; only
		// the guarded copy is handed out
		t.tx = guardTxHandle(tx)
		frame = &txFrame{tx: t}
		ctx.Log().Debug("db tx begin", "tx_id", t.id)
		if ierr := fn(newTxContext(ctx, frame)); !isNilIError(ierr) {
			failed = ierr
			return ierr
		}
		// fn returned nil, but a joined call failed and fn swallowed it: its
		// half-written rows are already in this transaction, so committing
		// would make them permanent behind a success the caller never earned
		if rerr := frame.rollbackError(); rerr != nil {
			// the cause is a joined call or a failed savepoint statement, so the
			// message must not name only one of them
			ctx.Log().Warn("db transaction rolled back: an inner step failed after fn returned nil", "tx_id", t.id, "code", rerr.GetCode())
			failed = rerr
			return rerr
		}
		return nil
	}, txOpts...)
	committed = err == nil
	if committed {
		ctx.Log().Debug("db tx commit", "tx_id", t.id, "duration", time.Since(t.begun))
	} else if failed != nil {
		// debug, not warn: a business error rolling back is the expected path
		ctx.Log().Debug("db tx rollback", "tx_id", t.id, "code", failed.GetCode())
	}
	return dbTxToIError(ctx, err)
}

// seal ends the transaction for AfterDBCommit under the frame's lock, so a
// callback registered from another goroutine either lands in cbs or is refused:
// none can slip in after the copy and be lost without a trace. frame is nil
// when BEGIN itself failed.
func (f *txFrame) seal(t *dbTx) []afterCommitCb {
	if f == nil {
		t.done.Store(true)
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t.done.Store(true)
	cbs := f.afterCommit
	f.afterCommit = nil
	return cbs
}

// afterCommitCb is one AfterDBCommit registration. drop, when set, runs instead
// of run once it is certain run never will (a rollback, a rolled-back
// savepoint, a registration on an ended transaction): the job runner uses it to
// finish a run row that lives outside the transaction and would otherwise wait
// as queued for an enqueue that is never coming.
type afterCommitCb struct {
	run  func(IContext)
	drop func(IContext)
}

// finish ends the transaction's callbacks: on commit the queued ones run, and
// every drop handler collected along the way runs either way. Drops from
// savepoints rolled back mid-transaction wait for this point, so a handler
// never touches the database while the transaction still holds its locks.
func (t *dbTx) finish(committed bool, cbs []afterCommitCb) {
	t.mu.Lock()
	t.ended = true
	dropped := t.dropped
	t.dropped = nil
	t.mu.Unlock()
	if committed {
		for _, cb := range cbs {
			t.call("after commit callback", cb.run)
		}
	} else {
		dropped = append(dropHandlers(cbs), dropped...)
	}
	for _, d := range dropped {
		t.call("after commit drop handler", d)
	}
}

// discard records the drop handlers of callbacks that will never run. Before
// finish they wait for it; after, nothing else will run them, so they run now.
func (t *dbTx) discard(cbs []afterCommitCb) {
	drops := dropHandlers(cbs)
	if len(drops) == 0 {
		return
	}
	t.mu.Lock()
	if !t.ended {
		t.dropped = append(t.dropped, drops...)
		t.mu.Unlock()
		return
	}
	t.mu.Unlock()
	for _, d := range drops {
		t.call("after commit drop handler", d)
	}
}

func dropHandlers(cbs []afterCommitCb) []func(IContext) {
	var out []func(IContext)
	for _, cb := range cbs {
		if cb.drop != nil {
			out = append(out, cb.drop)
		}
	}
	return out
}

// call runs fn on t.outer, not the closure ctx: that one is stale by now and
// every query through it fails. The callbacks are already a private copy, so
// one that opens a new transaction or calls AfterDBCommit cannot disturb the
// loop. A panic is logged rather than re-raised: the transaction has already
// ended, so the caller must still hear its outcome, and the callbacks after the
// broken one still have work to do.
func (t *dbTx) call(what string, fn func(IContext)) {
	defer func() {
		if r := recover(); r != nil {
			t.outer.Log().Error(what+" panicked", "tx_id", t.id, "panic", r)
		}
	}()
	fn(t.outer)
}

// joinDBTransaction runs fn on the transaction ctx already carries: no BEGIN and
// no savepoint, so a failure cannot undo only its own writes — it marks the
// frame rollback-only instead, and the outermost call rolls everything back
// even if the caller in between swallows the error. DBSavepoint is the way to
// keep the outer writes.
func joinDBTransaction(ctx IContext, f *txFrame, fn func(ctx IContext) IError, hadOpts bool) IError {
	// fn must not run: its writes would fail one by one with errTxEnded, and a
	// closure that does non-DB work first would have done it for nothing
	if f.tx.done.Load() {
		return dbTxToIError(ctx, errTxEnded)
	}
	// isolation and read-only cannot change in the middle of a transaction
	if hadOpts && ctx.ENV().IsDev() {
		ctx.Log().Warn("WithDBTxOptions ignored: DBTransaction joined the transaction already open on ctx", "tx_id", f.tx.id)
	}
	err := fn(ctx)
	if isNilIError(err) {
		return nil
	}
	f.markRollbackOnly(err)
	return err
}

// DBSavepoint runs fn so that its failure undoes only fn's own writes: inside a
// transaction it opens a savepoint, and fn returning an error (or a joined call
// in fn failing, even if fn swallows it) rolls back to that savepoint and the
// error comes back unchanged — the outer transaction carries on and can still
// commit. Outside a transaction it behaves as DBTransaction(ctx, fn).
//
// A panic rolls back to the savepoint and is re-raised.
func DBSavepoint(ctx IContext, fn func(ctx IContext) IError) IError {
	f := frameFrom(ctx)
	if f == nil || f.tx.app != appFrom(ctx) {
		return DBTransaction(ctx, fn)
	}
	t := f.tx
	if t.done.Load() {
		return dbTxToIError(ctx, errTxEnded)
	}
	t.mu.Lock()
	t.spSeq++
	name := fmt.Sprintf("sp_%d", t.spSeq)
	t.mu.Unlock()

	// Exec, not GORM's SavePoint/RollbackTo: the sqlite and sqlserver dialects
	// drop their errors, and a savepoint that silently did not happen would let
	// fn's failure be "contained" by nothing. So the statement text per dialect
	// is ours to pick. A failed savepoint statement leaves fn's writes, or the
	// database's view of them, in the parent — so the parent must not commit.
	save, rollbackTo, release := savepointSQL(t.tx.Dialector.Name())
	exec := func(stmt string) IError {
		if stmt == "" {
			return nil
		}
		db := t.handle(ctx)
		// unprepared, as GORM's own SavePoint sends it: MySQL cannot prepare
		// SAVEPOINT (error 1295), so under PrepareStmt every savepoint would fail
		// and doom the parent. handle cloned the statement, so the shared tx keeps
		// its wrapper.
		if p, ok := db.Statement.ConnPool.(*gorm.PreparedStmtTX); ok {
			db.Statement.ConnPool = p.Tx
		}
		if err := db.Exec(stmt + name).Error; err != nil {
			ierr := dbTxToIError(ctx, err)
			f.markRollbackOnly(ierr)
			return ierr
		}
		return nil
	}
	if ierr := exec(save); ierr != nil {
		return ierr
	}

	child := &txFrame{tx: t, parent: f}
	returned := false
	defer func() {
		if !returned {
			t.discard(child.close(frameRolledBack))
			_ = exec(rollbackTo)
		}
	}()
	err := fn(newTxContext(ctx, child))
	returned = true

	// the outermost call only checks its own frame, so a swallowed join failure
	// in this frame is answered here, by this savepoint, and goes no further
	if isNilIError(err) {
		err = child.rollbackError()
	}
	if !isNilIError(err) {
		// child.afterCommit is dropped with the frame: its writes never happened
		t.discard(child.close(frameRolledBack))
		if ierr := exec(rollbackTo); ierr != nil {
			return ierr
		}
		return err
	}
	if ierr := exec(release); ierr != nil {
		t.discard(child.close(frameRolledBack))
		return ierr
	}
	// closing and taking the callbacks in one step: one registered meanwhile on
	// the child ctx either made it into cbs or is redirected to the parent
	// through the same rules as AfterDBCommit: f itself may be a savepoint that
	// already ended (a kept ctx), and appending to its drained queue would lose
	// the callbacks without a trace
	for _, cb := range child.close(frameReleased) {
		f.enqueueAfterCommit(cb)
	}
	return nil
}

// close marks the savepoint frame ended and hands back what it had queued.
func (f *txFrame) close(state frameState) []afterCommitCb {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = state
	cbs := f.afterCommit
	f.afterCommit = nil
	return cbs
}

// enqueueAfterCommit queues fn on the frame its writes now belong to. A
// callback that cannot be tied to a transaction we know committed is dropped
// rather than run — a lost email is recoverable, one sent for rows that never
// committed is not.
func (f *txFrame) enqueueAfterCommit(cb afterCommitCb) {
	t := f.tx
	for fr := f; fr != nil; fr = fr.parent {
		fr.mu.Lock()
		// done is read under the lock seal takes, so this cannot interleave with
		// the copy that runs the callbacks
		if t.done.Load() {
			fr.mu.Unlock()
			t.outer.Log().Error("after commit callback dropped: registered on a ctx whose transaction already ended", "tx_id", t.id)
			t.discard([]afterCommitCb{cb})
			return
		}
		switch fr.state {
		case frameLive:
			fr.afterCommit = append(fr.afterCommit, cb)
			fr.mu.Unlock()
			return
		case frameRolledBack:
			fr.mu.Unlock()
			t.outer.Log().Warn("after commit callback dropped: registered on a savepoint that was rolled back", "tx_id", t.id)
			t.discard([]afterCommitCb{cb})
			return
		}
		// released: its writes are part of the parent now, so fn is too
		fr.mu.Unlock()
	}
}

// AfterDBCommit runs fn once the outermost transaction on ctx has committed, so
// a side effect (a mail, a message, a cache purge) cannot happen for rows that
// are then rolled back. Outside a transaction it runs fn immediately.
//
// fn gets the ctx from before the transaction began, not the closure ctx, and
// can open a transaction of its own. A callback registered inside a savepoint
// that is rolled back is dropped with it, one inside a released savepoint
// joins its parent, and one registered on a ctx whose transaction has already
// ended is dropped with an Error log. A panic in fn is logged, not
// re-raised; the commit stands. Callbacks run in registration order. A process
// that dies between commit and callback loses them: use an outbox for work that
// must not be lost.
func AfterDBCommit(ctx IContext, fn func(ctx IContext)) {
	if !deferAfterCommit(ctx, fn, nil) {
		fn(ctx)
	}
}

// deferAfterCommit is AfterDBCommit for callers that only hold a context.Context
// (the job runner), with onDrop run on the pre-transaction ctx once fn is
// certain never to run. It reports false, running neither, when ctx carries no
// transaction of its own App; a dropped callback counts as handled.
func deferAfterCommit(ctx context.Context, fn, onDrop func(IContext)) bool {
	f := frameFrom(ctx)
	if f == nil || f.tx.app != appFrom(ctx) {
		return false
	}
	f.enqueueAfterCommit(afterCommitCb{run: fn, drop: onDrop})
	return true
}

// OutsideDBTransaction returns the ctx from before the outermost transaction
// began, or ctx itself when it carries none, for a write that must survive a
// rollback (an audit row of a failed attempt).
//
// That write borrows another connection and commits on its own. It must not
// touch a row this transaction has locked: it would wait on its own caller
// until the lock timeout.
func OutsideDBTransaction(ctx IContext) IContext {
	if f := frameFrom(ctx); f != nil && f.tx.app == appFrom(ctx) {
		return f.tx.outer
	}
	return ctx
}

// savepointSQL returns the statement prefixes for a GORM dialector name. An
// empty release means the database has none and the savepoint simply lives on
// until the transaction ends: T-SQL and Oracle have no RELEASE SAVEPOINT, and
// sending it anyway would fail every successful savepoint and doom the parent.
func savepointSQL(dialect string) (save, rollbackTo, release string) {
	switch dialect {
	case "sqlserver":
		return "SAVE TRANSACTION ", "ROLLBACK TRANSACTION ", ""
	case "oracle":
		return "SAVEPOINT ", "ROLLBACK TO SAVEPOINT ", ""
	default: // postgres, mysql, sqlite
		return "SAVEPOINT ", "ROLLBACK TO SAVEPOINT ", "RELEASE SAVEPOINT "
	}
}

// markRollbackOnly records the failure that doomed the transaction. The first
// one wins: it is the cause, and later ones are usually its consequences.
func (f *txFrame) markRollbackOnly(err IError) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rollbackErr == nil {
		f.rollbackErr = err
	}
}

func (f *txFrame) rollbackError() IError {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rollbackErr
}

// InDBTransaction reports whether ctx carries an open transaction of its own
// App — whether ctx.DB() writes inside one.
func InDBTransaction(ctx IContext) bool {
	f := frameFrom(ctx)
	return f != nil && f.tx.app == appFrom(ctx) && !f.tx.done.Load()
}

// DBTxOption configures the transaction DBTransaction opens. It is ignored when
// the call joins a transaction already open on ctx.
type DBTxOption func(*dbTxConfig)

type dbTxConfig struct {
	txOpts *sql.TxOptions
}

// WithDBTxOptions sets the isolation level and read-only flag passed to BeginTx.
func WithDBTxOptions(o sql.TxOptions) DBTxOption {
	return func(c *dbTxConfig) { c.txOpts = &o }
}

var errTxEnded = errors.New("core: transaction context used after the transaction ended")

var errTxControlInsideDBTransaction = errors.New("core: Commit/Rollback on a DBTransaction handle; return from fn instead")

// guardTxHandle returns a copy of tx whose connection cannot end the
// transaction. Handing out tx as-is would expose the raw *sql.Tx: a service
// written for a plain ctx.DB() that does Begin/defer Rollback/Commit gets
// ErrInvalidTransaction from Begin, but GORM's Commit and Rollback ignore that
// error and end the caller's transaction anyway — the rows before it commit and
// every write after it fails, a half-written commit. The guard still satisfies
// TxCommitter, so GORM's own Transaction on the handle keeps seeing "already in
// a transaction" and nests as a savepoint, which never calls Commit.
func guardTxHandle(tx *gorm.DB) *gorm.DB {
	// a Context in the Session clones the statement, so setting ConnPool on the
	// copy leaves the tx GORM commits untouched; a nil Context would skip the
	// clone and wrap the shared statement instead, hence the fallback
	stmtCtx := tx.Statement.Context
	if stmtCtx == nil {
		stmtCtx = context.Background()
	}
	g := tx.Session(&gorm.Session{Context: stmtCtx})
	// read before wrapping: GORM finds the pool of a raw *sql.Tx by reflection,
	// and ctx.DB().DB() (Stats, Ping) worked inside a transaction before the guard
	sqlDB, _ := tx.DB()
	switch pool := g.Statement.ConnPool.(type) {
	case *gorm.PreparedStmtTX:
		// guard inside the wrapper, not around it: GORM's SavePoint unwraps a
		// *PreparedStmtTX by type to send the statement unprepared (MySQL cannot
		// prepare SAVEPOINT), and a guard on the outside would hide it
		g.Statement.ConnPool = &gorm.PreparedStmtTX{Tx: &txGuard{Tx: pool.Tx, sqlDB: sqlDB}, PreparedStmtDB: pool.PreparedStmtDB}
	case gorm.Tx:
		g.Statement.ConnPool = &txGuard{Tx: pool, sqlDB: sqlDB}
	}
	// anything else is a custom pool GORM's BeginTx handed back; it is left as is
	// rather than wrapped in a guard that would drop methods it relies on
	return g
}

// txGuard is a pointer receiver on purpose: GORM's Commit calls
// reflect.ValueOf(committer).IsNil(), which panics on a struct value. It does
// not implement TxBeginner or ConnPoolBeginner, so Begin on the handle still
// fails with ErrInvalidTransaction.
type txGuard struct {
	gorm.Tx
	sqlDB *sql.DB
}

func (*txGuard) Commit() error   { return errTxControlInsideDBTransaction }
func (*txGuard) Rollback() error { return errTxControlInsideDBTransaction }

// GetDBConn keeps (*gorm.DB).DB() on the handle returning the pool, as it did
// on the raw *sql.Tx; a nil pool reports ErrInvalidDB as GORM would.
func (g *txGuard) GetDBConn() (*sql.DB, error) {
	if g.sqlDB == nil {
		return nil, gorm.ErrInvalidDB
	}
	return g.sqlDB, nil
}

type dbTxKey struct{}

// dbTx is one real database transaction, shared by every frame (outermost and
// savepoints) opened on it.
type dbTx struct {
	app   *App
	tx    *gorm.DB
	outer IContext
	id    string
	begun time.Time
	done  atomic.Bool
	// staleLogged keeps a ctx held by a runaway goroutine from writing one Error
	// line per query: the first line names the bug, the rest are noise.
	staleLogged atomic.Bool

	mu    sync.Mutex
	spSeq int
	// dropped holds drop handlers until finish; ended says finish has taken
	// them, so a later discard runs its handlers itself
	dropped []func(IContext)
	ended   bool
}

// txFrame is one level of nesting: the outermost transaction or a savepoint.
type txFrame struct {
	tx     *dbTx
	parent *txFrame

	mu          sync.Mutex
	rollbackErr IError
	afterCommit []afterCommitCb
	// state is only ever left by a savepoint frame; the outermost one ends
	// through dbTx.done
	state frameState
}

type frameState uint8

const (
	frameLive frameState = iota
	frameReleased
	frameRolledBack
)

func frameFrom(ctx context.Context) *txFrame {
	if ctx == nil {
		return nil
	}
	f, _ := ctx.Value(dbTxKey{}).(*txFrame)
	return f
}

// handle binds the transaction to ctx. Once the transaction has ended it hands
// out a handle whose every query fails: falling back to the pool instead would
// turn a ctx kept in a goroutine into silent writes outside any transaction.
func (t *dbTx) handle(ctx context.Context) *gorm.DB {
	db := t.tx.WithContext(ctx)
	if t.done.Load() {
		if t.staleLogged.CompareAndSwap(false, true) {
			t.outer.Log().Error(errTxEnded.Error(), "tx_id", t.id)
		}
		_ = db.AddError(errTxEnded)
	}
	return db
}

// txContext wraps the caller's IContext rather than calling its WithContext:
// jobContext and httpContext do not override WithContext, so that would hand
// fn a bare coreContext and lose the run's captured Log(). Embedding keeps
// every method of the caller's wrapper; only the context plumbing and the
// default connection are redirected.
type txContext struct {
	IContext
	ctx   context.Context
	frame *txFrame
}

func newTxContext(parent IContext, f *txFrame) *txContext {
	return &txContext{IContext: parent, ctx: context.WithValue(parent, dbTxKey{}, f), frame: f}
}

func (t *txContext) Deadline() (time.Time, bool) { return t.ctx.Deadline() }
func (t *txContext) Done() <-chan struct{}       { return t.ctx.Done() }
func (t *txContext) Err() error                  { return t.ctx.Err() }
func (t *txContext) Value(key any) any           { return t.ctx.Value(key) }

// Log tags the line with the transaction id. The embedded ctx's logger is bound
// to the context from before the transaction, which carries no frame, so the
// id has to be added here; With rather than rebinding keeps a wrapper's own
// logger (a job run's captured log) in charge of where the line goes. A parent
// that already carries a frame (a savepoint's ctx, a context minted inside the
// transaction) tags its own lines, and tagging again would repeat the key.
func (t *txContext) Log() ILogger {
	if frameFrom(t.IContext) != nil {
		return t.IContext.Log()
	}
	return t.IContext.Log().With("tx_id", t.frame.tx.id)
}

func (t *txContext) DB() *gorm.DB { return t.DBS(defaultConn) }

func (t *txContext) DBS(name string) *gorm.DB {
	if name == defaultConn {
		return t.frame.tx.handle(t.ctx)
	}
	return t.IContext.DBS(name)
}

// WithContext delegates to the wrapped ctx: one derived from the closure ctx
// keeps the frame through Value, while context.Background() deliberately
// escapes the transaction.
func (t *txContext) WithContext(ctx context.Context) IContext { return t.IContext.WithContext(ctx) }

// dbTxError is built per call: core cannot import errmsgs, and a shared
// package-level *Error would be global state every caller could mutate.
func dbTxError() *Error { return New(500, "DATABASE_ERROR", "database internal error") }

// dbTxToIError maps what GORM's Transaction returned. An IError came from fn
// and goes back as-is; anything else is a driver failure and is reported once
// through ctx.NewError. (http_server.go already owns the name toIError.)
func dbTxToIError(ctx IContext, err error) IError {
	if err == nil {
		return nil
	}
	var ie IError
	if errors.As(err, &ie) {
		return ie
	}
	return ctx.NewError(err, dbTxError())
}

// isNilIError catches a typed-nil *Error returned as IError, which compares
// non-nil and would otherwise roll back a closure that succeeded.
func isNilIError(e IError) bool {
	if e == nil {
		return true
	}
	v := reflect.ValueOf(e)
	return v.Kind() == reflect.Pointer && v.IsNil()
}
