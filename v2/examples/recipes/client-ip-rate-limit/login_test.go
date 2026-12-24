package clientipratelimit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
)

func server(t *testing.T, limits core.ICache, proxies string) *coretest.Server {
	srv := coretest.NewServer(t)
	require.Nil(t, TrustProxies(srv.Server, proxies))
	(&LoginHandler{Limits: limits, Check: func(_ core.IContext, _, password string) (bool, core.IError) {
		return password == "right", nil
	}}).Mount(srv.Server)
	srv.GET("/ip", func(c core.IHTTPContext) error { return c.String(http.StatusOK, c.RealIP()) })
	return srv
}

func send(srv *coretest.Server, method, path, body, peer, forwarded string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = peer
	req.Header.Set("Content-Type", "application/json")
	if forwarded != "" {
		req.Header.Set("X-Forwarded-For", forwarded)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func login(srv *coretest.Server, email, password, ip string) *httptest.ResponseRecorder {
	return send(srv, http.MethodPost, "/login", fmt.Sprintf(`{"email":%q,"password":%q}`, email, password), "10.20.0.9:4000", ip)
}

// allowed counts how many of n wrong passwords, each from a new address, are looked at.
func allowed(srv *coretest.Server, n int) (count int) {
	for i := range n {
		if login(srv, "a@shop.test", "wrong", fmt.Sprintf("203.0.113.%d", i)).Code == http.StatusUnauthorized {
			count++
		}
	}
	return count
}

// #region ip
func TestRealIP(t *testing.T) {
	const proxy = "10.20.0.9:4000"
	for name, tc := range map[string]struct{ trusted, peer, forwarded, want string }{
		"through the proxy":              {"10.20.0.0/16", proxy, "203.0.113.7", "203.0.113.7"},
		"client forged a first entry":    {"10.20.0.0/16", proxy, "1.1.1.1, 203.0.113.7", "203.0.113.7"},
		"two proxies of ours":            {"10.20.0.0/16,198.51.100.0/24", proxy, "203.0.113.7, 198.51.100.4", "203.0.113.7"},
		"another pod forges the header":  {"10.20.0.0/16", "10.99.0.3:5000", "203.0.113.7", "10.99.0.3"},
		"no proxy, header sent directly": {"", "203.0.113.7:5000", "1.1.1.1", "203.0.113.7"},
		"proxy forgotten in the config":  {"", proxy, "203.0.113.7", "10.20.0.9"}, // everybody is one client
	} {
		srv := server(t, core.NewMemoryCache(), tc.trusted)
		assert.Equal(t, tc.want, send(srv, http.MethodGet, "/ip", "", tc.peer, tc.forwarded).Body.String(), name)
	}
	require.ErrorIs(t, TrustProxies(coretest.NewServer(t).Server, "10.20.0.1"), ErrProxyConfig)
}

// #endregion ip

func TestLogin_perIP(t *testing.T) {
	srv := server(t, core.NewMemoryCache(), "10.20.0.0/16")
	for i := range perIP { // a new account each time, so only the address is limited
		require.Equal(t, http.StatusUnauthorized, login(srv, fmt.Sprintf("u%d@shop.test", i), "wrong", fmt.Sprintf("2001:db8:1:1::%x", i+1)).Code)
	}
	assert.Equal(t, http.StatusTooManyRequests, login(srv, "x@shop.test", "right", "2001:db8:1:1::ffff").Code, "same /64")
	assert.Equal(t, http.StatusOK, login(srv, "x@shop.test", "right", "2001:db8:1:2::1").Code, "next door")
}

func TestLogin_perAccount(t *testing.T) {
	srv := server(t, core.NewMemoryCache(), "10.20.0.0/16")
	for range 2 { // a success in between starts the count again
		require.Equal(t, perAccount-1, allowed(srv, perAccount-1))
		require.Equal(t, http.StatusOK, login(srv, " A@shop.test", "right", "203.0.113.200").Code)
	}
	require.Equal(t, perAccount, allowed(srv, 20))
	res := login(srv, "a@shop.test", "right", "203.0.113.201")
	assert.Equal(t, http.StatusTooManyRequests, res.Code)
	assert.NotEmpty(t, res.Header().Get("Retry-After"))
	assert.Equal(t, http.StatusOK, login(srv, "b@shop.test", "right", "203.0.113.201").Code)
}

// #region noredis
// down is a redis that was configured and then went away.
type down struct{ core.ICache }

func (d down) WithContext(context.Context) core.ICache { return d }
func (d down) Incr(string, int64, time.Duration) (int64, core.IError) {
	return 0, core.Wrap(errors.New("connection refused"), "cache: incr")
}

func TestLimit_withoutRedis(t *testing.T) {
	const tries, proxies = 20, "10.20.0.0/16"

	assert.Equal(t, tries, allowed(server(t, core.NewNoopCache(), proxies), tries), "disabled cache: no limit at all")
	assert.Equal(t, tries, allowed(server(t, down{core.NewMemoryCache()}, proxies), tries), "redis down: no limit until it is back")

	// memory: limited, but every replica counts for itself
	app := coretest.NewApp(t)
	require.False(t, app.Cache().Enabled())
	pod1, pod2 := server(t, LimitCache(app), proxies), server(t, LimitCache(app), proxies)
	assert.Equal(t, 2*perAccount, allowed(pod1, tries)+allowed(pod2, tries))
}

// #endregion noredis
