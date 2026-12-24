// Package cachedendpoint puts a cache in front of an expensive GET without
// serving one user's answer to another, or yesterday's price to anybody.
package cachedendpoint

import (
	"context"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

const (
	// how wrong the answer may be if an invalidation is ever lost
	cacheTTL = time.Minute
	// a little over the slowest load; after it, a waiting request loads by itself
	loadWait = 2 * time.Second
)

type Product struct {
	ID       string `gorm:"column:id;primaryKey"`
	Category string `gorm:"column:category;index"`
	Brand    string `gorm:"column:brand"`
	Price    int64  `gorm:"column:price"` // satang
	Stock    int64  `gorm:"column:stock"`
}

func (Product) TableName() string { return "products" }

type Order struct {
	ID     string `gorm:"column:id;primaryKey"`
	UserID string `gorm:"column:user_id;index"`
	Total  int64  `gorm:"column:total"` // satang
}

func (Order) TableName() string { return "orders" }

// #region cached
// cached answers from the cache or runs load. scope is what Invalidate throws
// away in one go: every key carries its scope's version number.
func cached[T any](ctx core.IContext, scope, key string, load func() (T, error)) (T, core.IError) {
	version, err := ctx.Cache().Incr("version:"+scope, 0, core.NoExpiry) // delta 0 reads it
	if err != nil {
		// Without the version a stale entry looks fresh. Going straight to load
		// also costs one failed call to a dead cache instead of five.
		value, err := load()
		if err != nil {
			var zero T
			return zero, core.From(err)
		}
		return value, nil
	}

	full := scope + ":v" + strconv.FormatInt(version, 10) + ":" + key
	ttl := cacheTTL + rand.N(cacheTTL/5) // keys filled together should not expire together
	value, err := core.RememberOnce(ctx.Cache(), full, ttl, loadWait, load)
	if err != nil {
		return value, core.From(err.Unwrap()) // the loader's own error, without the "cache: load" label
	}
	return value, nil
}

// Invalidate makes everything cached under scope unreachable once the data is
// committed. Call it from the write, inside its transaction or not.
func Invalidate(ctx core.IContext, scope string) {
	core.AfterDBCommit(ctx, func(ctx core.IContext) {
		// the change is saved even if the client has already hung up
		cache := ctx.Cache().WithContext(context.WithoutCancel(ctx))
		if _, err := cache.Incr("version:"+scope, 1, core.NoExpiry); err != nil {
			ctx.Log().Warn("cache not invalidated, stale until it expires", "scope", scope, "err", err)
		}
	})
}

// #endregion cached

// #region public
type SummaryRequest struct {
	Category *string `query:"category"`
	InStock  *bool   `query:"in_stock"`
}

func (r *SummaryRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("category", r.Category).Trim().Lower().Required().Max(50)
	return v.Error()
}

// cacheKey is built from the bound values, never from the raw query string:
// "?in_stock=false&category=Tea&utm_source=x" and "?category=tea" are one answer.
func (r *SummaryRequest) cacheKey() string {
	return url.Values{
		"category": {*r.Category},
		"in_stock": {strconv.FormatBool(utils.ToNonPointer(r.InStock))},
	}.Encode()
}

type BrandSummary struct {
	Brand    string `json:"brand"`
	Products int64  `json:"products"`
	MinPrice int64  `json:"min_price"`
}

func CatalogSummary(c core.IHTTPContext) error {
	req := &SummaryRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}
	brands, err := cached(c, "catalog", "summary:"+req.cacheKey(), func() ([]BrandSummary, error) {
		q := repository.New[Product](c).Where("category = ?", *req.Category)
		if utils.ToNonPointer(req.InStock) {
			q = q.Where("stock > 0")
		}
		out := []BrandSummary{}
		err := q.Select("brand, COUNT(*) AS products, MIN(price) AS min_price").
			Group("brand").Order("brand").Scan(&out)
		if err != nil {
			return nil, err
		}
		return out, nil
	})
	if err != nil {
		return c.NewError(err, err)
	}
	return c.JSON(http.StatusOK, brands)
}

func ChangePrice(ctx core.IContext, id string, price int64) core.IError {
	if err := repository.New[Product](ctx).Where("id = ?", id).Update("price", price); err != nil {
		return ctx.NewError(err, err)
	}
	Invalidate(ctx, "catalog")
	return nil
}

// #endregion public

// #region personal
// MySpending belongs to one person, so the user id is in the scope: it can
// neither be read by, nor thrown away for, anybody else.
func MySpending(c core.IHTTPContext) error {
	user := c.GetUser()
	if user == nil {
		return c.NewError(nil, errmsgs.Unauthorized)
	}
	total, err := cached(c, "orders:"+user.ID, "spending", func() (int64, error) {
		var sum int64
		err := repository.New[Order](c).Where("user_id = ?", user.ID).Select("COALESCE(SUM(total), 0)").Scan(&sum)
		if err != nil {
			return 0, err
		}
		return sum, nil
	})
	if err != nil {
		return c.NewError(err, err)
	}
	return c.JSON(http.StatusOK, map[string]int64{"total": total})
}

func PlaceOrder(ctx core.IContext, order *Order) core.IError {
	if err := repository.New[Order](ctx).Create(order); err != nil {
		return ctx.NewError(err, err)
	}
	Invalidate(ctx, "orders:"+order.UserID)
	return nil
}

// #endregion personal
