package permissions

import (
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

const secret = "a-secret-only-for-this-test"

func as(t *testing.T, id string, roles ...string) map[string]string {
	t.Helper()
	token, err := core.SignJWT(secret, jwt.MapClaims{"sub": id, "roles": roles}, time.Hour)
	require.Nil(t, err)
	return map[string]string{"Authorization": "Bearer " + token}
}

func newServer(t *testing.T) *coretest.Server {
	t.Helper()
	srv := coretest.NewServer(t)
	srv.App().RegisterAuth("default", core.NewAuth(RolesInToken(secret)))
	Routes(srv.Server)
	return srv
}

// #region walk

// open lists every route that is meant to work without a permission, and what
// it answers to nobody and to somebody with no role at all.
var open = map[string]struct{ nobody, noRole int }{
	"GET /healthz": {http.StatusOK, http.StatusOK},
	"GET /me":      {http.StatusUnauthorized, http.StatusOK},
}

var param = regexp.MustCompile(`:\w+`)

// unguarded calls every registered route, so a new one is covered without
// anybody adding it here.
func unguarded(t *testing.T, srv *coretest.Server) []string {
	t.Helper()
	var bad []string
	for _, route := range srv.Router().Routes() {
		name, path := route.Method+" "+route.Path, param.ReplaceAllString(route.Path, "1")
		want, listed := open[name]
		if !listed {
			want.nobody, want.noRole = http.StatusUnauthorized, http.StatusForbidden
		}
		if srv.Do(route.Method, path, nil).Code != want.nobody ||
			srv.Do(route.Method, path, nil, as(t, "u1")).Code != want.noRole {
			bad = append(bad, name)
		}
	}
	return bad
}

func TestRoutes_everyOneIsGuarded(t *testing.T) {
	assert.Empty(t, unguarded(t, newServer(t)))
}

// #endregion walk

func TestRoutes_theWalkFindsAForgottenGuard(t *testing.T) {
	srv := newServer(t)
	srv.DELETE("/orders/:id", ok)
	srv.GET("/reports", ok, SignedIn(srv.Server)) // signed in, but no permission stated

	assert.ElementsMatch(t, []string{"DELETE /orders/:id", "GET /reports"}, unguarded(t, srv))
}

func TestRequirePermission(t *testing.T) {
	srv := newServer(t)

	srv.Get("/orders/7", as(t, "u1", "support")).RequireStatus(http.StatusOK)
	refused := srv.Post("/orders/7/refund", nil, as(t, "u1", "support")).RequireStatus(http.StatusForbidden)
	assert.Contains(t, refused.Error().Message, OrdersRefund)
	srv.Post("/orders/7/refund", nil, as(t, "u1", "support", "finance")).RequireStatus(http.StatusOK)
	srv.Get("/orders", as(t, "u1", "unheard-of")).RequireStatus(http.StatusForbidden)

	assert.Equal(t, []any{OrdersRead}, srv.Get("/me", as(t, "u1", "support")).Map()["permissions"])
	assert.Equal(t, []any{}, srv.Get("/me", as(t, "u1")).Map()["permissions"])
}

func TestRolesInDB_changeCountsFromTheNextRequest(t *testing.T) {
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&StaffRole{}))
	srv.App().RegisterAuth("default", core.NewAuth(RolesInDB(srv.App(), secret)))
	Routes(srv.Server)
	roles := repository.New[StaffRole](srv.Context())
	require.Nil(t, roles.Create(&StaffRole{StaffID: "u1", Role: "finance"}))
	token := as(t, "u1", "owner") // what the token claims is not asked

	srv.Post("/orders/7/refund", nil, token).RequireStatus(http.StatusOK)
	srv.Put("/staff/2/roles", nil, token).RequireStatus(http.StatusForbidden)

	require.Nil(t, roles.Delete("staff_id = ?", "u1"))
	srv.Post("/orders/7/refund", nil, token).RequireStatus(http.StatusForbidden)
}
