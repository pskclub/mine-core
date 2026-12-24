package core

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The field-source labels already name "header" as a place a value comes from;
// BindOnly has to actually read it, or a `header:` tag is documentation only.
func TestHTTP_bindOnly_readsHeaders(t *testing.T) {
	app := newHTTPTestApp(t)
	e := NewHTTPServer(app, nil)
	e.GET("/whoami", func(c IHTTPContext) error {
		var req struct {
			Tenant string `header:"X-Tenant"`
			Q      string `query:"q"`
		}
		if err := c.BindOnly(&req); err != nil {
			return err
		}
		return c.JSON(http.StatusOK, map[string]string{"tenant": req.Tenant, "q": req.Q})
	})

	r := httptest.NewRequest(http.MethodGet, "/whoami?q=x", nil)
	r.Header.Set("X-Tenant", "acme")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, r)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "acme", body["tenant"])
	assert.Equal(t, "x", body["q"], "the other sources are still bound")
}

// An allowlist with nothing on it allows nothing. Reading it as "anything goes"
// would make the safest-looking call the least safe one.
func TestHTTP_getPageOptionsWithAllowed_noColumnsMeansNoOrdering(t *testing.T) {
	app := newHTTPTestApp(t)
	e := NewHTTPServer(app, nil)
	var got *PageOptions
	e.GET("/list", func(c IHTTPContext) error {
		got = c.GetPageOptionsWithAllowed()
		return c.JSON(http.StatusOK, "ok")
	})

	doJSON(e, http.MethodGet, "/list?order_by=name%20asc", "")
	require.NotNil(t, got)
	assert.Empty(t, got.OrderBy, "a client cannot order by a column nobody allowed")
}

type bodyReq struct {
	Name    *string `json:"name"`
	Age     *int64  `json:"age"`
	Address *struct {
		City *string `json:"city"`
	} `json:"address"`
}

func (r *bodyReq) Valid(IContext) IError { return nil }

// sendBody posts body with the given Content-Type; an empty contentType sends
// no header at all.
func sendBody(e *Server, method, target, contentType, body string) (*httptest.ResponseRecorder, map[string]any) {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, r)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func bodyServer(t *testing.T, opts *HTTPOptions, mw ...echo.MiddlewareFunc) (*Server, *bodyReq) {
	t.Helper()
	e := NewHTTPServer(newHTTPTestApp(t), opts)
	got := &bodyReq{}
	handler := func(c IHTTPContext) error {
		*got = bodyReq{}
		if err := c.BindWithValidate(got); err != nil {
			return err
		}
		return c.NoContent(http.StatusNoContent)
	}
	e.POST("/things", handler, mw...)
	e.GET("/things", handler, mw...)
	return e, got
}

// echo's own 415 has no message, which reached clients as an empty string.
func TestHTTP_bind_unsupportedMediaTypeSaysWhatToSend(t *testing.T) {
	e, _ := bodyServer(t, nil)

	rec, body := sendBody(e, http.MethodPost, "/things", "", `{"name":"a"}`)
	require.Equal(t, http.StatusUnsupportedMediaType, rec.Code, rec.Body.String())
	assert.Equal(t, "UNSUPPORTED_MEDIA_TYPE", body["code"])
	assert.Contains(t, body["message"], "no Content-Type")
	assert.Contains(t, body["message"], "application/json")

	rec, body = sendBody(e, http.MethodPost, "/things", "text/plain; charset=utf-8", `{"name":"a"}`)
	require.Equal(t, http.StatusUnsupportedMediaType, rec.Code)
	assert.Contains(t, body["message"], "text/plain is not supported")
}

// Media types are case-insensitive; "APPLICATION/JSON" is JSON.
func TestHTTP_bind_jsonMediaTypeIgnoresCase(t *testing.T) {
	e, got := bodyServer(t, nil)

	rec, _ := sendBody(e, http.MethodPost, "/things", "APPLICATION/JSON; Charset=UTF-8", `{"name":"a"}`)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	require.NotNil(t, got.Name)
	assert.Equal(t, "a", *got.Name)
}

