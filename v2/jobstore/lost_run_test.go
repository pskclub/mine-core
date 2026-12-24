package jobstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/jobstore"
)

// The durable store is where this bites: the row outlives the pod that was
// killed, so the run is still running after the restart, and the one after.
func TestRepoStore_aRunLostInARestartIsClosed(t *testing.T) {
	app := sqliteApp(t)
	ctx := ctxT(t)
	store := jobstore.New(app)

	old := time.Now().Add(-time.Hour)
	lost := newRun("sync", func(r *core.JobRun) {
		r.Status, r.WorkerID = core.RunRunning, "gone"
		r.ScheduledAt, r.StartedAt, r.CreatedAt, r.UpdatedAt = old, &old, old, old
	})
	require.NoError(t, store.Create(ctx, lost))

	reg := core.NewJobRegistry()
	require.NoError(t, reg.Register(core.JobDef{Name: "sync", Timeout: time.Minute},
		func(c core.ICronjobContext) error { return nil }))
	runner := core.NewJobRunner(app, reg,
		core.WithJobStore(store),
		core.WithJobQueue(jobstore.NewQueue(app, jobstore.WithPollInterval(20*time.Millisecond))),
	)
	runner.Start()
	t.Cleanup(func() {
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = runner.Stop(stop)
	})

	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	done, err := runner.Wait(wait, lost.ID)
	require.NoError(t, err, "the run was never closed")
	assert.Equal(t, core.RunFailed, done.Status)
	assert.NotNil(t, done.FinishedAt)
	require.NotNil(t, done.Error)
	assert.Equal(t, "JOB_WORKER_LOST", done.Error.Code)
	assert.Equal(t, "gone", done.WorkerID, "which pod it was is the first question")
}
