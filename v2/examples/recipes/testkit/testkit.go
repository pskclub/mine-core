package testkit

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
)

// #region fixture
const jwtSecret = "test-secret-test-secret-test-secret"

// NewApp is the one place that says what a test of this service runs on. A test
// adds or overrides with its own options.
func NewApp(t *testing.T, extra ...coretest.Option) *core.App {
	t.Helper()

	app := coretest.NewApp(t, append([]coretest.Option{
		coretest.WithAutoMigrate(AllModels()...),
		coretest.WithEnv(map[string]string{"jwt_secret": jwtSecret, "log_level": "error"}),
		coretest.WithAppOptions(
			core.WithCache("default", core.NewMemoryCache()),
			core.WithMailer(core.NewMemoryMailer()),
			core.WithStorage(core.NewMemoryStorage()),
		),
	}, extra...)...)

	// sqlite in memory gives every connection a database of its own, so requests
	// in parallel must share one or they find no tables
	if !coretest.IsPostgres() {
		if db, err := app.NewContext(t.Context()).DB().DB(); err == nil {
			db.SetMaxOpenConns(1)
		}
	}
	return app
}

// NewContext is for the tests of a service or a store, where there is no HTTP.
func NewContext(t *testing.T, extra ...coretest.Option) core.IContext {
	t.Helper()
	return NewApp(t, extra...).NewContext(t.Context(), core.ModeTest)
}

// #endregion fixture

// #region kit
// Kit is the whole service on a socket.
type Kit struct {
	App  *core.App
	Anon *coretest.Client
	t    *testing.T
}

func Serve(t *testing.T, now func() time.Time, extra ...coretest.Option) *Kit {
	t.Helper()

	app := NewApp(t, extra...)
	mods, err := Modules(now) // the same call main makes
	coretest.RequireNoError(t, err)

	e := core.NewHTTPServer(app, nil)
	mods.MountHTTP(e)
	return &Kit{App: app, Anon: coretest.Serve(t, e), t: t}
}

// As signs the token itself instead of going through the login route: the tests
// of a hundred other routes should not each pay for a password hash.
func (k *Kit) As(userID, role string) *coretest.Client {
	k.t.Helper()

	token, err := core.SignJWT(jwtSecret, jwt.MapClaims{"sub": userID, "role": role}, time.Hour)
	coretest.RequireNoError(k.t, err)
	return coretest.NewClient(k.t, k.Anon.BaseURL(), coretest.WithHeader("Authorization", "Bearer "+token))
}

// Context is on the pools the service uses, for seeding and asserting.
func (k *Kit) Context() core.IContext { return k.App.NewContext(k.t.Context(), core.ModeTest) }

// #endregion kit

// #region helpers
// At stops the clock.
func At(value string) func() time.Time {
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err) // a typo in a test, seen the first time it runs
	}
	return func() time.Time { return at }
}

// Seed writes rows straight to the table, so a broken Create fails the test of
// Create and not every test that needed a row.
func Seed[T any](t *testing.T, ctx core.IContext, rows ...T) {
	t.Helper()
	if err := ctx.DB().Create(&rows).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}
}

// Upstream answers like somebody else's API and remembers what it was asked.
type Upstream struct {
	URL   string
	mu    sync.Mutex
	calls []string
}

func NewUpstream(t *testing.T, status int, body string) *Upstream {
	t.Helper()

	up := &Upstream{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up.mu.Lock()
		up.calls = append(up.calls, r.Method+" "+r.URL.RequestURI())
		up.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	up.URL = srv.URL
	return up
}

// Calls is every request so far, as "GET /rates/usd".
func (u *Upstream) Calls() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.calls...)
}

// #endregion helpers
