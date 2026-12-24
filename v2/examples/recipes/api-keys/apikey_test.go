package apikeys

import (
	"net/http"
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

func newServer(t *testing.T) *coretest.Server {
	t.Helper()
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&APIKey{}))
	Mount(srv.Server, secret)
	return srv
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

func asUser(t *testing.T, id string) map[string]string {
	t.Helper()
	token, err := core.SignJWT(secret, jwt.MapClaims{"sub": id}, time.Hour)
	require.Nil(t, err)
	return bearer(token)
}

type issued struct {
	Key    string `json:"key"`
	APIKey APIKey `json:"api_key"`
}

func issue(t *testing.T, srv *coretest.Server, owner string) issued {
	t.Helper()
	var out issued
	srv.Post("/api-keys", map[string]any{"name": "warehouse sync", "expires_in_days": 30}, asUser(t, owner)).
		RequireStatus(http.StatusCreated).JSON(&out)
	return out
}

func TestKey_isShownOnceAndStoredHashed(t *testing.T) {
	srv := newServer(t)
	made := issue(t, srv, "u1")

	list := srv.Get("/api-keys", asUser(t, "u1")).RequireStatus(http.StatusOK)
	assert.Contains(t, list.String(), made.APIKey.Hint)
	assert.NotContains(t, list.String(), made.Key)

	row, err := repository.New[APIKey](srv.Context()).FindOne()
	require.Nil(t, err)
	assert.NotContains(t, row.KeyHash, made.Key)
	assert.NotContains(t, list.String(), row.KeyHash)
}

func TestOrders_acceptBothKindsOfToken(t *testing.T) {
	srv := newServer(t)
	made := issue(t, srv, "u1")

	assert.Equal(t, "user", srv.Get("/orders", asUser(t, "u1")).Map()["caller"])
	byKey := srv.Get("/orders", bearer(made.Key)).RequireStatus(http.StatusOK).Map()
	assert.Equal(t, map[string]any{"owner_id": "u1", "caller": "machine"}, byKey)
	srv.Get("/orders", bearer("shop_guess")).RequireStatus(http.StatusUnauthorized)
}

// #region revoke
func TestRevoke_takesEffectOnTheNextRequest(t *testing.T) {
	srv := newServer(t)
	made := issue(t, srv, "u1")
	path := "/api-keys/" + made.APIKey.ID

	srv.Delete(path, asUser(t, "u2")).RequireStatus(http.StatusNotFound) // not theirs
	srv.Get("/orders", bearer(made.Key)).RequireStatus(http.StatusOK)

	srv.Delete(path, asUser(t, "u1")).RequireStatus(http.StatusNoContent)
	srv.Get("/orders", bearer(made.Key)).RequireStatus(http.StatusUnauthorized)
}

// #endregion revoke

func TestKey_expires(t *testing.T) {
	srv := newServer(t)
	made := issue(t, srv, "u1")
	require.Nil(t, repository.New[APIKey](srv.Context()).Where("id = ?", made.APIKey.ID).
		Update("expires_at", time.Now().UTC().Add(-time.Second)))

	srv.Get("/orders", bearer(made.Key)).RequireStatus(http.StatusUnauthorized)
}

func TestKey_cannotManageKeys(t *testing.T) {
	srv := newServer(t)
	made := issue(t, srv, "u1")

	srv.Post("/api-keys", map[string]any{"name": "x", "expires_in_days": 1}, bearer(made.Key)).
		RequireStatus(http.StatusForbidden)
}

func TestKey_lastUsedIsWrittenOncePerMinute(t *testing.T) {
	srv := newServer(t)
	made := issue(t, srv, "u1")
	lastUsed := func() time.Time {
		srv.Get("/orders", bearer(made.Key)).RequireStatus(http.StatusOK)
		row, err := repository.New[APIKey](srv.Context()).FindOne("id = ?", made.APIKey.ID)
		require.Nil(t, err)
		require.NotNil(t, row.LastUsedAt)
		return *row.LastUsedAt
	}

	first := lastUsed()
	assert.True(t, first.Equal(lastUsed()))
}

func TestKey_databaseDownIsNotUnauthorized(t *testing.T) {
	srv := newServer(t)
	made := issue(t, srv, "u1")
	db, err := srv.Context().DB().DB()
	require.NoError(t, err)
	require.NoError(t, db.Close())

	srv.Get("/orders", bearer(made.Key)).RequireStatus(http.StatusInternalServerError)
}
