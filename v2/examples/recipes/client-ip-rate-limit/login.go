// Package clientipratelimit finds the caller's real address behind a proxy and
// limits a login route by that address and by the account being tried.
package clientipratelimit

import (
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

const (
	// an office or a mobile network is one address for many people
	perIP       = 30
	perIPWindow = time.Minute
	// a person who forgot a password needs a few tries, not hundreds
	perAccount       = 5
	perAccountWindow = 10 * time.Minute
)

var (
	ErrLogin       = core.New(http.StatusUnauthorized, "LOGIN_FAILED", "the email or password is wrong")
	ErrTooMany     = core.New(http.StatusTooManyRequests, "TOO_MANY_LOGIN_ATTEMPTS", "too many attempts, wait a while and try again")
	ErrProxyConfig = core.New(http.StatusInternalServerError, "INVALID_CONFIG", "TRUSTED_PROXIES must be a list of CIDR ranges")
)

// #region ip
// TrustProxies makes RealIP the caller's address: the last one in
// X-Forwarded-For that is not one of our own proxies. ranges is a comma
// separated list ("10.20.0.0/16"); empty means nothing is in front of us.
func TrustProxies(srv *core.Server, ranges string) core.IError {
	// echo trusts every private address unless told otherwise, and in a cluster
	// that is every other pod
	trust := []echo.TrustOption{echo.TrustLoopback(false), echo.TrustLinkLocal(false), echo.TrustPrivateNet(false)}
	for _, part := range strings.Split(ranges, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		_, network, err := net.ParseCIDR(part)
		if err != nil {
			return core.WrapAs(err, ErrProxyConfig, "trusted proxies")
		}
		trust = append(trust, echo.TrustIPRange(network))
	}
	srv.IPExtractor = echo.ExtractIPFromXFFHeader(trust...)
	return nil
}

// clientKey is what the IP limit counts. One IPv6 customer holds a whole /64,
// so counting single addresses would be no limit at all.
func clientKey(c *echo.Context) string {
	ip, err := netip.ParseAddr(c.RealIP())
	if err != nil {
		return "unknown" // never "": an empty key is not counted
	}
	if ip = ip.Unmap(); ip.Is4() {
		return ip.String()
	}
	network, _ := ip.Prefix(64)
	return network.String()
}

// #endregion ip

// #region cache
// LimitCache picks where the counters live. A service with no CACHE_* gets a
// disabled cache that counts nothing, so fall back to this process's memory:
// N replicas then allow N times the limit, which still stops a password list.
func LimitCache(app *core.App) core.ICache {
	if shared := app.Cache(); shared.Enabled() {
		return shared
	}
	app.Log().Warn("rate limits are counted per process: no cache is configured")
	return core.NewMemoryCache()
}

// #endregion cache

type LoginRequest struct {
	Email    *string `json:"email"`
	Password *string `json:"password"`
}

func (r *LoginRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("email", r.Email).Trim().Lower().Required().Email() // one account, one key
	v.Str("password", r.Password).Required().Max(200)
	return v.Error()
}

type LoginHandler struct {
	Limits core.ICache
	// Check verifies a password; see the login-jwt recipe for a real one.
	Check func(ctx core.IContext, email, password string) (bool, core.IError)
}

// #region login
func (h *LoginHandler) Mount(srv *core.Server) {
	srv.POST("/login", h.Login, core.RateLimit(h.Limits, perIP, perIPWindow, core.RateLimitKey(clientKey)))
}

func (h *LoginHandler) Login(c core.IHTTPContext) error {
	req := &LoginRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}

	// Here and not in RateLimitKey: the email is in the JSON body, which the
	// middleware has not read. Hashed, so the cache holds no list of customers.
	limits, key := h.Limits.WithContext(c), "login:account:"+utils.SHA256(*req.Email)
	// count, then look: reading first would let parallel guesses all see 4
	n, err := limits.Incr(key, 1, perAccountWindow)
	if err != nil {
		c.Log().Warn("login limit is not enforced", "err", err) // a cache outage must not stop logins
	}
	if n > perAccount {
		if left, err := limits.TTL(key); err == nil {
			c.Response().Header().Set("Retry-After", strconv.Itoa(int(left.Seconds())+1))
		}
		return c.NewError(nil, ErrTooMany) // also for an email we do not know
	}

	ok, err := h.Check(c, *req.Email, *req.Password)
	if err != nil {
		return c.NewError(err, err)
	}
	if !ok {
		return c.NewError(nil, ErrLogin)
	}
	core.Forget(limits, key) // the owner is in: old typos no longer count
	return c.JSON(http.StatusOK, map[string]any{"ok": true})
}

// #endregion login
