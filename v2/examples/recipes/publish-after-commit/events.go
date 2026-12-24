// Package publishaftercommit announces an order on the message queue once the
// order is really in the database, and ships it once however often the message
// arrives.
package publishaftercommit

import (
	"context"
	"net/http"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
)

const (
	exchange      = "shop.orders"
	orderCreated  = "order.created"
	shippingQueue = "shipping.order-created"
	deadExchange  = "shop.orders.dead"
	deadQueue     = "shipping.order-created.dead"
)

type Order struct {
	ID    string `gorm:"primaryKey" json:"id"`
	Total int64  `json:"total"`
}

func (Order) TableName() string { return "orders" }

// Shipment has one row per order. The unique index is what makes the consumer
// idempotent, not a check made in code before the insert.
type Shipment struct {
	ID      string `gorm:"primaryKey"`
	OrderID string `gorm:"uniqueIndex"`
}

func (Shipment) TableName() string { return "shipments" }

// #region publish

// OrderCreated is a contract with other services: fields may be added, never
// renamed or removed. It is not the Order model, which has to stay free to change.
type OrderCreated struct {
	OrderID string `json:"order_id"`
	Total   int64  `json:"total"`
}

func PlaceOrder(ctx core.IContext, total int64) (*Order, core.IError) {
	order := &Order{ID: utils.NewUUID(), Total: total}
	err := core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		if err := repository.New[Order](ctx).Create(order); err != nil {
			return ctx.NewError(err, err)
		}
		// Runs after the outermost commit. PlaceOrder may be called from inside a
		// bigger transaction, and a line after DBTransaction would run too early.
		core.AfterDBCommit(ctx, func(ctx core.IContext) { announce(ctx, order) })
		return nil
	})
	if err != nil {
		return nil, err
	}
	return order, nil
}

func announce(ctx core.IContext, order *Order) {
	// The order exists now, whether or not the browser is still there to hear it.
	base, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := ctx.WithContext(base).MQ().PublishWith(exchange, orderCreated,
		OrderCreated{OrderID: order.ID, Total: order.Total},
		core.PublishOptions{MessageID: order.ID, Type: orderCreated})
	if err != nil {
		// Too late to fail the request: the order is placed. This line is all that
		// is left of the event, which is the gap an outbox closes.
		ctx.Log().Error("order.created not published", "order_id", order.ID, "err", err)
	}
}

// #endregion publish

// #region topology

// DeclareOrders runs at boot in the publisher: publishing to an exchange nobody
// declared is an error.
func DeclareOrders(mq core.IMQ) core.IError {
	return mq.DeclareExchange(core.ExchangeConfig{Name: exchange, Kind: core.ExchangeTopic})
}

// RegisterShipping gives the consumer its queue, and the queue a place for what
// it rejects. A dead-letter exchange with no queue behind it throws messages away.
func RegisterShipping(app *core.App, c core.IMQConsumer) core.IError {
	mq := app.MQ()
	if err := mq.DeclareExchange(core.ExchangeConfig{Name: deadExchange, Kind: core.ExchangeTopic}); err != nil {
		return err
	}
	if _, err := mq.DeclareQueue(core.QueueConfig{Name: deadQueue}); err != nil {
		return err
	}
	if err := mq.BindQueue(deadQueue, deadExchange, orderCreated); err != nil {
		return err
	}
	c.OnQueue(core.ConsumeQueue{
		Queue:       core.QueueConfig{Name: shippingQueue, DeadLetterExchange: deadExchange},
		Exchange:    &core.ExchangeConfig{Name: exchange, Kind: core.ExchangeTopic},
		BindingKeys: []string{orderCreated},
	}, HandleOrderCreated)
	return nil
}

// #endregion topology

// #region consume

// HandleOrderCreated may see one message twice: a retry, a redelivery after a
// crash, a publisher that sent it again. Returning nil acknowledges it, an error
// sends it to the dead-letter queue, core.Requeue delivers it again at once.
func HandleOrderCreated(ctx core.IMQContext, d *core.Delivery) error {
	event, err := core.BindDelivery[OrderCreated](d)
	if err != nil {
		return err // unreadable today and tomorrow: no retry
	}
	if event.OrderID == "" {
		return errmsgs.BadRequest.WithMessage("order.created without order_id")
	}

	created, dbErr := repository.New[Shipment](ctx).
		CreateIfNotExists(&Shipment{ID: utils.NewUUID(), OrderID: event.OrderID}, "order_id")
	if dbErr != nil {
		return onceMore(d, ctx.NewError(dbErr, dbErr))
	}
	if !created {
		ctx.Log().Info("order already has a shipment", "order_id", event.OrderID)
	}
	return nil
}

// onceMore retries a failure of ours one time. Requeue has no delay and no
// counter, so a database that stays down would turn it into a busy loop; for
// longer outages use a delay queue.
func onceMore(d *core.Delivery, err core.IError) error {
	if err.GetStatus() >= http.StatusInternalServerError && !d.Redelivered {
		return core.Requeue(err)
	}
	return err
}

// #endregion consume
