package core

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
)

// errDBDown is what a driver returns when the database is not there.
var errDBDown = fmt.Errorf("failed to connect: %w", &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED})

func authStatus(t *testing.T, required bool, verify TokenVerifier) int {
	t.Helper()
	e := NewHTTPServer(newHTTPTestApp(t), nil)
	auth := NewAuth(verify)
	mw := auth.Optional()
	if required {
		mw = auth.Middleware()
	}
	e.GET("/me", func(c IHTTPContext) error { return c.JSON(http.StatusOK, "ok") }, mw)
	return doWithHeaders(e, http.MethodGet, "/me", "", bearer("a-good-token")).Code
}

func failWith(err error) TokenVerifier {
	return func(context.Context, string) (*ContextUser, error) { return nil, err }
}

// 401 tells a client its token is no good, and it logs the user out. When the
// token could not be checked at all that is not true, and one database restart
// signs everybody out.
func TestAuth_anOutageIsNotABadToken(t *testing.T) {
	assert.Equal(t, http.StatusServiceUnavailable, authStatus(t, true, failWith(errDBDown)))
	assert.Equal(t, http.StatusServiceUnavailable, authStatus(t, true, failWith(context.DeadlineExceeded)))
	assert.Equal(t, 499, authStatus(t, true, failWith(context.Canceled)), "the client went away; nobody is told anything")
}

// An IError keeps the status its author gave it, also behind a %w.
func TestAuth_aWrappedIErrorKeepsItsStatus(t *testing.T) {
	err := fmt.Errorf("lookup: %w", New(http.StatusForbidden, "SUSPENDED", "account suspended"))
	assert.Equal(t, http.StatusForbidden, authStatus(t, true, failWith(err)))
}

// A plain error keeps meaning "refused": a verifier written as
// errors.New("unknown token") must not start answering 503.
func TestAuth_aPlainErrorIsStillA401(t *testing.T) {
	assert.Equal(t, http.StatusUnauthorized, authStatus(t, true, failWith(errors.New("unknown token"))))
}

// The strategy that could not check may be the one that would have said yes, so
// another one refusing the token settles nothing.
func TestAuth_chainDoesNotHideAnOutage(t *testing.T) {
	refuse := failWith(errUnauthorized("not one of ours"))
	assert.Equal(t, http.StatusServiceUnavailable, authStatus(t, true, ChainVerifiers(failWith(errDBDown), refuse)))
	assert.Equal(t, http.StatusServiceUnavailable, authStatus(t, true, ChainVerifiers(refuse, failWith(errDBDown))))

	accept := func(context.Context, string) (*ContextUser, error) { return &ContextUser{ID: "u"}, nil }
	assert.Equal(t, http.StatusOK, authStatus(t, true, ChainVerifiers(failWith(errDBDown), accept)))
}

// Optional means the token may be missing. A signed-in user served the
// anonymous page because a lookup failed sees their own data gone.
func TestAuth_optionalDoesNotTurnAnOutageIntoAnonymous(t *testing.T) {
	assert.Equal(t, http.StatusServiceUnavailable, authStatus(t, false, failWith(errDBDown)))
	assert.Equal(t, http.StatusOK, authStatus(t, false, failWith(errUnauthorized("expired"))),
		"a refused token is still served as anonymous")
}
