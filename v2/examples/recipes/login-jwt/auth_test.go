package loginjwt

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
)

const secret = "a-secret-only-for-this-test"

func newServer(t *testing.T) *coretest.Server {
	t.Helper()
	srv := coretest.NewServer(t,
		coretest.WithAutoMigrate(&Account{}),
		coretest.WithEnv(map[string]string{"jwt_secret": secret}))
	require.Nil(t, Mount(srv.Server))
	srv.Post("/auth/register", map[string]any{
		"email": " Ann@Example.com ", "name": "Ann", "password": "correct horse",
	}).RequireStatus(http.StatusCreated)
	return srv
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

// One server for all of these: every register and login costs a real bcrypt.
func TestAPI(t *testing.T) {
	srv := newServer(t)

	t.Run("login, then me", func(t *testing.T) {
		res := srv.Post("/auth/login", map[string]any{"email": "ann@example.com", "password": "correct horse"}).
			RequireStatus(http.StatusOK).Map()
		me := srv.Get("/me", bearer(res["access_token"].(string))).RequireStatus(http.StatusOK)

		assert.Equal(t, "ann@example.com", me.Map()["email"])
		assert.NotContains(t, me.String(), "password")
	})

	t.Run("me refuses bad tokens", func(t *testing.T) {
		sign := func(claims jwt.MapClaims, key string) string {
			token, err := core.JWTSign(claims, key)
			require.Nil(t, err)
			return token
		}
		hour := time.Now().Add(time.Hour).Unix()

		srv.Get("/me").RequireStatus(http.StatusUnauthorized)
		for name, token := range map[string]string{
			"expired":         sign(jwt.MapClaims{"sub": "x", "exp": time.Now().Add(-time.Minute).Unix()}, secret),
			"another key":     sign(jwt.MapClaims{"sub": "x", "exp": hour}, "another-key"),
			"no subject":      sign(jwt.MapClaims{"exp": hour}, secret),
			"account deleted": sign(jwt.MapClaims{"sub": "gone", "exp": hour}, secret),
		} {
			assert.Equal(t, http.StatusUnauthorized, srv.Get("/me", bearer(token)).Code, name)
		}
	})

	t.Run("register refuses a taken email and a password bcrypt cannot hash", func(t *testing.T) {
		taken := srv.Post("/auth/register", map[string]any{"email": "ANN@example.com", "name": "Ann", "password": "correct horse"})
		assert.Equal(t, "EMAIL_TAKEN", taken.RequireStatus(http.StatusConflict).Error().Code)

		// 25 Thai characters are 75 bytes
		long := srv.Post("/auth/register", map[string]any{"email": "b@example.com", "name": "B", "password": strings.Repeat("ก", 25)})
		assert.Equal(t, map[string]string{"password": "PASSWORD_TOO_LONG"}, long.RequireStatus(http.StatusBadRequest).FieldCodes())
	})
}

// #region same-answer
func TestLogin_unknownEmailAndWrongPasswordAnswerTheSame(t *testing.T) {
	srv := newServer(t)

	wrong := srv.Post("/auth/login", map[string]any{"email": "ann@example.com", "password": "wrong"})
	unknown := srv.Post("/auth/login", map[string]any{"email": "bob@example.com", "password": "wrong"})

	wrong.RequireStatus(http.StatusUnauthorized)
	assert.Equal(t, "INVALID_CREDENTIALS", wrong.Error().Code)
	assert.Equal(t, wrong.Code, unknown.Code)
	assert.Equal(t, wrong.String(), unknown.String())
}

// #endregion same-answer

func TestMount_needsASecret(t *testing.T) {
	coretest.RequireCode(t, Mount(coretest.NewServer(t).Server), "CONFIG_ERROR")
}
