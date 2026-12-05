package core

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTxRunner is newTestRunner on an App that also has a "default" DB, so a
// trigger can happen inside DBTransaction. The default in-memory store and
// queue keep queueSharesStore false: the enqueue is a separate step to defer.
func newTxRunner(t *testing.T, opts ...JobRunnerOption) (*JobRunner, IContext, *atomic.Int32) {
	t.Helper()
	app, ctx := newTxApp(t)
	reg := NewJobRegistry()
	r := NewJobRunner(app, reg, append([]JobRunnerOption{WithSlotBackoff(20 * time.Millisecond)}, opts...)...)
	t.Cleanup(func() {
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = r.Stop(sctx)
	})
	var runs atomic.Int32
	require.Nil(t, reg.Register(JobDef{Name: "mail"}, func(c ICronjobContext) error {
		runs.Add(1)
		return nil
	}))
	r.Start()
	return r, ctx, &runs
}

// stays reports whether cond stays false for d — the only way to show that
// something did not happen.
func stays(d time.Duration, cond func() bool) bool {
	deadline := time.After(d)
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-deadline:
			return true
		case <-tick.C:
			if cond() {
				return false
			}
		}
	}
}

func TestJobRunner_triggerInTxEnqueuesOnlyAfterCommit(t *testing.T) {
	r, ctx, runs := newTxRunner(t)

	err := DBTransaction(ctx, func(ctx IContext) IError {
		_, err := r.Trigger(ctx, "mail", nil)
		require.Nil(t, err)
		assert.True(t, stays(100*time.Millisecond, func() bool { return runs.Load() > 0 }),
			"a worker must not pick the run up before the transaction that created it commits")
		return nil
	})
	require.Nil(t, err)

	waitFor(t, 2*time.Second, "the run to execute after commit", func() bool { return runs.Load() == 1 })
}

func TestJobRunner_triggerInTxRolledBackNeverRuns(t *testing.T) {
	r, ctx, runs := newTxRunner(t)

	err := DBTransaction(ctx, func(ctx IContext) IError {
		_, err := r.Trigger(ctx, "mail", nil)
		require.Nil(t, err)
		return New(http.StatusUnprocessableEntity, "BUSINESS_RULE", "rejected")
	})
	require.NotNil(t, err)

	assert.True(t, stays(500*time.Millisecond, func() bool { return runs.Load() > 0 }),
		"a rolled-back transaction must not leave a job behind to run")
}

func TestJobRunner_replayInTxRolledBackNeverRuns(t *testing.T) {
	r, ctx, runs := newTxRunner(t)
	first, err := r.Trigger(ctx, "mail", nil)
	require.Nil(t, err)
	require.Equal(t, RunSucceeded, waitRun(t, r, first.ID).Status)

	err = DBTransaction(ctx, func(ctx IContext) IError {
		_, err := r.Replay(ctx, first.ID)
		require.Nil(t, err)
		return New(http.StatusUnprocessableEntity, "BUSINESS_RULE", "rejected")
	})
	require.NotNil(t, err)

	assert.True(t, stays(500*time.Millisecond, func() bool { return runs.Load() > 1 }),
		"Replay creates a run from the caller's ctx like Trigger, so a rollback must drop it too")
}

func TestJobRunner_triggerAndWaitInTxFailsFast(t *testing.T) {
	r, ctx, runs := newTxRunner(t)

	var got IError
	_ = DBTransaction(ctx, func(ctx IContext) IError {
		_, got = r.TriggerAndWait(ctx, "mail", nil)
		return nil
	})

	require.NotNil(t, got)
	assert.Equal(t, "JOB_WAIT_IN_TRANSACTION", got.GetCode())
	assert.Equal(t, http.StatusInternalServerError, got.GetStatus(), "calling it here is a programming error, not a client one")
	assert.Contains(t, got.GetMessage(), "commit", "the message must tell the caller to wait after commit")
	assert.True(t, stays(100*time.Millisecond, func() bool { return runs.Load() > 0 }),
		"the check comes before Trigger, so no run is created to execute later")
}

func TestJobRunner_triggerOutsideTxUnchanged(t *testing.T) {
	r, ctx, runs := newTxRunner(t)

	run, err := r.TriggerAndWait(ctx, "mail", nil)
	require.Nil(t, err)
	assert.Equal(t, RunSucceeded, run.Status, "outside a transaction TriggerAndWait must still wait for the outcome")

	_, err = r.Trigger(ctx, "mail", nil)
	require.Nil(t, err)
	waitFor(t, 2*time.Second, "the run to execute without any commit", func() bool { return runs.Load() == 2 })
}

