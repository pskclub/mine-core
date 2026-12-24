package upstreamclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
)

// #region fake

// answer is one scripted reply; the last one repeats.
type answer struct {
	status  int
	body    string
	headers map[string]string
}

func carrier(t *testing.T, answers ...answer) (*Client, *atomic.Int32, *http.Header) {
	t.Helper()
	var calls atomic.Int32
	last := http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(calls.Add(1))
		last = r.Header.Clone()
		a := answers[min(n, len(answers))-1]
		w.Header().Set("Content-Type", "application/json")
		for k, v := range a.headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(a.status)
		_, _ = w.Write([]byte(a.body))
	}))
	t.Cleanup(srv.Close)
	ctx := coretest.NewContext(t, coretest.WithEnv(map[string]string{
		"carrier_url": srv.URL, "carrier_api_key": "k-1",
	}))
	return New(ctx), &calls, &last
}

// #endregion fake

const parcelJSON = `{"tracking_no":"TH1","status_code":"DLV"}`

func TestTrack_readsTheirShapeIntoOurs(t *testing.T) {
	c, calls, headers := carrier(t, answer{status: 200, body: parcelJSON})
	parcel, err := c.Track("TH1")
	require.Nil(t, err)
	assert.Equal(t, &Parcel{Tracking: "TH1", Delivered: true}, parcel)
	assert.Equal(t, "Bearer k-1", headers.Get("Authorization"))
	assert.EqualValues(t, 1, calls.Load())
}

// #region outcomes

func TestEveryOutcomeIsOneOfOurs(t *testing.T) {
	for name, tc := range map[string]struct {
		answer answer
		want   *core.Error
		calls  int32
	}{
		"unknown parcel":   {answer{status: 404, body: `{"reason":"NO_SUCH_PARCEL"}`}, ErrParcelNotFound, 1},
		"address refused":  {answer{status: 422, body: `{"reason":"ADDRESS_NOT_SERVED"}`}, ErrAddressRefused, 1},
		"our key is wrong": {answer{status: 401, body: `{}`}, ErrCarrierUnavailable, 1},
		"down":             {answer{status: 502, body: `<html>`}, ErrCarrierUnavailable, 3},
		"200 but no data":  {answer{status: 200, body: `{"maintenance":true}`}, ErrCarrierUnavailable, 1},
		"come back in an hour": {answer{status: 429, body: `{}`,
			headers: map[string]string{"Retry-After": "3600"}}, ErrCarrierUnavailable, 1},
	} {
		t.Run(name, func(t *testing.T) {
			c, calls, _ := carrier(t, tc.answer)
			_, err := c.Book("order-1", "99 Main Road")
			coretest.RequireIs(t, err, tc.want)
			assert.Equal(t, tc.want.GetStatus(), err.GetStatus())
			assert.Equal(t, tc.calls, calls.Load(), "tries")
		})
	}
}

// #endregion outcomes

func TestBook_retriesWithTheSameKey(t *testing.T) {
	c, calls, headers := carrier(t, answer{status: 503, body: `{}`}, answer{status: 200, body: parcelJSON})
	_, err := c.Book("order-1", "99 Main Road")
	require.Nil(t, err)
	assert.EqualValues(t, 2, calls.Load())
	assert.Equal(t, "order-1", headers.Get("Idempotency-Key"))
}

func TestSend_anUnsafeCallIsTriedOnce(t *testing.T) {
	c, calls, _ := carrier(t, answer{status: 503, body: `{}`})
	_, err := c.send(call{method: http.MethodPost, path: "/parcels"})
	coretest.RequireIs(t, err, ErrCarrierUnavailable)
	assert.EqualValues(t, 1, calls.Load())
}

// Retry reads a timeout as "stop", so a slow carrier costs one callTimeout, not three.
func TestTrack_aTimeoutIsNotRetried(t *testing.T) {
	ctx := coretest.NewContext(t)
	calls := 0
	err := core.Retry(ctx, core.RetryPolicy{Attempts: 3, Base: time.Millisecond}, func(int) error {
		calls++
		return core.New(504, "UPSTREAM_TIMEOUT", "").WithCause(context.DeadlineExceeded)
	})
	require.Error(t, err)
	assert.Equal(t, 1, calls)
}
