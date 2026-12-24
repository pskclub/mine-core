package cheatsheet

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

const secret = "a-test-secret-of-32-characters!!"

// #region test-http
func newAPI(t *testing.T) (*coretest.Server, map[string]string) {
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&Article{})) // its own database per test
	auth := core.NewJWTAuth(secret)
	Routes(srv.Server, auth)
	token, err := auth.SignToken(jwt.MapClaims{"sub": "u1"}, time.Hour)
	require.Nil(t, err)
	return srv, map[string]string{"Authorization": "Bearer " + token}
}

func TestCreateArticle(t *testing.T) {
	api, user := newAPI(t)
	body := `{"slug":"hello-go","title":"Hello Go"}`

	api.Post("/articles", body).RequireStatus(http.StatusUnauthorized)

	var got Article
	api.Post("/articles", body, user).RequireStatus(http.StatusCreated).JSON(&got)
	assert.Equal(t, "u1", got.AuthorID, "the author is the caller, never a field of the body")

	// codes are the contract, messages are wording
	codes := api.Post("/articles", body, user).RequireStatus(http.StatusBadRequest).FieldCodes()
	assert.Equal(t, "UNIQUE", codes["slug"])
}

// #endregion test-http

func TestUpdate_savesFalse(t *testing.T) {
	api, user := newAPI(t)
	var got Article
	api.Post("/articles", `{"slug":"a-1","title":"Hello","pinned":true}`, user).RequireStatus(http.StatusCreated).JSON(&got)
	api.Patch("/articles/"+got.ID, `{"pinned":false}`, user).RequireStatus(http.StatusOK).JSON(&got)
	assert.False(t, got.Pinned)
	assert.Equal(t, "Hello", got.Title)
	api.Patch("/articles/"+got.ID, `{"title":""}`, user).RequireStatus(http.StatusBadRequest)
	api.Delete("/articles/"+got.ID, user).RequireStatus(http.StatusForbidden)
	assert.EqualValues(t, 1, api.Get("/articles").RequireStatus(http.StatusOK).Map()["total"])
}

// #region test-service
func TestTransfer_mailsOnlyAfterCommit(t *testing.T) {
	mails := core.NewMemoryMailer() // every capability has a memory version; nothing is mocked
	ctx := coretest.NewContext(t,
		coretest.WithAutoMigrate(&Article{}),
		coretest.WithAppOptions(core.WithMailer(mails)))
	coretest.RequireNoError(t, repository.New[Article](ctx).Create(&Article{ID: "1", Slug: "a", AuthorID: "u1"}))

	err := core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		coretest.RequireNoError(t, Transfer(ctx, "u1", "u2"))
		return core.New(http.StatusConflict, "CHANGED_MY_MIND", "roll back")
	})
	coretest.RequireCode(t, err, "CHANGED_MY_MIND")
	assert.Empty(t, core.SentMail(mails))

	coretest.RequireNoError(t, Transfer(ctx, "u1", "u2"))
	assert.Len(t, core.SentMail(mails), 1)
}

// #endregion test-service

func TestDelete(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Article{}))
	coretest.RequireNoError(t, repository.New[Article](ctx).Create(&Article{ID: "1", Slug: "a"}))
	coretest.RequireNoError(t, Delete(ctx, "1"))
	coretest.RequireCode(t, Delete(ctx, "1"), "ARTICLE_NOT_FOUND")
}

func TestGetRate(t *testing.T) {
	status, calls := http.StatusOK, 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"code":"USD","value":33.5}`))
	}))
	defer upstream.Close()
	ctx := coretest.NewContext(t, coretest.WithAppOptions(core.WithCache("default", core.NewMemoryCache())))

	status = http.StatusNotFound
	_, err := GetRate(ctx, upstream.URL, "USD")
	coretest.RequireCode(t, err, "RATE_NOT_FOUND")
	status = http.StatusBadRequest
	_, err = GetRate(ctx, upstream.URL, "USD")
	coretest.RequireCode(t, err, "RATE_UNAVAILABLE")

	status, calls = http.StatusOK, 0
	for range 2 {
		rate, err := GetRate(ctx, upstream.URL, "USD")
		coretest.RequireNoError(t, err)
		assert.InDelta(t, 33.5, rate.Value, 0.001)
	}
	assert.Equal(t, 1, calls, "the second answer comes from the cache")
}

// #region test-job
func TestPurgeDrafts(t *testing.T) {
	j := coretest.NewJob(t, coretest.WithAutoMigrate(&Article{}))
	require.Nil(t, RegisterJobs(j.Runner().Registry()))
	old := time.Now().AddDate(0, -2, 0)
	coretest.RequireNoError(t, repository.New[Article](j.Context()).Create(&Article{ID: "1", Slug: "a", CreatedAt: &old}))

	run := j.Run("article.purge-drafts", nil)
	assert.Equal(t, core.RunSucceeded, run.Status)
	left, err := repository.New[Article](j.Context()).Count()
	coretest.RequireNoError(t, err)
	assert.Zero(t, left)
}

// #endregion test-job
