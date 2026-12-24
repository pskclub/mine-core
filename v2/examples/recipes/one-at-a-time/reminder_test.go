package oneatatime

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
)

// #region pods
// pod starts a runner whose job reports in and then waits for finish.
func pod(t *testing.T, limiter core.ILimiter, started chan<- struct{}, finish <-chan struct{}) *core.JobRunner {
	t.Helper()
	runner, err := NewRunner(coretest.NewApp(t), core.NewJobRegistry(), core.WithJobLimiter(limiter))
	require.Nil(t, err)
	require.Nil(t, runner.Registry().Register(Definition(), func(core.ICronjobContext) error {
		started <- struct{}{}
		<-finish
		return nil
	}))
	runner.Start()
	t.Cleanup(func() { _ = runner.Stop(context.Background()) })
	return runner
}

func TestTwoPods_needOneSharedLimiter(t *testing.T) {
	shared := core.NewInProcessLimiter() // stands in for NewRedisLimiter
	for name, tc := range map[string]struct {
		a, b   core.ILimiter
		second core.RunStatus
	}{
		"each pod counts for itself": {core.NewInProcessLimiter(), core.NewInProcessLimiter(), core.RunSucceeded},
		"one limiter for both":       {shared, shared, core.RunSkipped},
	} {
		t.Run(name, func(t *testing.T) {
			started, finish := make(chan struct{}, 2), make(chan struct{})
			a, b := pod(t, tc.a, started, finish), pod(t, tc.b, started, finish)

			first, err := a.Trigger(t.Context(), JobName, nil)
			require.Nil(t, err)
			<-started // the first run is in progress and stays there

			second, err := b.Trigger(t.Context(), JobName, nil)
			require.Nil(t, err)
			if tc.second == core.RunSucceeded {
				<-started // the second one runs beside it
			} else {
				second, err = b.Wait(t.Context(), second.ID)
				require.Nil(t, err)
			}
			close(finish)

			first, err = a.Wait(t.Context(), first.ID)
			require.Nil(t, err)
			second, err = b.Wait(t.Context(), second.ID)
			require.Nil(t, err)
			assert.Equal(t, core.RunSucceeded, first.Status)
			assert.Equal(t, tc.second, second.Status)
		})
	}
}

// #endregion pods

// #region claim
func TestRemindOverdue_twoAtOnceSendOneMailEach(t *testing.T) {
	mailer := core.NewMemoryMailer()
	app := coretest.NewApp(t, coretest.WithAutoMigrate(&Invoice{}), coretest.WithAppOptions(core.WithMailer(mailer)))
	ctx := app.NewContext(t.Context(), core.ModeTest)
	if !coretest.IsPostgres() {
		db, err := ctx.DB().DB()
		require.NoError(t, err)
		db.SetMaxOpenConns(1) // every sqlite :memory: connection is a database of its own
	}
	now := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	for range 20 {
		inv := &Invoice{ID: utils.NewUUID(), Email: "a@example.com", DueAt: now.Add(-time.Hour)}
		require.Nil(t, repository.New[Invoice](ctx).Create(inv))
	}

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			_, err := RemindOverdue(app.NewContext(t.Context(), core.ModeCron), now)
			assert.Nil(t, err)
		})
	}
	wg.Wait()

	assert.Len(t, core.SentMail(mailer), 20)
}

// #endregion claim

// #region lease
func TestUploadFiles_stopsWhenTheLeaseRanOut(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithAppOptions(core.WithCache("default", core.NewMemoryCache())))

	var uploaded []string
	err := UploadFiles(ctx, 20*time.Millisecond, []string{"a.csv", "b.csv"}, func(name string) core.IError {
		uploaded = append(uploaded, name)
		// the first file takes longer than the lease, so somebody else gets in
		other, err := core.LockWait(ctx.Cache(), "partner-folder", time.Minute, time.Second)
		require.Nil(t, err)
		require.NotNil(t, other)
		return nil
	})

	require.ErrorIs(t, err, core.ErrLockLost)
	assert.Equal(t, []string{"a.csv"}, uploaded, "the second file is left to the new holder")
}

// #endregion lease
