// Package outboundpacer keeps our calls to a partner under the limit they set:
// so many per second, so many at once, and quiet for as long as a 429 asks.
package outboundpacer

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	core "github.com/pskclub/mine-core/v2"
)

var ErrPartnerBusy = core.New(http.StatusServiceUnavailable, "PARTNER_BUSY", "the partner is busy, try again shortly")

const (
	maxTries        = 3
	defaultCooldown = 5 * time.Second // for a 429 that does not say how long
)

// #region pacer

// Pacer is one partner's limit. Make one per process (a field on the Module) and
// share it: a pacer built per request limits nothing.
type Pacer struct {
	name  string
	limit int
	per   time.Duration
	slots chan struct{}

	mu   sync.Mutex
	next time.Time // the earliest moment the next call may start
}

// New allows limit calls every per, and atOnce of them in flight together.
func New(name string, limit int, per time.Duration, atOnce int) *Pacer {
	return &Pacer{name: name, limit: limit, per: per, slots: make(chan struct{}, atOnce)}
}

// Do runs send when it is its turn, and again after a 429, up to maxTries. It
// gives up with ErrPartnerBusy when ctx ends first, so a request with a short
// deadline is answered instead of queueing behind a job.
func (p *Pacer) Do(ctx core.IContext, send func() core.IError) core.IError {
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	case <-ctx.Done():
		return ErrPartnerBusy.WithCause(ctx.Err())
	}
	for try := 1; ; try++ {
		if err := p.wait(ctx); err != nil {
			return err
		}
		err := send()
		if err == nil || err.GetStatus() != http.StatusTooManyRequests || try == maxTries {
			return err
		}
		p.cool(ctx, err)
	}
}

func (p *Pacer) wait(ctx core.IContext) core.IError {
	for {
		d := p.turn()
		if d <= 0 {
			d = p.clusterTurn(ctx)
		}
		if d <= 0 {
			return nil
		}
		timer := time.NewTimer(d)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ErrPartnerBusy.WithCause(ctx.Err())
		}
	}
}

// turn takes the next start time, or says how long until there may be one.
// Calls are spread evenly rather than sent as a burst at the top of each second:
// their window and ours do not start at the same moment, and a burst on each side
// of a boundary is twice the limit in one of theirs.
func (p *Pacer) turn() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	if d := p.next.Sub(now); d > 0 {
		return d
	}
	p.next = now.Add(p.per / time.Duration(p.limit))
	return 0
}

// #endregion pacer

// #region cluster

// clusterTurn counts the calls of every pod in the cache. The partner sees one
// account, not one pod. With no cache, or a broken one, each pod keeps its own
// pace, so divide the limit by the number of pods in that case.
func (p *Pacer) clusterTurn(ctx core.IContext) time.Duration {
	cache := ctx.Cache().WithPrefix("pace:" + p.name)
	var until time.Time
	if cache.Get("cool", &until) == nil && time.Until(until) > 0 {
		return time.Until(until)
	}
	window := time.Now().UnixNano() / int64(p.per)
	n, err := cache.Incr(strconv.FormatInt(window, 10), 1, 2*p.per)
	if err != nil || n <= int64(p.limit) {
		return 0
	}
	return time.Until(time.Unix(0, (window+1)*int64(p.per)))
}

// cool makes everybody wait, not only the caller that was refused: the others
// would be refused too, and some partners lock an account that keeps knocking.
func (p *Pacer) cool(ctx core.IContext, err core.IError) {
	d, ok := core.RetryAfterOf(err)
	if !ok {
		d = defaultCooldown
	}
	until := time.Now().Add(d)
	p.mu.Lock()
	if until.After(p.next) {
		p.next = until
	}
	p.mu.Unlock()
	_ = ctx.Cache().WithPrefix("pace:"+p.name).Set("cool", until, d)
	ctx.Log().Warn("partner is throttling us", "partner", p.name, "wait", d.String())
}

// #endregion cluster

// #region use

type Stock struct {
	SKU   string `json:"sku"`
	Count int    `json:"count"`
}

// GetStock is a call through the pacer. The requester reports a 429 as an error
// without its Retry-After, so the client puts it on.
func GetStock(ctx core.IContext, p *Pacer, baseURL, sku string) (*Stock, core.IError) {
	var out Stock
	err := p.Do(ctx, func() core.IError {
		r := core.Requester(ctx)
		resp, err := r.Send(r.R().SetResult(&out), http.MethodGet, baseURL+"/stock/"+sku)
		if err == nil {
			return nil
		}
		if err.GetStatus() == http.StatusTooManyRequests {
			seconds, _ := strconv.Atoi(resp.Header().Get("Retry-After"))
			return core.From(err).WithRetryAfter(time.Duration(seconds) * time.Second)
		}
		return err
	})
	if err != nil {
		return nil, ctx.NewError(err, ErrPartnerBusy)
	}
	return &out, nil
}

// #endregion use
