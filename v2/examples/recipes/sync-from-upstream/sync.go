// Package syncfromupstream copies the records another system changed into our
// own table, page by page, and picks up where it stopped after any interruption.
package syncfromupstream

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"gorm.io/gorm/clause"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
)

const (
	feedName    = "catalog.products"
	pageSize    = 500
	pageTimeout = 20 * time.Second
)

var ErrCatalogAnswer = core.New(http.StatusBadGateway, "CATALOG_BAD_ANSWER", "the catalog answered with a page we cannot continue from")

// #region models

// Product is our copy. ChangedAt is the upstream's clock, never ours: it decides
// which of two versions of a row is the newer one.
type Product struct {
	ID        string    `gorm:"primaryKey" json:"id"`
	Name      string    `json:"name"`
	Price     int64     `json:"price"`
	Deleted   bool      `json:"deleted"`
	ChangedAt time.Time `json:"changed_at"`
}

func (Product) TableName() string { return "products" }

// SyncCursor is how far one feed has been read: one row per feed.
type SyncCursor struct {
	Feed      string `gorm:"primaryKey"`
	Position  string
	UpdatedAt time.Time
}

func (SyncCursor) TableName() string { return "sync_cursors" }

// #endregion models

type productPage struct {
	Items      []Product `json:"items"`
	NextCursor string    `json:"next_cursor"`
	HasMore    bool      `json:"has_more"`
}

// #region job

func SyncDef() core.JobDef {
	return core.JobDef{
		Name:        "catalog.sync-products",
		Description: "copy the products the catalog changed since the last run",
		Schedule:    core.Every(5 * time.Minute),
		Timeout:     30 * time.Minute,
		// A slow run must not be joined by the next tick. The count is per
		// process unless the runner has a redis limiter.
		MaxConcurrent: 1,
		Concurrency:   core.ConcurrencySkip,
		MaxAttempts:   3,
	}
}

// SyncProducts reads pages until the upstream has no more, or it is told to stop.
func SyncProducts(c core.ICronjobContext) error {
	position, err := loadCursor(c)
	if err != nil {
		return err
	}

	for pages, products := 1, 0; ; pages++ {
		// Between pages is the one safe place to stop: everything read so far is
		// stored, and c.Err() makes a deploy put this run back on the queue.
		if c.IsStopping() {
			return c.Err()
		}
		page, err := fetchPage(c, position)
		if err != nil {
			return err
		}
		if page.HasMore && page.NextCursor == position {
			return ErrCatalogAnswer // the same page forever, otherwise
		}
		if err := storePage(c, page); err != nil {
			return err
		}
		products += len(page.Items)
		c.SetResult(map[string]int{"pages": pages, "products": products})
		if !page.HasMore {
			c.Log().Info("catalog synced", "pages", pages, "products", products)
			return nil
		}
		position = page.NextCursor
	}
}

// #endregion job

func loadCursor(ctx core.IContext) (string, core.IError) {
	// FindAll, not FindOne: a feed that never ran has no row, and that is not an error.
	rows, err := repository.New[SyncCursor](ctx).Where("feed = ?", feedName).FindAll()
	if err != nil || len(rows) == 0 {
		return "", err
	}
	return rows[0].Position, nil
}

func fetchPage(c core.IContext, position string) (*productPage, core.IError) {
	ctx, cancel := context.WithTimeout(c, pageTimeout)
	defer cancel()

	var page productPage
	r := core.Requester(ctx)
	req := r.R().SetQueryParams(map[string]string{"limit": strconv.Itoa(pageSize), "after": position}).SetResult(&page)
	if _, err := r.Send(req, http.MethodGet, c.ENV().String("CATALOG_URL")+"/products"); err != nil {
		return nil, err
	}
	return &page, nil
}

// #region store

// storePage writes the rows and the cursor in one transaction. A cursor saved
// before its rows skips them for good; saved together, a crash at any point costs
// at most one page read again.
func storePage(ctx core.IContext, page *productPage) core.IError {
	return core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		if items := latestOfEach(page.Items); len(items) > 0 {
			// a clause and not repository.OnConflict, which cannot carry the WHERE
			upsert := clause.OnConflict{
				Columns:   []clause.Column{{Name: "id"}},
				DoUpdates: clause.AssignmentColumns([]string{"name", "price", "deleted", "changed_at"}),
				// A page read twice, or an old one read late, never overwrites a newer row.
				Where: clause.Where{Exprs: []clause.Expression{
					clause.Expr{SQL: "excluded.changed_at >= products.changed_at"},
				}},
			}
			if err := repository.New[Product](ctx).Clauses(upsert).CreateInBatches(&items, pageSize); err != nil {
				return ctx.NewError(err, err)
			}
		}
		if page.NextCursor == "" {
			return nil // an empty last page has nowhere further to point
		}
		err := repository.New[SyncCursor](ctx).
			Upsert(&SyncCursor{Feed: feedName, Position: page.NextCursor}, repository.OnConflict("feed").Update("position"))
		if err != nil {
			return ctx.NewError(err, err)
		}
		return nil
	})
}

// latestOfEach keeps the last version of a row the page lists twice. Postgres
// refuses an upsert that touches one row twice; sqlite does not, so a test alone
// never shows it.
func latestOfEach(items []Product) []Product {
	at := make(map[string]int, len(items))
	out := make([]Product, 0, len(items))
	for _, p := range items {
		if i, seen := at[p.ID]; seen {
			out[i] = p
			continue
		}
		at[p.ID] = len(out)
		out = append(out, p)
	}
	return out
}

// #endregion store
