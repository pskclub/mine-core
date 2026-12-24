package outboundpacer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
)

// inFakeTime runs fn on synctest's clock: seconds pass at once, and every wait
// is exact. The App is built outside, so its goroutines stay out of the bubble.
func inFakeTime(t *testing.T, app *core.App, fn func(t *testing.T, ctx core.IContext)) {
	synctest.Test(t, func(t *testing.T) { fn(t, app.NewContext(t.Context())) })
}

// #region pace

func TestDo_spreadsCallsAndCapsHowManyRunAtOnce(t *testing.T) {
	inFakeTime(t, coretest.NewApp(t), func(t *testing.T, ctx core.IContext) {
		p := New("warehouse", 10, time.Second, 3) // 10 per second, 3 at once
		start := time.Now()
		var running, most, sent atomic.Int32
		var wg sync.WaitGroup
		for range 21 {
			wg.Go(func() {
				err := p.Do(ctx, func() core.IError {
					if n := running.Add(1); n > most.Load() {
						most.Store(n)
					}
					sent.Add(1)
					time.Sleep(50 * time.Millisecond)
					running.Add(-1)
					return nil
				})
				assert.Nil(t, err)
			})
		}
		time.Sleep(999 * time.Millisecond)
		assert.EqualValues(t, 10, sent.Load(), "the first second")
		wg.Wait()
		assert.Equal(t, 2050*time.Millisecond, time.Since(start), "the 21st starts at 2s")
		assert.LessOrEqual(t, most.Load(), int32(3))
	})
}

// #endregion pace

// #region throttled

func TestDo_a429QuietsEveryCallerThenRetries(t *testing.T) {
	inFakeTime(t, coretest.NewApp(t), func(t *testing.T, ctx core.IContext) {
		p := New("warehouse", 10, time.Second, 5)
		start := time.Now()
		var sentAt []time.Duration
		refuse := core.New(http.StatusTooManyRequests, "HTTP_ERROR", "").WithRetryAfter(30 * time.Second)

		tries := 0
		require.Nil(t, p.Do(ctx, func() core.IError {
			sentAt = append(sentAt, time.Since(start))
			if tries++; tries == 1 {
				return refuse
			}
			return nil
		}))
		assert.Equal(t, []time.Duration{0, 30 * time.Second}, sentAt)

		// someone who cannot wait that long hears so at once, not in 30s
		p.cool(ctx, refuse)
		short, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		before := time.Now()
		err := p.Do(ctx.WithContext(short), func() core.IError { t.Error("sent during a cooldown"); return nil })
		coretest.RequireIs(t, err, ErrPartnerBusy)
		assert.Equal(t, 2*time.Second, time.Since(before))
	})
}

// #endregion throttled

// #region cluster

func TestDo_twoPodsShareOneLimit(t *testing.T) {
	app := coretest.NewApp(t, coretest.WithAppOptions(core.WithCache("default", core.NewMemoryCache())))
	inFakeTime(t, app, func(t *testing.T, ctx core.IContext) {
		var sent atomic.Int32
		var wg sync.WaitGroup
		for range 2 {
			pod := New("warehouse", 10, time.Second, 5) // each process has its own Pacer
			for range 10 {
				wg.Go(func() {
					assert.Nil(t, pod.Do(ctx, func() core.IError { sent.Add(1); return nil }))
				})
			}
		}
		time.Sleep(999 * time.Millisecond)
		assert.EqualValues(t, 10, sent.Load(), "10 between them, not 10 each")
		wg.Wait()
		assert.EqualValues(t, 20, sent.Load())
	})
}

// #endregion cluster

func TestGetStock_readsRetryAfterFromTheWire(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	ctx := coretest.NewContext(t)
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()

	p := New("warehouse", 10, time.Second, 5)
	_, err := GetStock(ctx.WithContext(short), p, srv.URL, "A-1")
	coretest.RequireIs(t, err, ErrPartnerBusy)
	assert.EqualValues(t, 1, calls.Load())
	assert.Greater(t, p.turn(), 50*time.Second, "the next caller waits out the 60s too")
}
