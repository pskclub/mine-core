// Package upstreamclient is a typed client for another company's HTTP API: a
// parcel carrier with one call that reads and one that creates.
package upstreamclient

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/go-resty/resty/v2"

	core "github.com/pskclub/mine-core/v2"
)

// #region errors

// What our callers see. The carrier's own codes stop in this file: a frontend
// that switches on them breaks the day we change carrier.
var (
	ErrParcelNotFound     = core.New(http.StatusNotFound, "PARCEL_NOT_FOUND", "no parcel has this tracking number")
	ErrAddressRefused     = core.New(http.StatusBadRequest, "ADDRESS_REFUSED", "the carrier does not deliver to this address")
	ErrCarrierUnavailable = core.New(http.StatusServiceUnavailable, "CARRIER_UNAVAILABLE", "the carrier cannot be reached right now")
)

// #endregion errors

const (
	callTimeout = 3 * time.Second // one try
	maxWait     = 2 * time.Second // the longest Retry-After worth waiting while a user looks on
)

// Parcel is our shape. parcelDTO is theirs, and stays unexported.
type Parcel struct {
	Tracking  string
	Delivered bool
}

type parcelDTO struct {
	TrackingNo string `json:"tracking_no"`
	StatusCode string `json:"status_code"`
}

type carrierFailure struct {
	Reason string `json:"reason"`
}

type Client struct {
	ctx     core.IContext
	baseURL string
	apiKey  string
}

func New(ctx core.IContext) *Client {
	return &Client{ctx: ctx, baseURL: ctx.ENV().String("CARRIER_URL"), apiKey: ctx.ENV().String("CARRIER_API_KEY")}
}

// #region calls

func (c *Client) Track(tracking string) (*Parcel, core.IError) {
	return c.send(call{method: http.MethodGet, path: "/parcels/{tracking}",
		params: map[string]string{"tracking": tracking}, repeatable: true})
}

// Book creates a parcel. The order id goes along as the idempotency key, and only
// that makes the POST safe to repeat: the carrier answers a second one with the
// parcel it already made.
func (c *Client) Book(orderID, address string) (*Parcel, core.IError) {
	return c.send(call{method: http.MethodPost, path: "/parcels",
		body: map[string]string{"address": address}, idempotencyKey: orderID, repeatable: true})
}

// #endregion calls

type call struct {
	method, path   string
	params         map[string]string
	body           any
	idempotencyKey string
	repeatable     bool
}

// #region send

func (c *Client) send(in call) (*Parcel, core.IError) {
	policy := core.RetryPolicy{Attempts: 3, Base: 100 * time.Millisecond, RetryIf: func(err error) bool {
		status := core.From(err).GetStatus()
		return in.repeatable && (status == http.StatusTooManyRequests || status >= 500)
	}}
	if !in.repeatable {
		policy.Attempts = 1
	}

	var out parcelDTO
	var fail carrierFailure
	err := core.Retry(c.ctx, policy, func(int) error {
		// A fresh deadline per try, derived from the caller's: whichever is
		// shorter wins, and the shared client keeps its own setting.
		ctx, cancel := context.WithTimeout(c.ctx, callTimeout)
		defer cancel()

		out, fail = parcelDTO{}, carrierFailure{}
		r := core.Requester(ctx)
		req := r.R().SetAuthToken(c.apiKey).SetPathParams(in.params).SetResult(&out).SetError(&fail)
		if in.body != nil {
			req.SetBody(in.body)
		}
		if in.idempotencyKey != "" {
			req.SetHeader("Idempotency-Key", in.idempotencyKey)
		}
		resp, err := r.Send(req, in.method, c.baseURL+in.path)
		if err == nil {
			return nil
		}
		wait := retryAfter(resp)
		if wait > maxWait {
			return core.RetryStop(err) // Retry would sleep through all of it
		}
		return core.From(err).WithRetryAfter(wait)
	})
	if err != nil {
		return nil, c.ours(core.From(err), fail)
	}
	if out.TrackingNo == "" {
		// 200, but not a parcel: a login page, a maintenance page, a new format.
		return nil, c.ctx.NewError(nil, ErrCarrierUnavailable, "why", "answer without tracking_no")
	}
	return &Parcel{Tracking: out.TrackingNo, Delivered: out.StatusCode == "DLV"}, nil
}

// retryAfter is what a 429 or 503 asked for. The requester does not read it.
func retryAfter(resp *resty.Response) time.Duration {
	if resp == nil {
		return 0
	}
	seconds, _ := strconv.Atoi(resp.Header().Get("Retry-After"))
	return time.Duration(seconds) * time.Second
}

// #endregion send

// #region map

// ours turns every way the call can end badly into one of our errors. NewError
// keeps the original as the cause, for the log and Sentry.
func (c *Client) ours(err core.IError, fail carrierFailure) core.IError {
	switch {
	case err.GetCode() == "REQUEST_CANCELED":
		return err // our own caller left: nobody's fault, and not an incident
	case err.GetStatus() == http.StatusNotFound:
		return ErrParcelNotFound
	case fail.Reason == "ADDRESS_NOT_SERVED":
		return ErrAddressRefused
	default: // 401, 429, 5xx, timeout, refused: ours or theirs to fix, never the caller's
		return c.ctx.NewError(err, ErrCarrierUnavailable, "carrier_status", err.GetStatus(), "carrier_reason", fail.Reason)
	}
}

// #endregion map