// A body the form, XML or multipart decoder cannot read is the body's fault,
// not a parameter's.
func TestHTTP_bind_unreadableNonJSONBody(t *testing.T) {
	e, _ := bodyServer(t, nil)

	rec, body := sendBody(e, http.MethodPost, "/things", "multipart/form-data", `{"name":"a"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	assert.Equal(t, "INVALID_BODY", body["code"])
	assert.Equal(t, "The request body could not be read as multipart/form-data", body["message"])
}

// A value of the wrong type is told in the valid package's shape and in JSON's
// words: the client never learns a Go type, and handles one envelope.
func TestHTTP_bind_wrongTypeIsAFieldViolation(t *testing.T) {
	e, _ := bodyServer(t, nil)

	for name, tc := range map[string]struct {
		body, field, message string
	}{
		"a string":         {`{"name":1}`, "name", "The name field must be a string"},
		"an integer":       {`{"age":"ten"}`, "age", "The age field must be an integer"},
		"an object":        {`{"address":[]}`, "address", "The address field must be an object"},
		"a nested string":  {`{"address":{"city":true}}`, "address.city", "The address.city field must be a string"},
		"a fractional age": {`{"age":1.5}`, "age", "The age field must be an integer"},
	} {
		t.Run(name, func(t *testing.T) {
			rec, body := sendBody(e, http.MethodPost, "/things", "application/json", tc.body)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

			assert.Equal(t, "INVALID_PARAMS", body["code"])
			assert.Equal(t, "Invalid parameters", body["message"], "the same words as a failed Valid")
			assert.Equal(t, map[string]any{
				tc.field: map[string]any{"code": "INVALID_TYPE", "message": tc.message, "in": "body"},
			}, body["fields"])
		})
	}

	t.Run("a body that is not an object", func(t *testing.T) {
		rec, body := sendBody(e, http.MethodPost, "/things", "application/json", `[1]`)
		require.Equal(t, http.StatusBadRequest, rec.Code)

		assert.Equal(t, map[string]any{"code": "INVALID_JSON", "message": "The request body must be an object"}, body)
	})

	t.Run("JSON that does not parse", func(t *testing.T) {
		_, body := sendBody(e, http.MethodPost, "/things", "application/json", `{"name":`)

		assert.Equal(t, map[string]any{"code": "INVALID_JSON", "message": "Must be json format"}, body)
	})
}

func TestHTTP_bind_jsonKind(t *testing.T) {
	type stamp struct{ time.Time }
	for want, v := range map[string]any{
		"a string":      (*[]byte)(nil),
		"an array":      []string{},
		"an object":     map[string]any{},
		"a number":      float32(0),
		"a boolean":     false,
		"an integer":    uint8(0),
		"a valid value": (*any)(nil),
	} {
		assert.Equal(t, want, jsonKind(reflect.TypeOf(v)), "%T", v)
	}
	assert.Equal(t, "a string", jsonKind(reflect.TypeOf(time.Time{})), "a TextUnmarshaler is written as a string")
	assert.Equal(t, "a string", jsonKind(reflect.TypeOf(stamp{})), "so is a type that embeds one")
}

func TestHTTP_bind_defaultsWithoutOptions(t *testing.T) {
	e, got := bodyServer(t, nil)

	rec, _ := sendBody(e, http.MethodPost, "/things", "application/json", ``)
	require.Equal(t, http.StatusNoContent, rec.Code, "an empty body binds as {}")
	assert.Nil(t, got.Name)
}

func TestHTTP_bind_assumeJSON(t *testing.T) {
	e, got := bodyServer(t, &HTTPOptions{Bind: BindOptions{AssumeJSON: true}})

	for _, ctype := range []string{"", "text/plain", "text/plain; charset=utf-8", "application/json"} {
		t.Run("Content-Type "+ctype, func(t *testing.T) {
			rec, _ := sendBody(e, http.MethodPost, "/things", ctype, `{"name":"a"}`)
			require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
			require.NotNil(t, got.Name)
			assert.Equal(t, "a", *got.Name)
		})
	}

	t.Run("XML is still XML", func(t *testing.T) {
		rec, body := sendBody(e, http.MethodPost, "/things", "application/xml", `{"name":"a"}`)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Equal(t, "INVALID_BODY", body["code"], "XML is read as XML, not guessed to be JSON")
	})

	t.Run("a type nobody reads is still refused", func(t *testing.T) {
		rec, _ := sendBody(e, http.MethodPost, "/things", "application/octet-stream", `{"name":"a"}`)
		assert.Equal(t, http.StatusUnsupportedMediaType, rec.Code)
	})
}

func TestHTTP_bind_requireBody(t *testing.T) {
	e, _ := bodyServer(t, &HTTPOptions{Bind: BindOptions{RequireBody: true}})

	for _, body := range []string{"", "  \n"} {
		rec, got := sendBody(e, http.MethodPost, "/things", "application/json", body)
		require.Equal(t, http.StatusBadRequest, rec.Code, "%q", body)
		assert.Equal(t, map[string]any{"code": "INVALID_JSON", "message": "Must be json format"}, got)
	}

	t.Run("not for a method that carries no body", func(t *testing.T) {
		rec, _ := sendBody(e, http.MethodGet, "/things", "", "")
		assert.Equal(t, http.StatusNoContent, rec.Code)
	})

	t.Run("{} is a body", func(t *testing.T) {
		rec, _ := sendBody(e, http.MethodPost, "/things", "application/json", "{}")
		assert.Equal(t, http.StatusNoContent, rec.Code)
	})
}

// A route's own options win over the server's, the way BodyLimit's do.
func TestHTTP_bind_bindWithPerRoute(t *testing.T) {
	e, _ := bodyServer(t, &HTTPOptions{Bind: BindOptions{AssumeJSON: true}}, BindWith(BindOptions{}))

	rec, _ := sendBody(e, http.MethodPost, "/things", "", `{"name":"a"}`)
	assert.Equal(t, http.StatusUnsupportedMediaType, rec.Code)
}
