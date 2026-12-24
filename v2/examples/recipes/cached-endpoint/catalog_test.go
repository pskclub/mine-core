package cachedendpoint

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

// shop is a server with two teas, and a count of the queries that reach the database.
type shop struct {
	*coretest.Server
	queries atomic.Int64
	onQuery func() // runs once, after the next query has read its rows
}

func newShop(t *testing.T, cache core.ICache) *shop {
	s := &shop{Server: coretest.NewServer(t, coretest.WithAutoMigrate(&Product{}, &Order{}),
		coretest.WithAppOptions(core.WithCache("default", cache)))}
	auth := core.NewAuth(func(_ context.Context, token string) (*core.ContextUser, error) {
		return &core.ContextUser{ID: token}, nil
	})
	s.GET("/catalog/summary", CatalogSummary)
	s.GET("/me/spending", MySpending, auth.Middleware())

	require.Nil(t, repository.New[Product](s.Context()).CreateInBatches(&[]Product{
		{ID: "p1", Category: "tea", Brand: "ดอยงาม", Price: 9000, Stock: 3},
		{ID: "p2", Category: "tea", Brand: "ดอยงาม", Price: 12000},
	}, 10))
	db := s.Context().DB()
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1) // in-memory sqlite lives in one connection
	require.NoError(t, db.Callback().Row().After("gorm:row").Register("test:count", func(*gorm.DB) {
		s.queries.Add(1)
		if hook := s.onQuery; hook != nil {
			s.onQuery = nil
			hook()
		}
	}))
	return s
}

func (s *shop) minPrice(t *testing.T, path string) int64 {
	var out []BrandSummary
	s.Get(path).RequireStatus(http.StatusOK).JSON(&out)
	require.Len(t, out, 1)
	return out[0].MinPrice
}

// #region key
func TestSummary_sameQuestionSameEntry(t *testing.T) {
	s := newShop(t, core.NewMemoryCache())
	for _, path := range []string{
		"/catalog/summary?category=tea",
		"/catalog/summary?category=%20Tea&utm_source=mail",
		"/catalog/summary?in_stock=false&category=TEA",
	} {
		assert.Equal(t, int64(9000), s.minPrice(t, path))
	}
	assert.Equal(t, int64(1), s.queries.Load())

	s.Get("/catalog/summary?category=tea&in_stock=true").RequireStatus(http.StatusOK)
	assert.Equal(t, int64(2), s.queries.Load(), "another question, another entry")
}

// #endregion key

// #region stampede
func TestSummary_manyAtOnceLoadOnce(t *testing.T) {
	s := newShop(t, core.NewMemoryCache())
	s.onQuery = func() { time.Sleep(20 * time.Millisecond) } // long enough for the others to arrive
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { assert.Equal(t, http.StatusOK, s.Get("/catalog/summary?category=tea").Code) })
	}
	wg.Wait()
	assert.Equal(t, int64(1), s.queries.Load())
}

// #endregion stampede

// #region invalidate
func TestChangePrice_isSeenAtOnce(t *testing.T) {
	const path = "/catalog/summary?category=tea"
	s := newShop(t, core.NewMemoryCache())
	s.minPrice(t, path)
	require.Nil(t, ChangePrice(s.Context(), "p1", 8000))
	assert.Equal(t, int64(8000), s.minPrice(t, path))

	// a change nobody committed throws nothing away
	before := s.queries.Load()
	_ = core.DBTransaction(s.Context(), func(ctx core.IContext) core.IError {
		require.Nil(t, ChangePrice(ctx, "p1", 1))
		return core.New(http.StatusConflict, "CHANGED_MY_MIND", "")
	})
	assert.Equal(t, int64(8000), s.minPrice(t, path))
	assert.Equal(t, before, s.queries.Load())
}

func TestChangePrice_whileAnOldAnswerIsBeingLoaded(t *testing.T) {
	const path = "/catalog/summary?category=tea"
	s := newShop(t, core.NewMemoryCache())
	// the loader has read the old price, and only then does the price change
	s.onQuery = func() { Invalidate(s.Context(), "catalog") }
	s.minPrice(t, path)
	s.minPrice(t, path)
	assert.Equal(t, int64(2), s.queries.Load(), "the late answer was stored where nobody looks")
}

// #endregion invalidate

func TestMySpending_neverSomebodyElses(t *testing.T) {
	s := newShop(t, core.NewMemoryCache())
	spending := func(user string) any {
		return s.Get("/me/spending", map[string]string{"Authorization": "Bearer " + user}).RequireStatus(http.StatusOK).Map()["total"]
	}
	require.Nil(t, PlaceOrder(s.Context(), &Order{ID: "o1", UserID: "u1", Total: 500}))
	assert.EqualValues(t, 500, spending("u1"))
	assert.EqualValues(t, 0, spending("u2"))

	require.Nil(t, PlaceOrder(s.Context(), &Order{ID: "o2", UserID: "u1", Total: 100}))
	assert.EqualValues(t, 600, spending("u1"))
	before := s.queries.Load()
	assert.EqualValues(t, 0, spending("u2"))
	assert.Equal(t, before, s.queries.Load(), "u1's order left u2's entry alone")
	s.Get("/me/spending").RequireStatus(http.StatusUnauthorized)
}

// #region outage
// down is a redis that stopped answering; calls counts how often it is asked.
type down struct {
	core.ICache
	calls *atomic.Int64
}

func (d down) WithContext(context.Context) core.ICache { return d }
func (d down) Incr(string, int64, time.Duration) (int64, core.IError) {
	d.calls.Add(1)
	return 0, core.Wrap(errors.New("i/o timeout"), "cache: incr")
}

func TestSummary_withoutACache(t *testing.T) {
	const path = "/catalog/summary?category=tea"
	calls := &atomic.Int64{}
	for name, cache := range map[string]core.ICache{"none configured": core.NewNoopCache(), "down": down{core.NewNoopCache(), calls}} {
		s := newShop(t, cache)
		s.minPrice(t, path)
		require.Nil(t, ChangePrice(s.Context(), "p1", 8000), "a write does not need the cache either")
		assert.Equal(t, int64(8000), s.minPrice(t, path), name)
		assert.Equal(t, int64(2), s.queries.Load(), "%s: right answers at full price", name)
	}
	assert.Equal(t, int64(3), calls.Load(), "one failed call per request, not five")
}

func TestSummary_failuresAreNotCached(t *testing.T) {
	s := newShop(t, core.NewMemoryCache())
	require.NoError(t, s.Context().DB().Exec("ALTER TABLE products RENAME TO gone").Error)
	res := s.Get("/catalog/summary?category=tea").RequireStatus(http.StatusInternalServerError).Error()
	assert.Equal(t, "database internal error", res.Message, "not blamed on the cache")
	require.NoError(t, s.Context().DB().Exec("ALTER TABLE gone RENAME TO products").Error)
	assert.Equal(t, int64(9000), s.minPrice(t, "/catalog/summary?category=tea"))
}

// #endregion outage
