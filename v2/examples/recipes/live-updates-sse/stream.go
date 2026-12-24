// Package liveupdatessse pushes an order's status to the browser the moment it
// changes, over Server-Sent Events.
package liveupdatessse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
)

const (
	orderChanged = "orders.changed"
	pingEvery    = 25 * time.Second // under the 60s most proxies close an idle connection at
	writeTimeout = 10 * time.Second
)

var ErrOrderNotFound = core.New(http.StatusNotFound, "ORDER_NOT_FOUND", "order not found")

type Order struct {
	ID     string `json:"id" gorm:"column:id;primaryKey"`
	Status string `json:"status" gorm:"column:status"`
}

func (Order) TableName() string { return "orders" }

// Find must also check the caller may see the order; the stream trusts it.
func Find(ctx core.IContext, id string) (*Order, core.IError) {
	o, err := repository.New[Order](ctx).FindOne("id = ?", id)
	if errors.Is(err, errmsgs.NotFound) {
		return nil, ctx.NewError(err, ErrOrderNotFound)
	}
	if err != nil {
		return nil, ctx.NewError(err, err)
	}
	return o, nil
}

// #region publish
func SetStatus(ctx core.IContext, id, status string) core.IError {
	if err := repository.New[Order](ctx).Where("id = ?", id).Update("status", status); err != nil {
		return ctx.NewError(err, err)
	}
	// after the commit, or a stream wakes up and reads the old status
	core.AfterDBCommit(ctx, func(ctx core.IContext) {
		if err := ctx.PubSub().Publish(orderChanged, id); err != nil {
			ctx.Log().Warn("order change not announced", "order_id", id, "err", err)
		}
	})
	return nil
}

// #endregion publish

// #region feed
// Feed holds the open streams of this process. One redis subscription serves
// them all, however many browsers are connected.
type Feed struct {
	closing context.Context // done as soon as the process is told to stop
	ping    time.Duration

	mu       sync.Mutex
	watchers map[string]map[chan struct{}]struct{} // order id → its streams
}

func NewFeed(closing context.Context, ping time.Duration) *Feed {
	return &Feed{closing: closing, ping: ping, watchers: map[string]map[chan struct{}]struct{}{}}
}

// watch returns a channel that is signalled when the order changes. It holds one
// signal: ten changes while a client is slow are one re-read, not a queue.
func (f *Feed) watch(id string) (wake chan struct{}, stop func()) {
	wake = make(chan struct{}, 1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.watchers[id] == nil {
		f.watchers[id] = map[chan struct{}]struct{}{}
	}
	f.watchers[id][wake] = struct{}{}
	return wake, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.watchers[id], wake)
		if len(f.watchers[id]) == 0 {
			delete(f.watchers, id)
		}
	}
}

func (f *Feed) onChanged(_ core.IContext, msg *core.PubSubMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for wake := range f.watchers[msg.String()] {
		select {
		case wake <- struct{}{}:
		default: // already signalled; never let one client hold up the rest
		}
	}
	return nil
}

// #endregion feed

// #region stream
func (f *Feed) Stream(c core.IHTTPContext) error {
	id := c.Param("id")
	// watch before reading: a change between the two would otherwise be missed
	wake, stop := f.watch(id)
	defer stop()
	order, err := Find(c, id)
	if err != nil {
		return err // nothing is written yet, so this is an ordinary JSON 404
	}

	h := c.Response().Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no") // nginx would hold events back until its buffer fills
	c.Response().WriteHeader(http.StatusOK)

	ping := time.NewTicker(f.ping)
	defer ping.Stop()
	chunk := "retry: 3000\n" + event(order) // the current state first, on every (re)connect
	for {
		if err := write(c.Response(), chunk); err != nil {
			return nil // the client is gone, which is how streams end
		}
		select {
		case <-c.Done(): // the client closed the tab
			return nil
		case <-f.closing.Done(): // the browser reconnects to another replica
			return nil
		case <-ping.C:
			chunk = ": ping\n\n"
		case <-wake:
			if order, err = Find(c, id); err != nil {
				return err
			}
			chunk = event(order)
		}
	}
}

func event(o *Order) string {
	raw, _ := json.Marshal(o) // two strings: this cannot fail
	return fmt.Sprintf("event: order\ndata: %s\n\n", raw)
}

// write gives each write its own deadline. It replaces the server's WriteTimeout,
// which counts from the start of the request and would cut the stream, and it
// frees the goroutine of a client that stopped reading.
func write(w http.ResponseWriter, chunk string) error {
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return err
	}
	if _, err := io.WriteString(w, chunk); err != nil {
		return err
	}
	return rc.Flush()
}

// #endregion stream

// #region run
// Run serves until ctx is done. In main:
//
//	ctx, stop := signal.NotifyContext(context.Background(), core.ShutdownSignals...)
//	defer stop()
//	err := Run(ctx, app)
func Run(ctx context.Context, app *core.App) error {
	// The Feed and the Runner share ctx. The Runner drains HTTP before it calls
	// BeforeStop or a module's Stop, so streams closed from there would keep the
	// shutdown waiting for its whole drain timeout.
	feed := NewFeed(ctx, pingEvery)
	if err := app.NewSubscriber().On(orderChanged, feed.onChanged).Start(); err != nil {
		return err // no redis: say so at boot, not with streams that never move
	}
	e := core.NewHTTPServer(app, nil)
	e.GET("/orders/:id/events", feed.Stream)
	return core.NewRunner(app, core.RunHTTP(e)).RunContext(ctx)
}

// #endregion run
