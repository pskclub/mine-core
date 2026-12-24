package tokenrefresh

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
)

// accounting is the other side: it accepts only the last token it gave out.
type accounting struct {
	mu        sync.Mutex
	issued    int
	posts     int
	revoked   bool // nothing is accepted until a new token is issued
	broken    bool // nothing is ever accepted
	expiresIn int
}

func (l *accounting) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/oauth/token" {
		l.issued++
		l.revoked = false
		_, _ = fmt.Fprintf(w, `{"access_token":"t%d","expires_in":%d}`, l.issued, l.expiresIn)
		return
	}
	l.posts++
	if l.broken || l.revoked || r.Header.Get("Authorization") != fmt.Sprintf("Bearer t%d", l.issued) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	_, _ = w.Write([]byte(`{"id":"e1","amount":5}`))
}

func setup(t *testing.T) (*accounting, core.IContext) {
	t.Helper()
	l := &accounting{expiresIn: 900}
	srv := httptest.NewServer(l)
	t.Cleanup(srv.Close)
	return l, coretest.NewContext(t,
		coretest.WithAppOptions(core.WithCache("default", core.NewMemoryCache())),
		coretest.WithEnv(map[string]string{"accounting_url": srv.URL, "accounting_client_id": "id", "accounting_client_secret": "s"}))
}

// #region once

func TestToken_manyRequestsOneRefresh(t *testing.T) {
	l, ctx := setup(t)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			entry, err := New(ctx).Post(5)
			assert.Nil(t, err)
			assert.Equal(t, "e1", entry.ID)
		})
	}
	wg.Wait()
	assert.Equal(t, 1, l.issued)

	ttl, err := ctx.Cache().TTL(tokenKey)
	require.Nil(t, err)
	assert.InDelta(t, (14 * time.Minute).Seconds(), ttl.Seconds(), 5, "900s less the margin")
}

// #endregion once

// #region refused

func TestSend_aRevokedTokenIsReplacedOnce(t *testing.T) {
	l, ctx := setup(t)
	_, err := New(ctx).Post(5)
	require.Nil(t, err)

	l.revoked = true
	_, err = New(ctx).Post(5)
	require.Nil(t, err, "the caller never notices")
	assert.Equal(t, 2, l.issued)
	assert.Equal(t, 3, l.posts)
}

func TestSend_aSecond401StopsAndIsNotShownToTheCaller(t *testing.T) {
	l, ctx := setup(t)
	l.broken = true
	_, err := New(ctx).Post(5)
	coretest.RequireIs(t, err, ErrAccountingUnavailable)
	coretest.RequireStatus(t, err, http.StatusServiceUnavailable)
	assert.Equal(t, 2, l.posts)
}

// #endregion refused

func TestForget_keepsATokenSomebodyElseRenewed(t *testing.T) {
	_, ctx := setup(t)
	c := New(ctx)
	require.Nil(t, ctx.Cache().Set(tokenKey, accessToken{Value: "new"}, time.Minute))
	c.forget("old")
	got, err := c.token()
	require.Nil(t, err)
	assert.Equal(t, "new", got)
}

func TestToken_aShortLifeNeverBecomesForever(t *testing.T) {
	l, ctx := setup(t)
	l.expiresIn = 30 // shorter than the margin
	_, err := New(ctx).token()
	require.Nil(t, err)
	ttl, err := ctx.Cache().TTL(tokenKey)
	require.Nil(t, err)
	assert.LessOrEqual(t, ttl, time.Second)
	assert.Positive(t, ttl)
}

func TestToken_refreshSurvivesTheRequestThatStartedIt(t *testing.T) {
	_, ctx := setup(t)
	gone, cancel := context.WithCancel(ctx)
	cancel()
	_, err := New(ctx.WithContext(gone)).token()
	require.Nil(t, err)
}
