package idempotentcreate

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
)

const mugs = `{"items":[{"sku":"MUG","qty":2}]}`

func newServer(t *testing.T) *coretest.Server {
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&Order{}, &OrderItem{}))
	if !coretest.IsPostgres() {
		// every new connection to sqlite's :memory: is a new, empty database
		db, err := srv.Context().DB().DB()
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
	}
	// the token is the user id
	auth := core.NewAuth(func(_ context.Context, token string) (*core.ContextUser, error) {
		return &core.ContextUser{ID: token}, nil
	})
	Routes(srv.Server, auth.Middleware())
	return srv
}

func post(srv *coretest.Server, user, key, body string) *coretest.Response {
	return srv.Post("/orders", body, map[string]string{"Authorization": "Bearer " + user, "Idempotency-Key": key})
}

func requireRows(t *testing.T, srv *coretest.Server, orders, items int64) {
	t.Helper()
	n, err := repository.New[Order](srv.Context()).Count()
	coretest.RequireNoError(t, err)
	assert.Equal(t, orders, n, "orders")
	n, err = repository.New[OrderItem](srv.Context()).Count()
	coretest.RequireNoError(t, err)
	assert.Equal(t, items, n, "items")
}

// #region together
func TestSameKeyAtTheSameTimeCreatesOneOrder(t *testing.T) {
	t.Parallel()
	srv := newServer(t)

	const requests = 8
	ids := make([]string, requests)
	var wg sync.WaitGroup
	for i := range requests {
		wg.Go(func() {
			var o Order
			post(srv, "ann", "k1", mugs).JSON(&o)
			ids[i] = o.ID
		})
	}
	wg.Wait()

	for _, id := range ids {
		assert.NotEmpty(t, id)
		assert.Equal(t, ids[0], id, "every caller is told about the same order")
	}
	requireRows(t, srv, 1, 1)
}

// #endregion together

func TestRetryGetsTheFirstAnswer(t *testing.T) {
	t.Parallel()
	srv := newServer(t)

	first := post(srv, "ann", "k1", mugs).RequireStatus(http.StatusCreated)
	assert.Empty(t, first.Header.Get("Idempotency-Replayed"))
	retry := post(srv, "ann", "k1", ` { "items": [ {"qty":2, "sku":"MUG"} ] } `).RequireStatus(http.StatusCreated)
	assert.Equal(t, "true", retry.Header.Get("Idempotency-Replayed"))
	assert.Equal(t, first.Map()["id"], retry.Map()["id"])
	assert.Equal(t, first.Map()["items"], retry.Map()["items"])
	requireRows(t, srv, 1, 1)
}

func TestKeyIsRefusedForAnotherBodyAndSeparatePerBuyer(t *testing.T) {
	t.Parallel()
	srv := newServer(t)
	post(srv, "ann", "k1", mugs).RequireStatus(http.StatusCreated)

	reused := post(srv, "ann", "k1", `{"items":[{"sku":"MUG","qty":3}]}`).RequireStatus(http.StatusUnprocessableEntity)
	assert.Equal(t, "IDEMPOTENCY_KEY_REUSED", reused.Error().Code)

	post(srv, "ann", "k2", mugs).RequireStatus(http.StatusCreated) // a second order on purpose
	bob := post(srv, "bob", "k1", mugs).RequireStatus(http.StatusCreated)
	assert.Empty(t, bob.Header.Get("Idempotency-Replayed"))
	requireRows(t, srv, 3, 3)

	missing := post(srv, "ann", "", mugs).RequireStatus(http.StatusBadRequest).Error()
	assert.Equal(t, coretest.FieldError{Code: "REQUIRED", In: "header", Message: missing.Fields["Idempotency-Key"].Message},
		missing.Fields["Idempotency-Key"])
}

func TestFailedCreateFreesTheKey(t *testing.T) {
	t.Parallel()
	srv := newServer(t)
	req := &PlaceRequest{Key: utils.ToPointer("k1"), Items: []PlaceItem{{SKU: utils.ToPointer("MUG"), Qty: utils.ToPointer[int64](0)}}}

	_, _, err := Place(srv.Context(), "ann", req) // the items break the check constraint
	require.NotNil(t, err)
	requireRows(t, srv, 0, 0)
	post(srv, "ann", "k1", mugs).RequireStatus(http.StatusCreated)
}
