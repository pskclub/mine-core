package seconddatabase

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
)

var noon = time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

func newApp(t *testing.T) *core.App {
	t.Helper()
	reporting := coretest.NewDB(t, coretest.WithAutoMigrate(&OrderFact{}))
	return coretest.NewApp(t,
		coretest.WithAutoMigrate(&Order{}),
		coretest.WithAppOptions(core.WithSQL(Reporting, reporting)),
	)
}

func placeOrder(t *testing.T, ctx core.IContext, total int64) {
	t.Helper()
	order := &Order{ID: utils.NewUUID(), TotalSatang: total, PlacedAt: noon}
	require.Nil(t, repository.New[Order](ctx).Create(order))
}

// #region lag
func TestReport_isBehindUntilTheCopyRuns(t *testing.T) {
	ctx := newApp(t).NewContext(t.Context(), core.ModeTest)
	placeOrder(t, ctx, 5000)
	placeOrder(t, ctx, 2500)

	sales, err := SalesBetween(ctx, noon, noon.Add(time.Hour))
	require.Nil(t, err)
	assert.Zero(t, sales.Orders, "an order just written is not in the report yet")

	copied, err := CopyToReporting(ctx)
	require.Nil(t, err)
	assert.Equal(t, 2, copied)

	// a crash before the mark: everything is copied again, nothing is counted twice
	require.Nil(t, repository.New[Order](ctx).Where("1 = 1").Update("reported_at", nil))
	_, err = CopyToReporting(ctx)
	require.Nil(t, err)

	sales, err = SalesBetween(ctx, noon, noon.Add(time.Hour))
	require.Nil(t, err)
	assert.Equal(t, &Sales{Orders: 2, TotalSatang: 7500}, sales)
}

// #endregion lag

// #region rollback
func TestDBTransaction_doesNotCoverTheSecondDatabase(t *testing.T) {
	ctx := newApp(t).NewContext(t.Context(), core.ModeTest)

	err := core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		id := utils.NewUUID()
		if err := repository.New[Order](ctx).Create(&Order{ID: id, PlacedAt: noon}); err != nil {
			return err
		}
		repo, err := facts(ctx)
		if err != nil {
			return err
		}
		if err := repo.Create(&OrderFact{OrderID: id, PlacedAt: noon}); err != nil {
			return err
		}
		return ctx.NewError(errors.New("payment declined"), core.New(http.StatusPaymentRequired, "DECLINED", "declined"))
	})
	coretest.RequireCode(t, err, "DECLINED")

	orders, err := repository.New[Order](ctx).Count()
	require.Nil(t, err)
	assert.Zero(t, orders, "rolled back")

	sales, err := SalesBetween(ctx, noon, noon.Add(time.Hour))
	require.Nil(t, err)
	assert.EqualValues(t, 1, sales.Orders, "a sale that never happened stays in the report")
}

// #endregion rollback

func TestReport_missingConnectionIsAnError(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Order{}, &OrderFact{}))

	_, err := SalesBetween(ctx, noon, noon.Add(time.Hour))
	coretest.RequireStatus(t, err, http.StatusServiceUnavailable)

	// without the nil check the query would have run on "default"
	_, err = repository.NewWithDB[OrderFact](ctx, ctx.DBS(Reporting)).Count()
	require.Nil(t, err)

	_, err = OpenReporting(ctx.ENV())
	coretest.RequireCode(t, err, "REPORTING_DISABLED")
}

// #region health
func TestHealth_reportingDownDoesNotStopTheService(t *testing.T) {
	app := newApp(t)
	db, err := app.NewContext(t.Context()).DBS(Reporting).DB()
	require.NoError(t, err)
	require.NoError(t, db.Close())

	assert.Equal(t, core.HealthDown, core.CheckHealth(t.Context(), app).Status, "the default")
	assert.Equal(t, core.HealthDegraded, core.CheckHealth(t.Context(), app, HealthOptions(app)).Status)
}

// #endregion health
