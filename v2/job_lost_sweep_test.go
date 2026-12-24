package core

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Closing a run that is merely slow would report a failure that did not happen,
// so every doubt leaves it alone.
func TestRunner_closeLostRuns_leavesLiveRunsAlone(t *testing.T) {
	now := time.Now()
	for name, tc := range map[string]struct {
		opts []JobRunnerOption
		job  string
		edit func(*JobRun)
	}{
		"still inside its timeout": {job: "sync", edit: func(r *JobRun) {
			started := now.Add(-30 * time.Second)
			r.StartedAt = &started
		}},
		"reported progress a moment ago": {job: "sync", edit: func(r *JobRun) { r.UpdatedAt = now }},
		"claimed but not started yet": {job: "sync", edit: func(r *JobRun) {
			r.StartedAt, r.UpdatedAt = nil, now
		}},
		"a job this process does not know the timeout of": {job: "elsewhere"},
		"the sweep is off": {job: "sync", opts: []JobRunnerOption{WithLostRunGrace(-1)}},
	} {
		t.Run(name, func(t *testing.T) {
			r, reg := newTestRunner(t, tc.opts...)
			require.NoError(t, reg.Register(JobDef{Name: "sync", Timeout: time.Minute},
				func(c ICronjobContext) error { return nil }))
			run := lostRun("run", tc.job, time.Hour)
			if tc.edit != nil {
				tc.edit(run)
			}
			require.NoError(t, r.Store().Create(context.Background(), run))

			r.closeLostRuns(context.Background())

			got, err := r.Run(context.Background(), "run")
			require.NoError(t, err)
			assert.Equal(t, RunRunning, got.Status)
		})
	}
}

// A run somebody had already asked to stop did not fail; it stopped.
func TestRunner_closeLostRuns_honoursACancelRequest(t *testing.T) {
	r, reg := newTestRunner(t)
	require.NoError(t, reg.Register(JobDef{Name: "sync", Timeout: time.Minute},
		func(c ICronjobContext) error { return nil }))
	run := lostRun("run", "sync", time.Hour)
	asked := run.UpdatedAt
	run.CancelRequestedAt, run.CanceledBy = &asked, "alice"
	require.NoError(t, r.Store().Create(context.Background(), run))

	r.closeLostRuns(context.Background())

	got, err := r.Run(context.Background(), "run")
	require.NoError(t, err)
	assert.Equal(t, RunCanceled, got.Status)
	assert.Equal(t, "alice", got.CanceledBy)
}

// The store decides on the row as it is now, not on the copy the sweep read: a
// worker that turned out to be alive wins.
func TestMemoryJobStore_closeLostRun_isACompareAndSwap(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryJobStore()
	run := lostRun("run", "sync", time.Hour)
	require.NoError(t, store.Create(ctx, run))
	require.NoError(t, store.Update(ctx, run)) // the worker writes: updated_at is now

	verdict := run.clone()
	verdict.Status = RunFailed
	closed, err := store.(ILostRunStore).CloseLostRun(ctx, verdict, time.Now().Add(-time.Minute))
	require.NoError(t, err)
	assert.False(t, closed)
}
