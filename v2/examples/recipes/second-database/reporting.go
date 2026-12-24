// Package seconddatabase uses two databases in one service: "default" takes the
// orders, "reporting" holds a copy that heavy reports can read without slowing
// the shop down.
package seconddatabase

import (
	"net/http"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"gorm.io/gorm"
)

// Reporting is the connection's name: core.WithSQL(Reporting, db) and ctx.DBS(Reporting).
const Reporting = "reporting"

var ErrReportingDisabled = core.New(http.StatusServiceUnavailable, "REPORTING_DISABLED", "the reporting database is not configured")

// Order lives in "default". ReportedAt is empty until the copy has arrived.
type Order struct {
	ID          string     `json:"id" gorm:"column:id;type:uuid;primaryKey"`
	TotalSatang int64      `json:"total_satang" gorm:"column:total_satang"`
	PlacedAt    time.Time  `json:"placed_at" gorm:"column:placed_at"`
	ReportedAt  *time.Time `json:"-" gorm:"column:reported_at;index"`
}

func (Order) TableName() string { return "orders" }

// OrderFact lives in "reporting".
type OrderFact struct {
	OrderID     string    `gorm:"column:order_id;type:uuid;primaryKey"`
	TotalSatang int64     `gorm:"column:total_satang"`
	PlacedAt    time.Time `gorm:"column:placed_at;index"`
}

func (OrderFact) TableName() string { return "order_facts" }

// #region open
// reportingEnv is the service's configuration with another DSN in it, so the
// second connection gets the same logger, UTC clock and error mapping as the first.
type reportingEnv struct {
	core.IENV
	cfg core.ENVConfig
}

func (e *reportingEnv) Config() *core.ENVConfig { return &e.cfg }

func OpenReporting(env core.IENV) (*gorm.DB, core.IError) {
	dsn := env.String("REPORTING_DB_CONNECTION_STRING")
	if dsn == "" {
		return nil, ErrReportingDisabled
	}
	cfg := *env.Config()
	cfg.DBConnectionString, cfg.DBDriver = dsn, "" // the driver comes from the DSN's scheme
	// its own pool, kept small: a pile of slow reports waits here, not in "default"
	return core.NewDatabase(&reportingEnv{IENV: env, cfg: cfg}, core.WithMaxOpenConns(5))
}

// #endregion open

// #region report
func facts(ctx core.IContext) (*repository.Repo[OrderFact], core.IError) {
	db := ctx.DBS(Reporting)
	if db == nil {
		// NewWithDB(ctx, nil) means "default": the heavy query would go to the shop's database
		return nil, ErrReportingDisabled
	}
	return repository.NewWithDB[OrderFact](ctx, db), nil
}

type Sales struct {
	Orders      int64 `json:"orders"`
	TotalSatang int64 `json:"total_satang"`
}

func SalesBetween(ctx core.IContext, from, to time.Time) (*Sales, core.IError) {
	repo, err := facts(ctx)
	if err != nil {
		return nil, err
	}
	sales := &Sales{}
	if err := repo.
		Select("COUNT(*) AS orders, CAST(COALESCE(SUM(total_satang), 0) AS BIGINT) AS total_satang").
		Where("placed_at >= ? AND placed_at < ?", from.UTC(), to.UTC()).
		Scan(sales); err != nil {
		return nil, err
	}
	return sales, nil
}

// #endregion report

// #region copy
// CopyToReporting sends the orders the reporting side has not got yet. Run it as
// a job every minute. No transaction covers both databases, so the order is:
// write the copy, then mark the original. A crash in between copies the row
// again, and the upsert makes that harmless.
func CopyToReporting(ctx core.IContext) (int, core.IError) {
	repo, err := facts(ctx)
	if err != nil {
		return 0, err
	}
	pending, err := repository.New[Order](ctx).Where("reported_at IS NULL").Order("placed_at").Limit(500).FindAll()
	if err != nil || len(pending) == 0 {
		return 0, err
	}

	rows := utils.Map(pending, func(o Order) OrderFact {
		return OrderFact{OrderID: o.ID, TotalSatang: o.TotalSatang, PlacedAt: o.PlacedAt}
	})
	again := repository.OnConflict("order_id").Update("total_satang", "placed_at")
	if err := repo.UpsertInBatches(rows, 100, again); err != nil {
		return 0, err
	}

	ids := utils.Map(pending, func(o Order) string { return o.ID })
	return len(ids), repository.New[Order](ctx).Where("id IN ?", ids).Update("reported_at", time.Now().UTC())
}

// #endregion copy

// #region health
// HealthOptions keeps the service in rotation while reporting is down. By default
// every SQL connection is critical, so a broken report database would stop the shop.
func HealthOptions(app *core.App) core.HealthOptions {
	checks := core.AppHealthChecks(app)
	for i := range checks {
		if checks[i].Name == "database."+Reporting {
			checks[i].Critical = false
		}
	}
	return core.HealthOptions{Only: checks}
}

// #endregion health
