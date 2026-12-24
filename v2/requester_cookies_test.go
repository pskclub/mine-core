package core

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// One client serves every request in the process. A cookie an upstream sets
// while answering one user must not be sent along with the next user's call:
// that is the first user's session.
func TestRequester_doesNotCarryCookiesBetweenCalls(t *testing.T) {
	var received []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = append(received, r.Header.Get("Cookie"))
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "alice", Path: "/"})
	}))
	defer srv.Close()

	app := newTestApp(t)
	for range 2 {
		r := Requester(app.NewContext(t.Context()))
		_, err := r.Send(r.R(), http.MethodGet, srv.URL)
		require.Nil(t, err)
	}

	require.Len(t, received, 2)
	assert.Empty(t, received[1], "the second caller was given the first one's session")
}
