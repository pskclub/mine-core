package stocktransaction

import (
	"net/http"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
)

// newShop has five pens and five bottles of ink.
func newShop(t *testing.T, opts ...core.Option) *coretest.Server {
	t.Helper()
	srv := coretest.NewServer(t, coretest.WithAppOptions(opts...),
		coretest.WithAutoMigrate(&Product{}, &Order{}, &OrderItem{}))
	srv.POST("/orders", Handler)
	if !coretest.IsPostgres() {
		db, err := srv.Context().DB().DB()
		require.NoError(t, err)
		db.SetMaxOpenConns(1) // every new connection to :memory: is another, empty database
	}
	require.Nil(t, repository.New[Product](srv.Context()).CreateInBatches([]Product{
		{ID: "pen", Name: "Pen", PriceSatang: 1_000, Stock: 5},
		{ID: "ink", Name: "Ink", PriceSatang: 2_500, Stock: 5},
	}, 10))
	return srv
}

func stockOf(t *testing.T, ctx core.IContext, id string) int64 {
	t.Helper()
	p, err := repository.New[Product](ctx).FindOne("id = ?", id)
	require.Nil(t, err)
	return p.Stock
}

func count[M core.IModel](t *testing.T, ctx core.IContext) int64 {
	t.Helper()
	n, err := repository.New[M](ctx).Count()
	require.Nil(t, err)
	return n
}

// #region oversell
func TestPlace_twentyBuyersForFivePens(t *testing.T) {
	ctx := newShop(t).Context()

	var sold, refused atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			_, err := Place(ctx, "ann@example.com", map[string]int64{"pen": 1, "ink": 1})
			switch {
			case err == nil:
				sold.Add(1)
			case err.GetCode() == "OUT_OF_STOCK":
				refused.Add(1)
			}
		})
	}
	wg.Wait()

	assert.EqualValues(t, 5, sold.Load())
	assert.EqualValues(t, 15, refused.Load())
	assert.Zero(t, stockOf(t, ctx, "pen"))
	assert.Zero(t, stockOf(t, ctx, "ink"))
	assert.EqualValues(t, 5, count[Order](t, ctx))
	assert.EqualValues(t, 10, count[OrderItem](t, ctx))
}

// #endregion oversell

// #region rollback
func TestPlace_oneShortLineUndoesTheWholeOrder(t *testing.T) {
	mailer := core.NewMemoryMailer()
	ctx := newShop(t, core.WithMailer(mailer)).Context()

	_, err := Place(ctx, "ann@example.com", map[string]int64{"ink": 2, "pen": 6}) // ink is taken first
	coretest.RequireCode(t, err, "OUT_OF_STOCK")

	assert.EqualValues(t, 5, stockOf(t, ctx, "ink"))
	assert.Zero(t, count[Order](t, ctx))
	assert.Empty(t, core.SentMail(mailer))
}

// #endregion rollback

func TestPlace_mailsAfterTheCommit(t *testing.T) {
	mailer := core.NewMemoryMailer()
	ctx := newShop(t, core.WithMailer(mailer)).Context()

	order, err := Place(ctx, "ann@example.com", map[string]int64{"ink": 2, "pen": 1})
	require.Nil(t, err)
	assert.EqualValues(t, 6_000, order.TotalSatang)
	require.Len(t, core.SentMail(mailer), 1)
}

func TestHandler_aDeadMailServerDoesNotFailTheOrder(t *testing.T) {
	srv := newShop(t) // no mailer: every Send answers MAILER_DISABLED

	body := srv.Post("/orders", `{"email":"ann@example.com","items":[
		{"product_id":"pen","quantity":2},{"product_id":"pen","quantity":1}]}`).RequireStatus(http.StatusCreated).Map()
	assert.Len(t, body["items"], 1)
	assert.EqualValues(t, 2, stockOf(t, srv.Context(), "pen"))

	short := srv.Post("/orders", `{"email":"ann@example.com","items":[{"product_id":"pen","quantity":3}]}`)
	assert.Equal(t, "OUT_OF_STOCK", short.RequireStatus(http.StatusConflict).FieldCodes()["items"])
}

func TestProduct_theCheckStopsAForgottenWhere(t *testing.T) {
	err := repository.New[Product](newShop(t).Context()).Where("id = ?", "pen").Update("stock", -1)
	require.NotNil(t, err)
	if coretest.IsPostgres() {
		coretest.RequireIs(t, err, errmsgs.CheckConstraintViolated)
	}
}
