package publishaftercommit

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

func setup(t *testing.T) (*core.App, *core.MemoryMQ) {
	t.Helper()
	mq := core.NewMemoryMQ()
	app := coretest.NewApp(t, coretest.WithAutoMigrate(&Order{}, &Shipment{}), coretest.WithAppOptions(core.WithMQ(mq)))
	if !coretest.IsPostgres() {
		// the consumer works on its own goroutine, and ":memory:" is one database
		// per connection
		db, err := app.NewContext(t.Context()).DB().DB()
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
	}
	require.Nil(t, DeclareOrders(mq))
	consumer := app.NewMQConsumer()
	require.Nil(t, RegisterShipping(app, consumer))
	require.Nil(t, consumer.Start())
	t.Cleanup(func() { _ = consumer.Stop(context.Background()) })
	return app, mq
}

func shipments(t *testing.T, ctx core.IContext) int64 {
	t.Helper()
	n, err := repository.New[Shipment](ctx).Count()
	require.Nil(t, err)
	return n
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	require.Eventually(t, ok, 5*time.Second, 5*time.Millisecond, what)
}

// #region commit

func TestPlaceOrder_publishesOnlyWhatIsCommitted(t *testing.T) {
	app, mq := setup(t)
	ctx := app.NewContext(t.Context())

	err := core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		_, err := PlaceOrder(ctx, 100)
		require.Nil(t, err)
		assert.Empty(t, mq.Published(), "the outer transaction is still open")
		return core.New(409, "OUT_OF_STOCK", "")
	})
	require.NotNil(t, err)
	assert.Empty(t, mq.Published())

	order, err := PlaceOrder(ctx, 100)
	require.Nil(t, err)
	published := mq.Published()
	require.Len(t, published, 1)
	assert.Equal(t, order.ID, published[0].Options.MessageID)
	assert.JSONEq(t, `{"order_id":"`+order.ID+`","total":100}`, string(published[0].Body))
	eventually(t, "shipped", func() bool { return shipments(t, ctx) == 1 })
}

// #endregion commit

// #region twice

func TestConsumer_theSameEventTwiceShipsOnce(t *testing.T) {
	app, mq := setup(t)
	ctx := app.NewContext(t.Context())
	for _, id := range []string{"o-1", "o-1", "o-2"} {
		require.Nil(t, mq.Publish(exchange, orderCreated, OrderCreated{OrderID: id}))
	}
	// handled in order, so once o-2 is there both copies of o-1 have been through
	eventually(t, "o-2", func() bool {
		found, err := repository.New[Shipment](ctx).Where("order_id = ?", "o-2").Exists()
		return err == nil && found
	})
	assert.EqualValues(t, 2, shipments(t, ctx))
	assert.Empty(t, mq.Messages(deadQueue))
}

// #endregion twice

// #region dead

func TestConsumer_whatCannotBeHandledWaitsInTheDeadQueue(t *testing.T) {
	app, mq := setup(t)
	ctx := app.NewContext(t.Context())

	require.Nil(t, mq.Publish(exchange, orderCreated, []byte("not json")))
	eventually(t, "unreadable", func() bool { return len(mq.Messages(deadQueue)) == 1 })

	// the database fails: tried once more, then parked instead of looping
	require.NoError(t, ctx.DB().Migrator().DropTable(&Shipment{}))
	require.Nil(t, mq.Publish(exchange, orderCreated, OrderCreated{OrderID: "o-1"}))
	eventually(t, "gave up", func() bool { return len(mq.Messages(deadQueue)) == 2 })
	assert.Empty(t, mq.Messages(shippingQueue))
}

// #endregion dead

func TestOnceMore_requeuesTheFirstTimeOnly(t *testing.T) {
	fault := core.New(500, "DATABASE_ERROR", "")
	first := onceMore(&core.Delivery{}, fault)
	assert.NotEqual(t, error(fault), first, "wrapped by core.Requeue")
	assert.ErrorIs(t, first, fault)
	assert.Equal(t, error(fault), onceMore(&core.Delivery{Redelivered: true}, fault))
}
