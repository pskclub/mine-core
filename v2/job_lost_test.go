package core

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lostRun is what a worker killed mid-run leaves behind: running, for ever.
func lostRun(id, job string, age time.Duration) *JobRun {
	at := time.Now().Add(-age)
	return &JobRun{
		ID: id, JobName: job, Queue: DefaultQueue, Status: RunRunning,
		IdemKey: "nightly", Attempt: 1, MaxAttempts: 1, WorkerID: "gone",
		ScheduledAt: at, StartedAt: &at, CreatedAt: at, UpdatedAt: at,
	}
}

// A pod that is OOM-killed never writes a final status. Until somebody edits
// the table the run stays running, and every trigger carrying the same IdemKey
// is answered with it instead of starting.
func TestRunner_closesARunWhoseWorkerDied(t *testing.T) {
	r, reg := newTestRunner(t)
	require.NoError(t, reg.Register(JobDef{Name: "sync", Timeout: time.Minute},
		func(c ICronjobContext) error { return nil }))
	require.NoError(t, r.Store().Create(context.Background(), lostRun("lost", "sync", time.Hour)))
	r.Start()

	done := waitRun(t, r, "lost")
	assert.Equal(t, RunFailed, done.Status)
	assert.NotNil(t, done.FinishedAt)
	require.NotNil(t, done.Error)
	assert.Equal(t, "JOB_WORKER_LOST", done.Error.Code)

	next, err := r.Trigger(context.Background(), "sync", nil, TriggerOptions{IdemKey: "nightly"})
	require.NoError(t, err)
	assert.NotEqual(t, "lost", next.ID, "the key is free again")
	assert.Equal(t, RunSucceeded, waitRun(t, r, next.ID).Status)
}
