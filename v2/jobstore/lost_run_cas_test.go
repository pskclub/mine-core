package jobstore_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
)

// Every replica looks for lost runs, and a worker may write while they do. The
// row decides, in one statement, so a run is closed once and never under a
// worker that is still alive.
func TestCloseLostRun_isACompareAndSwap(t *testing.T) {
	for _, b := range backends(t) {
		t.Run(b.name, func(t *testing.T) {
			ctx := ctxT(t)
			closer, ok := b.store.(core.ILostRunStore)
			require.True(t, ok)

			old := time.Now().Add(-time.Hour)
			idleSince := time.Now().Add(-time.Minute)
			create := func(opts ...func(*core.JobRun)) *core.JobRun {
				run := newRun("cas", append([]func(*core.JobRun){func(r *core.JobRun) {
					r.Status, r.StartedAt, r.CreatedAt, r.UpdatedAt = core.RunRunning, &old, old, old
				}}, opts...)...)
				require.NoError(t, b.store.Create(ctx, run))
				return run
			}
			verdict := func(run *core.JobRun) *core.JobRun {
				out := copyRun(run)
				now := time.Now()
				out.Status, out.FinishedAt = core.RunFailed, &now
				out.Error = &core.RunError{Code: "JOB_WORKER_LOST", Message: "gone"}
				return out
			}

			run := create()
			closed, err := closer.CloseLostRun(ctx, verdict(run), idleSince)
			require.NoError(t, err)
			assert.True(t, closed)
			got, err := b.store.Get(ctx, run.ID)
			require.NoError(t, err)
			assert.Equal(t, core.RunFailed, got.Status)
			require.NotNil(t, got.Error)
			assert.Equal(t, "JOB_WORKER_LOST", got.Error.Code)

			closed, err = closer.CloseLostRun(ctx, verdict(run), idleSince)
			require.NoError(t, err)
			assert.False(t, closed, "another replica already closed it")

			alive := create(func(r *core.JobRun) { r.UpdatedAt = time.Now() })
			closed, err = closer.CloseLostRun(ctx, verdict(alive), idleSince)
			require.NoError(t, err)
			assert.False(t, closed, "its worker wrote a moment ago")

			retried := create(func(r *core.JobRun) { r.Attempt = 2 })
			stale := verdict(retried)
			stale.Attempt = 1
			closed, err = closer.CloseLostRun(ctx, stale, idleSince)
			require.NoError(t, err)
			assert.False(t, closed, "the run moved on to its next attempt")
		})
	}
}
