package testkit_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/examples/recipes/testkit"
	"github.com/pskclub/mine-core/v2/repository"
)

func withRates(up *testkit.Upstream) coretest.Option {
	return coretest.WithEnv(map[string]string{"rate_url": up.URL})
}

// #region use
func TestInvoice_pricedByTheRateAndDueIn30Days(t *testing.T) {
	t.Parallel()
	rates := testkit.NewUpstream(t, http.StatusOK, `{"baht":35}`)
	k := testkit.Serve(t, testkit.At("2026-01-31T10:00:00Z"), withRates(rates))

	invoice := k.As("user-1", "customer").Post("/invoices", map[string]any{"amount_usd": 100}).
		RequireStatus(http.StatusCreated).Map()

	assert.EqualValues(t, 3500, invoice["amount_baht"])
	assert.Equal(t, "2026-03-02T10:00:00Z", invoice["due_at"])
	assert.Equal(t, []string{"GET /rates/usd"}, rates.Calls())
}

func TestInvoice_notCreatedWhenTheRateIsDown(t *testing.T) {
	t.Parallel()
	k := testkit.Serve(t, time.Now, withRates(testkit.NewUpstream(t, http.StatusInternalServerError, `{}`)))

	body := k.As("user-1", "customer").Post("/invoices", map[string]any{"amount_usd": 100}).
		RequireStatus(http.StatusBadGateway).Error()
	assert.Equal(t, "RATE_UNAVAILABLE", body.Code)

	n, err := repository.New[testkit.Invoice](k.Context()).Count()
	coretest.RequireNoError(t, err)
	assert.Zero(t, n)
}

func TestInvoice_eachUserSeesTheirOwn(t *testing.T) {
	t.Parallel()
	k := testkit.Serve(t, time.Now)
	testkit.Seed(t, k.Context(),
		testkit.Invoice{ID: "a", UserID: "user-1", DueAt: time.Now()},
		testkit.Invoice{ID: "b", UserID: "user-2", DueAt: time.Now()},
	)

	items := k.As("user-1", "customer").Get("/invoices").RequireStatus(http.StatusOK).Map()["items"].([]any)
	assert.Len(t, items, 1)
	k.Anon.Get("/invoices").RequireStatus(http.StatusUnauthorized)
}

// #endregion use

// Without the single connection in NewApp some of these answer "no such table".
func TestKit_servesParallelRequests(t *testing.T) {
	t.Parallel()
	k := testkit.Serve(t, time.Now)
	user := k.As("user-1", "customer")

	codes := make(chan int, 20)
	for range cap(codes) {
		go func() { codes <- user.Get("/invoices").Code }()
	}
	for range cap(codes) {
		assert.Equal(t, http.StatusOK, <-codes)
	}
}

func TestKit_contextsDoNotShareRows(t *testing.T) {
	t.Parallel()
	first, second := testkit.NewContext(t), testkit.NewContext(t)
	testkit.Seed(t, first, testkit.Invoice{ID: "a", UserID: "user-1", DueAt: time.Now()})

	n, err := repository.New[testkit.Invoice](second).Count()
	coretest.RequireNoError(t, err)
	assert.Zero(t, n)
}

// #region postgres
// A rule only postgres enforces: sqlite takes any text in a sized column.
func TestInvoice_idLengthIsEnforced(t *testing.T) {
	t.Parallel()
	if !coretest.IsPostgres() {
		t.Skipf("set %s to run this on postgres", coretest.EnvDatabaseURL)
	}
	err := repository.New[testkit.Invoice](testkit.NewContext(t)).Create(&testkit.Invoice{
		ID: "this id is longer than the thirty-six characters", UserID: "user-1", DueAt: time.Now(),
	})
	coretest.RequireStatus(t, err, http.StatusInternalServerError)
}

// #endregion postgres
