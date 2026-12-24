// Package nightlyreport builds yesterday's sales report at 02:00 Bangkok time,
// and any older day by hand.
package nightlyreport

import (
	"time"
	_ "time/tzdata" // a slim container image has no time zone files of its own

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/valid"
)

const JobName = "sales.nightly-report"

var bangkok = mustLocation("Asia/Bangkok")

func mustLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err) // the name is a constant and tzdata is compiled in
	}
	return loc
}

type Order struct {
	ID          string    `json:"id" gorm:"column:id;type:uuid;primaryKey"`
	TotalSatang int64     `json:"total_satang" gorm:"column:total_satang"`
	PaidAt      time.Time `json:"paid_at" gorm:"column:paid_at;index"`
}

func (Order) TableName() string { return "orders" }

// DailySales has one row per Bangkok day: the day is the key, so building it
// again replaces the row.
type DailySales struct {
	Day         string    `json:"day" gorm:"column:day;primaryKey;size:10"`
	Orders      int64     `json:"orders" gorm:"column:orders"`
	TotalSatang int64     `json:"total_satang" gorm:"column:total_satang"`
	BuiltAt     time.Time `json:"built_at" gorm:"column:built_at"`
}

func (DailySales) TableName() string { return "daily_sales" }

// #region register
// Register must run before the scheduler starts: Start arms what is registered.
func Register(reg *core.JobRegistry) core.IError {
	return core.RegisterJob(reg, core.JobDef{
		Name:        JobName,
		Description: "Totals of one day's paid orders",
		Schedule:    core.CronIn(bangkok, "0 2 * * *"),
		Timeout:     15 * time.Minute,
		// tries at 02:00, then one minute later, then two minutes after that
		MaxAttempts: 3,
		Backoff:     core.ExponentialBackoff(time.Minute, 10*time.Minute),
		Logs:        core.LogPolicyPtr(core.LogAlways), // one run a day: keeping its log costs nothing
	}, Report)
}

// #endregion register

// #region day
// ReportParams is empty on a scheduled run, which means yesterday.
type ReportParams struct {
	Date *string `json:"date"`
}

func (p *ReportParams) Valid(ctx core.IContext) core.IError {
	today, _ := dayRange(time.Now())
	v := valid.New(ctx)
	v.Str("date", p.Date).AsTimeIn(bangkok, time.DateOnly).Before(today) // today is not over yet
	return v.Error()
}

func (p ReportParams) day(now time.Time) time.Time {
	if p.Date != nil {
		if day, err := time.ParseInLocation(time.DateOnly, *p.Date, bangkok); err == nil {
			return day
		}
	}
	return now.In(bangkok).AddDate(0, 0, -1)
}

// dayRange is the Bangkok day that t falls in, as [from, to) in UTC.
func dayRange(t time.Time) (from, to time.Time) {
	y, m, d := t.In(bangkok).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, bangkok).UTC(), time.Date(y, m, d+1, 0, 0, 0, 0, bangkok).UTC()
}

// #endregion day

// #region report
func Report(c core.ICronjobContext, p ReportParams) error {
	day := p.day(time.Now())
	c.Progress(10, "adding up "+day.Format(time.DateOnly))
	sales, err := SumDay(c, day)
	if err != nil {
		return err // the runner logs it and retries
	}

	c.Progress(80, "saving")
	rebuilt := repository.OnConflict("day").Update("orders", "total_satang", "built_at")
	if err := repository.New[DailySales](c).Upsert(sales, rebuilt); err != nil {
		return err
	}

	c.Progress(100, "done")
	c.Log().Info("daily sales built", "day", sales.Day, "orders", sales.Orders, "total_satang", sales.TotalSatang)
	c.SetResult(sales)
	return nil
}

func SumDay(ctx core.IContext, day time.Time) (*DailySales, core.IError) {
	from, to := dayRange(day)
	sales := &DailySales{}
	if err := repository.New[Order](ctx).
		Select("COUNT(*) AS orders, CAST(COALESCE(SUM(total_satang), 0) AS BIGINT) AS total_satang").
		Where("paid_at >= ? AND paid_at < ?", from, to). // not BETWEEN: that includes the next midnight
		Scan(sales); err != nil {
		return nil, err
	}
	// after Scan, which clears every field the query did not return
	sales.Day, sales.BuiltAt = day.In(bangkok).Format(time.DateOnly), time.Now().UTC()
	return sales, nil
}

// #endregion report

// #region by-hand
// RunForDay rebuilds one old day, for an admin route or a command.
func RunForDay(ctx core.IContext, runner *core.JobRunner, day, by string) (*core.JobRun, core.IError) {
	return runner.Trigger(ctx, JobName, ReportParams{Date: &day}, core.TriggerOptions{
		By:          by,
		IdemKey:     JobName + ":" + day, // two clicks, one run
		MaxAttempts: 1,                   // a person is watching: a bad date should fail now, not in three minutes
	})
}

// #endregion by-hand
