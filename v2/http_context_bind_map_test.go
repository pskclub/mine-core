package core

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A map has no `header:` tags to say which headers were meant, so binding them
// all put the caller's Authorization and Cookie in the payload, and from there
// in whatever row, log line or webhook the handler wrote it to.
func TestHTTP_bindOnly_keepsHeadersOutOfAMap(t *testing.T) {
	e := NewHTTPServer(newHTTPTestApp(t), nil)
	e.POST("/hook", func(c IHTTPContext) error {
		var payload map[string]any
		if err := c.BindOnly(&payload); err != nil {
			return err
		}
		return c.JSON(http.StatusOK, payload)
	})

	r := httptest.NewRequest(http.MethodPost, "/hook?source=bank", strings.NewReader(`{"event":"paid"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer s3cret")
	r.Header.Set("Cookie", "session=alice")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, r)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var payload map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))
	assert.NotContains(t, payload, "Authorization")
	assert.NotContains(t, payload, "Cookie")
	assert.Equal(t, "paid", payload["event"], "the body is still bound")
	assert.Contains(t, payload, "source", "and so is the query, as before")
}
