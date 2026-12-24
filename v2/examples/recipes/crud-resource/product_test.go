package crudresource

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/utils"
)

func newServer(t *testing.T) *coretest.Server {
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&Product{}))
	Routes(srv.Server)
	return srv
}

func createProduct(srv *coretest.Server, body string) (p Product) {
	srv.Post("/products", body).RequireStatus(http.StatusCreated).JSON(&p)
	return p
}

// #region patch
func TestPatchChangesOnlyWhatWasSent(t *testing.T) {
	t.Parallel()
	srv := newServer(t)
	mug := createProduct(srv, `{"sku":"MUG-1","name":"Mug","price_satang":15000}`)
	path := "/products/" + mug.ID

	var got Product
	// false and 0 are values, not "nothing to change"; sending its own sku back is fine
	srv.Patch(path, `{"sku":"MUG-1","active":false,"price_satang":0}`).RequireStatus(http.StatusOK)
	srv.Get(path).RequireStatus(http.StatusOK).JSON(&got)
	assert.False(t, got.Active)
	assert.Zero(t, got.PriceSatang)
	assert.Equal(t, "Mug", got.Name, "a field that was not sent keeps its value")
}

// #endregion patch

func TestRejectedInput(t *testing.T) {
	t.Parallel()
	srv := newServer(t)
	mug := createProduct(srv, `{"sku":"MUG-1","name":"Mug","price_satang":15000}`)
	createProduct(srv, `{"sku":"CAP-1","name":"Cap","price_satang":0}`)

	for name, tc := range map[string]struct{ method, path, body, field, code string }{
		"missing price":     {"POST", "/products", `{"sku":"A","name":"A"}`, "price_satang", "REQUIRED"},
		"spaces as a name":  {"POST", "/products", `{"sku":"A","name":"  ","price_satang":1}`, "name", "REQUIRED"},
		"sku taken":         {"POST", "/products", `{"sku":" MUG-1 ","name":"A","price_satang":1}`, "sku", "UNIQUE"},
		"another row's sku": {"PATCH", "/products/" + mug.ID, `{"sku":"CAP-1"}`, "sku", "UNIQUE"},
		"blank on patch":    {"PATCH", "/products/" + mug.ID, `{"name":""}`, "name", "BLANK"},
		"negative on patch": {"PATCH", "/products/" + mug.ID, `{"price_satang":-1}`, "price_satang", "INVALID_NUMBER_MIN"},
		"malformed id":      {"PATCH", "/products/nope", `{"sku":"X"}`, "id", "INVALID_UUID"},
	} {
		body := srv.Do(tc.method, tc.path, tc.body).RequireStatus(http.StatusBadRequest).Error()
		assert.Equal(t, tc.code, body.Fields[tc.field].Code, name)
	}
}

func TestDeleteThenEveryRouteIs404(t *testing.T) {
	t.Parallel()
	srv := newServer(t)
	mug := createProduct(srv, `{"sku":"MUG-1","name":"Mug","price_satang":15000}`)
	path := "/products/" + mug.ID

	res := srv.Delete(path).RequireStatus(http.StatusNoContent)
	assert.Empty(t, res.Body)

	for _, p := range []string{path, "/products/" + utils.NewUUID()} {
		assert.Equal(t, "PRODUCT_NOT_FOUND", srv.Get(p).RequireStatus(http.StatusNotFound).Error().Code)
		srv.Patch(p, `{"name":"X"}`).RequireStatus(http.StatusNotFound)
		srv.Delete(p).RequireStatus(http.StatusNotFound)
	}
	assert.EqualValues(t, 0, srv.Get("/products").RequireStatus(http.StatusOK).Map()["total"])
}
