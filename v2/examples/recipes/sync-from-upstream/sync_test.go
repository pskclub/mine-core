package syncfromupstream

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

var t0 = time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)

// catalog is the other system: a page per cursor, and a record of what was asked.
type catalog struct {
	mu    sync.Mutex
	pages map[string]productPage
	asked []string
	// before runs ahead of each answer; it may write one itself and return true.
	before func(after string, w http.ResponseWriter) bool
}

func (c *catalog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	after := r.URL.Query().Get("after")
	c.asked = append(c.asked, after)
	if c.before != nil && c.before(after, w) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(c.pages[after])
}

func product(id string, price int64, minute int) Product {
	return Product{ID: id, Name: id, Price: price, ChangedAt: t0.Add(time.Duration(minute) * time.Minute)}
}

func setup(t *testing.T) (*catalog, *coretest.Job) {
	t.Helper()
	up := &catalog{pages: map[string]productPage{
		"":   {Items: []Product{product("a", 10, 1), product("b", 20, 2)}, NextCursor: "c1", HasMore: true},
		"c1": {Items: []Product{product("c", 30, 3), product("a", 11, 4), product("a", 12, 5)}, NextCursor: "c2", HasMore: true},
		"c2": {Items: []Product{product("d", 40, 6)}, NextCursor: "c3"},
		"c3": {},
	}}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	j := coretest.NewJob(t, coretest.WithAutoMigrate(&Product{}, &SyncCursor{}),
		coretest.WithEnv(map[string]string{"catalog_url": srv.URL}))
	def := SyncDef()
	def.MaxAttempts = 1
	return up, j.RegisterDef(def, SyncProducts)
}

func prices(t *testing.T, j *coretest.Job) map[string]int64 {
	t.Helper()
	rows, err := repository.New[Product](j.Context()).FindAll()
	require.Nil(t, err)
	out := map[string]int64{}
	for _, p := range rows {
		out[p.ID] = p.Price
	}
	return out
}

// #region resume

func TestSync_resumesAfterTheLastStoredPage(t *testing.T) {
	up, j := setup(t)
	broken := true
	up.before = func(after string, w http.ResponseWriter) bool {
		if after == "c2" && broken {
			w.WriteHeader(http.StatusBadGateway)
			return true
		}
		return false
	}

	run := j.Run("catalog.sync-products", nil)
	require.Equal(t, core.RunFailed, run.Status)
	assert.Equal(t, map[string]int64{"a": 12, "b": 20, "c": 30}, prices(t, j), "two pages are kept")

	broken = false
	run = j.Run("catalog.sync-products", nil)
	require.Equal(t, core.RunSucceeded, run.Status)
	run = j.Run("catalog.sync-products", nil)
	require.Equal(t, core.RunSucceeded, run.Status)

	assert.Equal(t, []string{"", "c1", "c2", "c2", "c3"}, up.asked, "never from the start again")
	assert.Equal(t, map[string]int64{"a": 12, "b": 20, "c": 30, "d": 40}, prices(t, j))
}

// #endregion resume

// #region stop

func TestSync_stopsBetweenPagesAndKeepsWhatItStored(t *testing.T) {
	up, j := setup(t)
	runID := make(chan string, 1)
	up.before = func(after string, _ http.ResponseWriter) bool {
		if after == "c1" {
			assert.Nil(t, j.Runner().Cancel(t.Context(), <-runID, "ops", "deploy"))
		}
		return false
	}

	run, err := j.Runner().Trigger(t.Context(), "catalog.sync-products", nil)
	require.Nil(t, err)
	runID <- run.ID
	run, err = j.Runner().Wait(t.Context(), run.ID)
	require.Nil(t, err)

	assert.Equal(t, core.RunCanceled, run.Status, "stopped is not failed")
	assert.Equal(t, map[string]int64{"a": 10, "b": 20}, prices(t, j))
	position, err := loadCursor(j.Context())
	require.Nil(t, err)
	assert.Equal(t, "c1", position)
}

// #endregion stop

func TestStorePage_anOlderVersionNeverWins(t *testing.T) {
	_, j := setup(t)
	ctx := j.Context()
	require.Nil(t, storePage(ctx, &productPage{Items: []Product{product("a", 12, 5)}}))
	require.Nil(t, storePage(ctx, &productPage{Items: []Product{product("a", 10, 1)}}))
	assert.Equal(t, map[string]int64{"a": 12}, prices(t, j))
}

func TestSync_refusesACursorThatDoesNotMove(t *testing.T) {
	up, j := setup(t)
	up.pages["c1"] = productPage{NextCursor: "c1", HasMore: true}
	run := j.Run("catalog.sync-products", nil)
	require.Equal(t, core.RunFailed, run.Status)
	assert.Equal(t, "CATALOG_BAD_ANSWER", run.Error.Code)
}
