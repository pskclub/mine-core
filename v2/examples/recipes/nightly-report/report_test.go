package nightlyreport

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
)

func newJob(t *testing.T) *coretest.Job {
	t.Helper()
	j := coretest.NewJob(t, coretest.WithAutoMigrate(&Order{}, &DailySales{}))
	require.Nil(t, Register(j.Runner().Registry()))
	return j
}

func pay(t *testing.T, ctx core.IContext, total int64, at time.Time) {
	t.Helper()
	require.Nil(t, repository.New[Order](ctx).Create(&Order{ID: utils.NewUUID(), TotalSatang: total, PaidAt: at.UTC()}))
}

// #region boundary
func TestReport_cutsTheDayAtBangkokMidnight(t *testing.T) {
	j := newJob(t)
	midnight := time.Date(2026, 5, 1, 0, 0, 0, 0, bangkok) // 30 April 17:00 in UTC

	pay(t, j.Context(), 1, midnight.Add(-time.Second))
	pay(t, j.Context(), 20, midnight)
	pay(t, j.Context(), 300, midnight.Add(24*time.Hour-time.Second))
	pay(t, j.Context(), 4000, midnight.Add(24*time.Hour))

	run := j.Run(JobName, map[string]any{"date": "2026-05-01"})

	require.Equal(t, core.RunSucceeded, run.Status)
	assert.Contains(t, string(run.Result), `"day":"2026-05-01","orders":2,"total_satang":320`)
}

// #endregion boundary

// #region rerun
func TestReport_runAgainReplacesTheDay(t *testing.T) {
	j := newJob(t)
	day := time.Date(2026, 5, 1, 9, 0, 0, 0, bangkok)
	pay(t, j.Context(), 100, day)
	j.Run(JobName, map[string]any{"date": "2026-05-01"})

	pay(t, j.Context(), 50, day) // arrived late
	run, err := RunForDay(j.Context(), j.Runner(), "2026-05-01", "malee")
	require.Nil(t, err)
	run, err = j.Runner().Wait(t.Context(), run.ID)
	require.Nil(t, err)
	require.Equal(t, core.RunSucceeded, run.Status)

	j.Run(JobName, map[string]any{"date": "2026-05-02"}) // another day is another row

	rows, err := repository.New[DailySales](j.Context()).Order("day").FindAll()
	require.Nil(t, err)
	require.Len(t, rows, 2)
	assert.EqualValues(t, 150, rows[0].TotalSatang)
	assert.EqualValues(t, 0, rows[1].TotalSatang)
}

// #endregion rerun

func TestReport_defaultDayIsYesterdayInBangkok(t *testing.T) {
	// 02:00 on 2 May in Bangkok is still 1 May in UTC
	now := time.Date(2026, 5, 1, 19, 0, 0, 0, time.UTC)
	assert.Equal(t, "2026-05-01", ReportParams{}.day(now).Format(time.DateOnly))
}

func TestReport_refusesADayThatIsNotOver(t *testing.T) {
	j := newJob(t)
	for _, date := range []string{time.Now().In(bangkok).Format(time.DateOnly), "01/05/2026"} {
		run, err := RunForDay(j.Context(), j.Runner(), date, "malee")
		require.Nil(t, err)
		run, err = j.Runner().Wait(t.Context(), run.ID)
		require.Nil(t, err)
		assert.Equal(t, core.RunFailed, run.Status)
		assert.Contains(t, string(run.Error.Fields), "date")
	}
}

// #region schedule
func TestSchedule_isTwoInTheMorningInBangkok(t *testing.T) {
	j := newJob(t)
	sc, err := core.NewScheduler(j.App(), j.Runner())
	require.Nil(t, err)
	require.Nil(t, sc.Start())
	t.Cleanup(func() { _ = sc.Stop() })

	next, ok := j.Runner().NextRun(JobName)
	require.True(t, ok)
	assert.Equal(t, "02:00", next.In(bangkok).Format("15:04"))
}

// #endregion schedule
