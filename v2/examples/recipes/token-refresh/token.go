// Package tokenrefresh calls an API that wants a short-lived access token, with
// one token shared by every request and every pod.
package tokenrefresh

import (
	"context"
	"net/http"
	"time"

	core "github.com/pskclub/mine-core/v2"
)

var ErrAccountingUnavailable = core.New(http.StatusServiceUnavailable, "ACCOUNTING_UNAVAILABLE", "accounting cannot be reached right now")

const (
	tokenKey     = "accounting:token"
	tokenTimeout = 5 * time.Second
	// waitForToken is how long a caller waits for somebody else's refresh. Longer
	// than tokenTimeout: past it RememberOnce lets the caller fetch its own.
	waitForToken = 7 * time.Second
	// margin renews a token before it ends, so one that is valid when we read it
	// is still valid when the call arrives.
	margin = time.Minute
	// firstTTL stands until the real lifetime is known, a moment later.
	firstTTL = 5 * time.Minute
)

// #region token

type accessToken struct {
	Value     string `json:"access_token"`
	ExpiresIn int64  `json:"expires_in"` // seconds
}

type Client struct {
	ctx     core.IContext
	baseURL string
}

func New(ctx core.IContext) *Client {
	return &Client{ctx: ctx, baseURL: ctx.ENV().String("ACCOUNTING_URL")}
}

// token returns the shared token, fetching one when there is none.
//
// The refresh is detached from the request that happened to start it: the others
// are waiting for that same refresh. If it died with the request, the lock around
// it would stay on redis too, because releasing it needs a ctx that is alive.
func (c *Client) token() (string, core.IError) {
	ctx := c.ctx.WithContext(context.WithoutCancel(c.ctx))
	cache := ctx.Cache()

	fetched := false
	tok, err := core.RememberOnce(cache, tokenKey, firstTTL, waitForToken, func() (accessToken, error) {
		fetched = true
		tok, err := c.fetchToken(ctx)
		if err != nil {
			return accessToken{}, err // not cached: the next caller tries again
		}
		return *tok, nil
	})
	if err != nil {
		return "", err
	}
	if fetched {
		// RememberOnce wants the ttl before the call, the API tells it after.
		// The floor matters: zero or less deletes the key on redis and keeps it
		// for ever in the memory cache.
		ttl := max(time.Duration(tok.ExpiresIn)*time.Second-margin, time.Second)
		_, _ = cache.Expire(tokenKey, ttl)
	}
	return tok.Value, nil
}

func (c *Client) fetchToken(parent core.IContext) (*accessToken, core.IError) {
	ctx, cancel := context.WithTimeout(parent, tokenTimeout)
	defer cancel()
	var out accessToken
	r := core.Requester(ctx)
	req := r.R().SetResult(&out).SetFormData(map[string]string{
		"grant_type":    "client_credentials",
		"client_id":     parent.ENV().String("ACCOUNTING_CLIENT_ID"),
		"client_secret": parent.ENV().String("ACCOUNTING_CLIENT_SECRET"),
	})
	if _, err := r.Send(req, http.MethodPost, c.baseURL+"/oauth/token"); err != nil {
		return nil, err
	}
	if out.Value == "" {
		return nil, ErrAccountingUnavailable.WithMessage("the token endpoint answered without a token")
	}
	return &out, nil
}

// #endregion token

// #region call

// send runs one call with a token, and once more with a new one after a 401: the
// other side can revoke a token early, or forget it when it restarts.
func (c *Client) send(method, path string, body, out any) core.IError {
	for try := 1; ; try++ {
		token, err := c.token()
		if err != nil {
			return c.ctx.NewError(err, ErrAccountingUnavailable)
		}
		r := core.Requester(c.ctx)
		_, err = r.Send(r.R().SetAuthToken(token).SetBody(body).SetResult(out), method, c.baseURL+path)
		switch {
		case err == nil:
			return nil
		case err.GetStatus() == http.StatusUnauthorized && try == 1:
			c.forget(token)
		default:
			// A second 401 is a wrong secret or a missing permission. It is our
			// configuration, so our caller sees a 503 and never the 401.
			return c.ctx.NewError(err, ErrAccountingUnavailable)
		}
	}
}

// forget drops the token that was refused, unless somebody has replaced it since.
// Dropping whatever is there would make every 401 of one bad moment refresh again.
func (c *Client) forget(refused string) {
	if cur, err := core.GetJSON[accessToken](c.ctx.Cache(), tokenKey); err == nil && cur.Value == refused {
		core.Forget(c.ctx.Cache(), tokenKey)
	}
}

type Entry struct {
	ID     string `json:"id"`
	Amount int64  `json:"amount"`
}

func (c *Client) Post(amount int64) (*Entry, core.IError) {
	var out Entry
	if err := c.send(http.MethodPost, "/entries", map[string]int64{"amount": amount}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// #endregion call
