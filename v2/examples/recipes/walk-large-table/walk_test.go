package walklargetable

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

var editedAt = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func articleID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

func seed(t *testing.T, ctx core.IContext, n int) {
	t.Helper()
	rows := make([]Article, 0, n)
	for i := 1; i <= n; i++ {
		rows = append(rows, Article{ID: articleID(i), Body: strings.Repeat("ก", 1500), UpdatedAt: editedAt})
	}
	require.Nil(t, repository.New[Article](ctx).CreateInBatches(rows, 100))
}

func quiet(int, string) {}

// #region resume
func TestWalk_resumesWhereItStopped(t *testing.T) {
	app := coretest.NewApp(t, coretest.WithAutoMigrate(&Article{}, &Checkpoint{}))
	ctx := app.NewContext(t.Context(), core.ModeTest)
	seed(t, ctx, 10)

	// the job is cancelled after the second batch of three
	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done, err := FillReadingMinutes(app.NewContext(runCtx, core.ModeCron), 3, func(percent int, message string) {
		if message == "6/10" {
			cancel()
		}
	})
	require.ErrorIs(t, err, context.Canceled) // the runner records this as canceled, not failed
	assert.EqualValues(t, 6, done)

	// a mark on a finished row shows whether the second run touches it again
	articles := repository.New[Article](ctx)
	require.Nil(t, articles.Where("id = ?", articleID(1)).Update("reading_minutes", 77))

	done, err = FillReadingMinutes(ctx, 3, quiet)
	require.Nil(t, err)
	assert.EqualValues(t, 10, done)

	filled, err := articles.Where("reading_minutes = ?", 2).Count()
	require.Nil(t, err)
	assert.EqualValues(t, 9, filled, "every article but the marked one")

	left, err := repository.New[Checkpoint](ctx).Count()
	require.Nil(t, err)
	assert.Zero(t, left, "a finished walk leaves no checkpoint")
}

// #endregion resume

func TestWalk_leavesUpdatedAtAlone(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Article{}, &Checkpoint{}))
	seed(t, ctx, 1)

	_, err := FillReadingMinutes(ctx, 3, quiet)
	require.Nil(t, err)

	got, err := repository.New[Article](ctx).FindOne()
	require.Nil(t, err)
	assert.EqualValues(t, 2, got.ReadingMinutes)
	assert.True(t, editedAt.Equal(got.UpdatedAt))
}

func TestJob_reportsProgressAndResult(t *testing.T) {
	j := coretest.NewJob(t, coretest.WithAutoMigrate(&Article{}, &Checkpoint{}))
	require.Nil(t, Register(j.Runner().Registry()))
	seed(t, j.Context(), 7)

	run := j.Run(JobName, nil)

	require.Equal(t, core.RunSucceeded, run.Status)
	assert.Equal(t, 100, run.Progress)
	assert.Equal(t, "7/7", run.ProgressMessage)
	assert.JSONEq(t, `{"articles":7}`, string(run.Result))
}