// recordingQueue is the in-memory queue with every Enqueue recorded, so a test
// can show a run was never handed to a worker without waiting to see it not run.
// fail, when set, is returned instead of enqueueing.
type recordingQueue struct {
	IJobQueue
	fail IError

	mu       sync.Mutex
	enqueued []string
}

func newRecordingQueue() *recordingQueue { return &recordingQueue{IJobQueue: NewMemoryJobQueue()} }

func (q *recordingQueue) Enqueue(ctx context.Context, run *JobRun) IError {
	q.mu.Lock()
	q.enqueued = append(q.enqueued, run.ID)
	q.mu.Unlock()
	if q.fail != nil {
		return q.fail
	}
	return q.IJobQueue.Enqueue(ctx, run)
}

func (q *recordingQueue) runIDs() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]string(nil), q.enqueued...)
}

func TestJobRunner_triggerInRolledBackSavepointNeverEnqueued(t *testing.T) {
	q := newRecordingQueue()
	r, ctx, runs := newTxRunner(t, WithJobQueue(q))
	var kept, dropped *JobRun

	err := DBTransaction(ctx, func(ctx IContext) IError {
		var terr IError
		kept, terr = r.Trigger(ctx, "mail", nil)
		require.Nil(t, terr)
		spErr := DBSavepoint(ctx, func(ctx IContext) IError {
			dropped, terr = r.Trigger(ctx, "mail", nil)
			require.Nil(t, terr)
			return New(http.StatusConflict, "SP", "")
		})
		require.NotNil(t, spErr)
		return nil
	})
	require.Nil(t, err, "the savepoint contained its failure, so the outer transaction commits")

	// after-commit callbacks run before DBTransaction returns, so what was
	// enqueued is final here
	assert.Equal(t, []string{kept.ID}, q.runIDs(),
		"only the run created outside the rolled-back savepoint may reach a worker; %s belongs to writes that never happened", dropped.ID)
	waitFor(t, 2*time.Second, "the committed run to execute", func() bool { return runs.Load() == 1 })
}

func TestJobRunner_enqueueFailureAfterCommitIsLogged(t *testing.T) {
	q := newRecordingQueue()
	q.fail = New(http.StatusServiceUnavailable, "QUEUE_DOWN", "queue down")
	r, ctx, _ := newTxRunner(t, WithJobQueue(q))
	capture, lines := newCapture()
	var run *JobRun

	err := DBTransaction(logWrapCtx{IContext: ctx, log: capture}, func(ctx IContext) IError {
		var terr IError
		run, terr = r.Trigger(ctx, "mail", nil)
		require.Nil(t, terr, "inside a transaction the enqueue is deferred, so Trigger cannot know it will fail")
		return nil
	})

	require.Nil(t, err, "the transaction committed; a failed enqueue afterwards must not turn it into a failure")
	require.Equal(t, []string{run.ID}, q.runIDs(), "the enqueue must have been attempted after commit")
	errs := linesAt(lines, "error")
	require.Len(t, errs, 1, "the failure has no caller left to return to, so the log is the only trace of a run that will never execute")
	assert.Equal(t, "job enqueue after commit failed", errs[0].msg, "the message is what operators grep for")
	assert.Equal(t, run.ID, argMap(errs[0].args)["run_id"], "the line must name the stranded run so it can be replayed")
}

func TestJobRunner_triggerAndWaitOnEndedTxCtxFailsFast(t *testing.T) {
	r, ctx, _ := newTxRunner(t)
	var kept IContext
	require.Nil(t, DBTransaction(ctx, func(ctx IContext) IError { kept = ctx; return nil }))

	type result struct {
		run *JobRun
		err IError
	}
	done := make(chan result, 1)
	go func() {
		run, err := r.TriggerAndWait(kept, "mail", nil)
		done <- result{run, err}
	}()

	select {
	case got := <-done:
		require.NotNil(t, got.err)
		assert.Equal(t, "JOB_WAIT_IN_TRANSACTION", got.err.GetCode(),
			"a ctx kept from an ended transaction still carries it; its run would be dropped as never committed and the wait would never end")
		assert.Nil(t, got.run)
	case <-time.After(2 * time.Second):
		t.Fatal("TriggerAndWait on a stale transaction ctx must fail at once, not wait for a run that is never enqueued")
	}
}

