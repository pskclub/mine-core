// Package finishafterresponse charges an order and keeps the result even when
// the caller hangs up, then runs the slower follow-up work after the answer.
package finishafterresponse

import (
	"context"
	"net/http"
	"sync"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
)

const (
	statusUnpaid = "unpaid"
	statusPaying = "paying"
	statusPaid   = "paid"
)

var (
	ErrOrderNotPayable = core.New(http.StatusConflict, "ORDER_NOT_PAYABLE", "the order is not waiting for payment")
	ErrPaymentUnknown  = core.New(http.StatusBadGateway, "PAYMENT_UNKNOWN", "the payment is being checked, do not pay again")
)

type Order struct {
	ID       string `gorm:"primaryKey" json:"id"`
	Amount   int64  `json:"amount"`
	Status   string `json:"status"`
	ChargeID string `json:"charge_id"`
}

func (Order) TableName() string { return "orders" }

// #region detach

// Detach returns a ctx that outlives the caller: it keeps the request id, the
// trace and the user, and drops the cancellation. limit takes its place, because
// work nobody can cancel and nobody bounded hangs until the pod is killed.
//
// It also steps out of a transaction open on ctx. That transaction may roll back
// or end before this work does, and every query through it would then fail.
func Detach(ctx core.IContext, limit time.Duration) (core.IContext, context.CancelFunc) {
	outside := core.OutsideDBTransaction(ctx)
	base, cancel := context.WithTimeout(context.WithoutCancel(outside), limit)
	return outside.WithContext(base), cancel
}

// #endregion detach

// #region pay

// finishLimit stays under core.DefaultGracefulTimeout (10s): a shutdown waits
// that long for requests in flight, so a charge that has begun still gets saved.
const finishLimit = 8 * time.Second

type Checkout struct {
	GatewayURL string
	Jobs       *core.JobRunner
}

func (s *Checkout) Pay(ctx core.IContext, orderID string) (*Order, core.IError) {
	// Up to here a caller that hangs up should stop the work: nothing happened yet.
	order, err := repository.New[Order](ctx).FindOne("id = ?", orderID)
	if err != nil {
		return nil, ctx.NewError(err, err)
	}
	claimed, err := repository.New[Order](ctx).
		Where("id = ? AND status = ?", orderID, statusUnpaid).
		Affected().Update("status", statusPaying)
	if err != nil {
		return nil, ctx.NewError(err, err)
	}
	if claimed == 0 {
		return nil, ErrOrderNotPayable
	}

	// Past this line money moves, so the charge and its record finish together.
	ctx, cancel := Detach(ctx, finishLimit)
	defer cancel()

	var charge struct {
		ID string `json:"id"`
	}
	r := core.Requester(ctx)
	// The order id as the key: if this process dies here, whoever picks the
	// "paying" row up can ask again without charging twice.
	req := r.R().SetHeader("Idempotency-Key", order.ID).
		SetBody(map[string]any{"amount": order.Amount}).SetResult(&charge)
	if _, err := r.Send(req, http.MethodPost, s.GatewayURL+"/charges"); err != nil {
		// Left as "paying" on purpose: after a timeout nobody here knows whether
		// the charge went through. A job asks the gateway about these rows.
		return nil, ctx.NewError(err, ErrPaymentUnknown)
	}

	order.Status, order.ChargeID = statusPaid, charge.ID
	if err := repository.New[Order](ctx).Where("id = ?", order.ID).Updates(order); err != nil {
		return nil, ctx.NewError(err, err)
	}

	// The receipt can wait for the answer, and must survive a restart: a job.
	if _, err := s.Jobs.Trigger(ctx, "order.receipt", ReceiptParams{OrderID: order.ID},
		core.TriggerOptions{IdemKey: order.ID, Trigger: core.TriggerEvent}); err != nil {
		ctx.Log().Error("receipt not queued", "order_id", order.ID, "err", err)
	}
	return order, nil
}

type ReceiptParams struct {
	OrderID string `json:"order_id"`
}

// #endregion pay

// #region background

// Background runs small work after the answer that may be lost with the process,
// such as warming a cache. Pass it to core.RunService: the Runner then waits for
// what is still running before it closes the database under it.
type Background struct{ wg sync.WaitGroup }

func (b *Background) Go(ctx core.IContext, name string, limit time.Duration, fn func(core.IContext) error) {
	ctx, cancel := Detach(ctx, limit)
	b.wg.Go(func() {
		defer cancel()
		if err := safely(ctx, fn); err != nil {
			ctx.Log().Error("background work failed", "work", name, "err", err)
		}
	})
}

// safely turns a panic into an error. Outside a handler nothing else recovers
// it, and one panicking goroutine takes the whole process down.
func safely(ctx core.IContext, fn func(core.IContext) error) (err error) {
	defer core.Recover(&err)
	return fn(ctx)
}

func (b *Background) Start() error { return nil }

func (b *Background) Stop(ctx context.Context) error {
	done := make(chan struct{})
	go func() { b.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// #endregion background

var _ core.RunnerService = (*Background)(nil)
