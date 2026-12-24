package optimisticlock

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

func newServer(t *testing.T) *coretest.Server {
	t.Helper()
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&Article{}))
	srv.GET("/articles/:id", Get)
	srv.PUT("/articles/:id", Update)
	require.Nil(t, repository.New[Article](srv.Context()).Create(&Article{ID: "a1", Title: "Draft", Body: "one"}))
	return srv
}

// #region two-editors
func TestUpdate_theSecondEditorIsToldInsteadOfOverwriting(t *testing.T) {
	srv := newServer(t)
	opened := srv.Get("/articles/a1").RequireStatus(http.StatusOK).Map()["version"] // both editors open version 1

	first := srv.Put("/articles/a1", map[string]any{"title": "Ann's", "body": "one", "version": opened}).
		RequireStatus(http.StatusOK).Map()
	assert.EqualValues(t, 2, first["version"])

	second := srv.Put("/articles/a1", map[string]any{"title": "Bob's", "body": "one", "version": opened}).
		RequireStatus(http.StatusConflict).Error()
	assert.Equal(t, "VERSION_CONFLICT", second.Code)
	assert.Equal(t, map[string]any{"current": 2.0}, second.Fields["version"].Data)
	assert.Equal(t, "Ann's", srv.Get("/articles/a1").Map()["title"])

	// Bob looks at Ann's text, merges, and saves on top of version 2
	srv.Put("/articles/a1", map[string]any{"title": "Ann's and Bob's", "body": "one", "version": 2}).
		RequireStatus(http.StatusOK)
}

// #endregion two-editors

func TestUpdate_goneIsNotAConflict(t *testing.T) {
	srv := newServer(t)
	srv.Put("/articles/nope", map[string]any{"title": "x", "body": "x", "version": 1}).RequireStatus(http.StatusNotFound)
	srv.Put("/articles/a1", map[string]any{"title": "x", "body": "x"}).RequireStatus(http.StatusBadRequest) // no version
}

func TestChange_startsOverFromTheNewRow(t *testing.T) {
	ctx := newServer(t).Context()
	tries := 0

	err := Change(ctx, "a1", func(a Article) map[string]any {
		if tries++; tries == 1 { // somebody saves between our read and our write
			require.Nil(t, save(ctx, "a1", a.Version, map[string]any{"body": a.Body + ",two"}))
		}
		return map[string]any{"body": a.Body + ",three"}
	})
	require.Nil(t, err)

	article, err := find(ctx, "a1")
	require.Nil(t, err)
	assert.Equal(t, "one,two,three", article.Body)
	assert.EqualValues(t, 3, article.Version)
}

func TestChange_givesUpAfterFiveTries(t *testing.T) {
	ctx := newServer(t).Context()
	tries := 0
	err := Change(ctx, "a1", func(a Article) map[string]any {
		tries++
		require.Nil(t, save(ctx, "a1", a.Version, map[string]any{"title": strings.ToUpper(a.Title)}))
		return map[string]any{"title": "ours"}
	})
	coretest.RequireCode(t, err, "VERSION_CONFLICT")
	assert.Equal(t, 5, tries)

	coretest.RequireCode(t, Change(ctx, "nope", func(Article) map[string]any { return nil }), "ARTICLE_NOT_FOUND")
}
