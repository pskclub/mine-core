package core

import (
	"bytes"
	"context"
	"net/http"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tokens accepts one token and names its holder.
func tokens(token string, user ContextUser) *Auth {
	return NewAuth(func(_ context.Context, got string) (*ContextUser, error) {
		if got != token {
			return nil, errUnauthorized("unknown token")
		}
		return &user, nil
	})
}

func status(e *Server, path string, headers map[string]string) int {
	return doWithHeaders(e, http.MethodGet, path, "", headers).Code
}

func TestAppAuth_namesAreSeparateLocks(t *testing.T) {
	app := newHTTPTestApp(t)
	app.RegisterAuth("default", tokens("customer", ContextUser{ID: "c"}))
	app.RegisterAuth("admin", tokens("staff", ContextUser{ID: "s"}))
	e := NewHTTPServer(app, nil)
	e.GET("/notes", okHandler, app.Auth().Middleware())
	e.GET("/admin", okHandler, app.Auth("admin").Middleware())

	assert.Equal(t, http.StatusOK, status(e, "/notes", bearer("customer")))
	assert.Equal(t, http.StatusOK, status(e, "/admin", bearer("staff")))
	assert.Equal(t, http.StatusUnauthorized, status(e, "/admin", bearer("customer")),
		"a customer's token is not in the staff table")
	assert.Equal(t, http.StatusUnauthorized, status(e, "/notes", bearer("staff")))
}

// A guard that is missing must refuse, whoever asks and however: the route of an
// Optional is the one that would otherwise answer 200.
func TestAppAuth_unregisteredRefusesEverything(t *testing.T) {
	var logged bytes.Buffer
	env := mustEnv(t, map[string]string{"ENV": "test", "SERVICE": "http-test"})
	app, err := NewApp(env, WithLogger(NewLoggerTo(&logged, env)))
	require.Nil(t, err)
	e := NewHTTPServer(app, nil)

	missing := app.Auth("admin")
	assert.Contains(t, logged.String(), "auth is not configured", "said while routes are registered, not at the first request")
	assert.Contains(t, logged.String(), "admin")

	pass := func(*echo.Context, *ContextUser) error { return nil }
	for path, mw := range map[string]echo.MiddlewareFunc{
		"/middleware": missing.Middleware(),
		"/optional":   missing.Optional(),
		"/role":       missing.RequireRole("admin"),
		"/require":    missing.Require(pass),
	} {
		e.GET(path, okHandler, mw)
		assert.Equal(t, http.StatusInternalServerError, status(e, path, nil), path)
		assert.Equal(t, http.StatusInternalServerError, status(e, path, bearer("any")), path)
	}

	app.RegisterAuth("nil", nil)
	assert.NotNil(t, app.Auth("nil"), "a nil registration is a missing one")
}

func TestAuthRequire(t *testing.T) {
	suspended := New(http.StatusForbidden, "SUSPENDED", "account suspended")
	app := newHTTPTestApp(t)
	asked := 0
	rule := func(ec *echo.Context, u *ContextUser) error {
		asked++
		if ec.Param("id") != u.ID {
			return suspended
		}
		return nil
	}
	e := NewHTTPServer(app, nil)
	var seen *ContextUser
	e.GET("/users/:id", func(c IHTTPContext) error {
		seen = c.GetUser()
		return okHandler(c)
	}, tokens("good", ContextUser{ID: "u1"}).Require(rule))

	assert.Equal(t, http.StatusUnauthorized, status(e, "/users/u1", nil))
	assert.Equal(t, http.StatusUnauthorized, status(e, "/users/u1", bearer("bad")))
	assert.Zero(t, asked, "the rule is only asked about somebody")

	rec := doWithHeaders(e, http.MethodGet, "/users/u2", "", bearer("good"))
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "SUSPENDED", "the rule words its own refusal")

	assert.Equal(t, http.StatusOK, status(e, "/users/u1", bearer("good")))
	require.NotNil(t, seen)
	assert.Equal(t, "u1", seen.ID, "the handler reads the caller as after Middleware")
}

// Somebody signed in through one Auth is nobody to the rule of another.
func TestAuthRequire_doesNotTrustAnotherAuth(t *testing.T) {
	customers := tokens("customer", ContextUser{ID: "c", Segment: "staff"})
	staff := tokens("staff", ContextUser{ID: "s", Segment: "staff"})
	e := NewHTTPServer(newHTTPTestApp(t), nil)
	e.GET("/admin", okHandler, customers.Middleware(), staff.Require(func(*echo.Context, *ContextUser) error { return nil }))

	assert.Equal(t, http.StatusUnauthorized, status(e, "/admin", bearer("customer")))
}

func TestNotConfigured(t *testing.T) {
	var logged bytes.Buffer
	env := mustEnv(t, map[string]string{"ENV": "test", "SERVICE": "http-test"})
	app, err := NewApp(env, WithLogger(NewLoggerTo(&logged, env)))
	require.Nil(t, err)
	e := NewHTTPServer(app, nil)
	e.GET("/x", okHandler, app.NotConfigured("permission lookup"))

	assert.Contains(t, logged.String(), "permission lookup")
	assert.Equal(t, http.StatusInternalServerError, status(e, "/x", nil))
}
