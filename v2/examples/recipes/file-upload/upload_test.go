package fileupload

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
)

const secret = "test-secret-test-secret-test-secret"

func newAPI(t *testing.T) (*coretest.Server, core.IStorage, string) {
	files := core.NewMemoryStorage()
	srv := coretest.NewServer(t, coretest.WithAppOptions(core.WithStorage(files)))
	auth := core.NewJWTAuth(secret)
	Routes(srv.Server, auth)
	token, err := auth.SignToken(jwt.MapClaims{"sub": "u1"}, time.Hour)
	require.Nil(t, err)
	return srv, files, token
}

// #region helper
// send posts one file the way a browser form does.
func send(t *testing.T, srv *coretest.Server, token, field, name string, content []byte) *coretest.Response {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile(field, name)
	require.NoError(t, err)
	_, err = part.Write(content)
	require.NoError(t, err)
	require.NoError(t, form.Close())

	return srv.Post("/attachments", body.Bytes(), map[string]string{
		"Content-Type":  form.FormDataContentType(),
		"Authorization": "Bearer " + token,
	})
}

// #endregion helper

func png(size int) []byte {
	return append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, size)...)
}

// #region stored
func TestUpload_storesTheWholeFileUnderAKeyOfOurs(t *testing.T) {
	srv, files, token := newAPI(t)

	var got Attachment
	send(t, srv, token, "file", "../../สลิป.png", png(1000)).RequireStatus(http.StatusCreated).JSON(&got)

	assert.Regexp(t, `^attachments/[0-9a-f-]{36}\.png$`, got.Key)
	assert.NotEmpty(t, got.URL)
	stored, err := files.Get(got.Key)
	require.Nil(t, err)
	defer stored.Close()
	content, _ := io.ReadAll(stored)
	assert.Equal(t, png(1000), content, "sniffing must not eat the first bytes")
}

// #endregion stored

func TestUpload_refusals(t *testing.T) {
	srv, _, token := newAPI(t)
	html := []byte("<html><script>alert(1)</script></html>")

	for name, c := range map[string]struct {
		field   string
		content []byte
		status  int
		code    string
	}{
		"html that says it is a picture": {"file", html, http.StatusBadRequest, "UNSUPPORTED_FILE"},
		"empty file":                     {"file", nil, http.StatusBadRequest, "UNSUPPORTED_FILE"},
		"wrong field name":               {"upload", png(10), http.StatusBadRequest, "FILE_REQUIRED"},
		"just over the limit":            {"file", png(maxFile), http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE"},
		"far over the limit":             {"file", png(maxFile + 1<<20), http.StatusRequestEntityTooLarge, "REQUEST_TOO_LARGE"},
	} {
		t.Run(name, func(t *testing.T) {
			res := send(t, srv, token, c.field, "x.png", c.content).RequireStatus(c.status)
			assert.Equal(t, c.code, res.Error().Code)
		})
	}

	srv.Post("/attachments", `{}`, map[string]string{"Authorization": "Bearer " + token}).RequireStatus(http.StatusBadRequest)
	send(t, srv, "nope", "file", "x.png", png(10)).RequireStatus(http.StatusUnauthorized)
}