// The default memory store sits outside the transaction, like a SQL store on
// another connection: its row survives the rollback.
func TestJobRunner_rollbackCancelsRunTheStoreKept(t *testing.T) {
	r, ctx, runs := newTxRunner(t)
	var run *JobRun

	err := DBTransaction(ctx, func(ctx IContext) IError {
		var terr IError
		run, terr = r.Trigger(ctx, "mail", nil, TriggerOptions{IdemKey: "order-1"})
		require.Nil(t, terr)
		return New(http.StatusUnprocessableEntity, "BUSINESS_RULE", "rejected")
	})
	require.NotNil(t, err)

	got, gerr := r.store.Get(ctx, run.ID)
	require.Nil(t, gerr, "the memory store keeps the row whatever the transaction does")
	assert.Equal(t, RunCanceled, got.Status, "left queued, the run would wait forever for an enqueue that was dropped with the rollback")
	assert.NotNil(t, got.FinishedAt, "a canceled run is finished")
	assert.Contains(t, got.CancelReason, "transaction", "the reason must tell an operator why a run they never canceled is canceled")

	again, terr := r.Trigger(ctx, "mail", nil, TriggerOptions{IdemKey: "order-1"})
	require.Nil(t, terr)
	assert.NotEqual(t, run.ID, again.ID, "a canceled run is not active, so the same IdemKey must create a run instead of returning the dead one")
	waitFor(t, 2*time.Second, "the retriggered run to execute", func() bool { return runs.Load() == 1 })
}

func TestJobRunner_panicInTxCancelsRunTheStoreKept(t *testing.T) {
	r, ctx, _ := newTxRunner(t)
	var run *JobRun

	assert.Panics(t, func() {
		_ = DBTransaction(ctx, func(ctx IContext) IError {
			var terr IError
			run, terr = r.Trigger(ctx, "mail", nil)
			require.Nil(t, terr)
			panic("boom")
		})
	})

	got, gerr := r.store.Get(ctx, run.ID)
	require.Nil(t, gerr)
	assert.Equal(t, RunCanceled, got.Status, "a panic rolls back like an error, so the run must not be left queued either")
}

func TestJobRunner_rolledBackSavepointCancelsRunAfterCommit(t *testing.T) {
	r, ctx, runs := newTxRunner(t)
	var kept, dropped *JobRun

	err := DBTransaction(ctx, func(ctx IContext) IError {
		var terr IError
		kept, terr = r.Trigger(ctx, "mail", nil)
		require.Nil(t, terr)
		_ = DBSavepoint(ctx, func(ctx IContext) IError {
			dropped, terr = r.Trigger(ctx, "mail", nil)
			require.Nil(t, terr)
			return New(http.StatusConflict, "SP", "")
		})
		got, gerr := r.store.Get(ctx, dropped.ID)
		require.Nil(t, gerr)
		assert.Equal(t, RunQueued, got.Status, "the cleanup waits for the transaction to end, so it never touches the database under this transaction's locks")
		return nil
	})
	require.Nil(t, err)

	got, gerr := r.store.Get(ctx, dropped.ID)
	require.Nil(t, gerr)
	assert.Equal(t, RunCanceled, got.Status, "the savepoint that created it rolled back, so it must never run nor wait as queued")
	assert.Equal(t, RunSucceeded, waitRun(t, r, kept.ID).Status, "the run outside the savepoint committed and must execute")
	assert.EqualValues(t, 1, runs.Load())
}

// rolledBackStore stands in for a store that writes inside the transaction:
// after the rollback its row is gone.
type rolledBackStore struct {
	IJobStore
	updates atomic.Int32
}

func (s *rolledBackStore) Get(ctx context.Context, id string) (*JobRun, IError) {
	return nil, ErrJobRunNotFound(id)
}

func (s *rolledBackStore) Update(ctx context.Context, run *JobRun) IError {
	s.updates.Add(1)
	return s.IJobStore.Update(ctx, run)
}

func TestJobRunner_rollbackLeavesStoreInTxAlone(t *testing.T) {
	store := &rolledBackStore{IJobStore: NewMemoryJobStore()}
	r, ctx, _ := newTxRunner(t, WithJobStore(store))
	capture, lines := newCapture()

	err := DBTransaction(logWrapCtx{IContext: ctx, log: capture}, func(ctx IContext) IError {
		_, terr := r.Trigger(ctx, "mail", nil)
		require.Nil(t, terr)
		return New(http.StatusUnprocessableEntity, "BUSINESS_RULE", "rejected")
	})
	require.NotNil(t, err)

	assert.Zero(t, store.updates.Load(), "a row that rolled back with the transaction has nothing left to finish")
	assert.Empty(t, linesAt(lines, "error"), "not finding the row is the expected outcome for a store inside the transaction, not a failure")
}
