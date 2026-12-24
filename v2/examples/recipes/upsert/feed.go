// Package upsert loads a supplier's price list into the products table: new
// rows are inserted, changed ones updated, the rest left alone.
package upsert

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
)

const batchSize = 500

type Product struct {
	ID          string     `gorm:"column:id;primaryKey"`
	SKU         string     `gorm:"column:sku;uniqueIndex:products_sku_key"` // ON CONFLICT needs this index
	Name        string     `gorm:"column:name"`
	PriceSatang int64      `gorm:"column:price_satang"`
	Note        string     `gorm:"column:note"` // written by our own staff, never by the feed
	CreatedAt   *time.Time `gorm:"column:created_at"`
	UpdatedAt   *time.Time `gorm:"column:updated_at"`
}

func (Product) TableName() string { return "products" }

func (p *Product) BeforeCreate(*gorm.DB) error {
	if p.ID == "" {
		p.ID = utils.NewUUID()
	}
	return nil
}

type FeedRow struct {
	SKU         string
	Name        string
	PriceSatang int64
}

type Result struct {
	Received  int   // distinct SKUs in the feed
	Written   int64 // inserted, or really changed
	Unchanged int64
}

// #region upsert

// bySKU says what a row whose sku is already there means. It is a clause and not
// repository.OnConflict because only the clause can carry a WHERE.
func bySKU() clause.OnConflict {
	return clause.OnConflict{
		Columns: []clause.Column{{Name: "sku"}},
		// name the columns the feed owns. UpdateAll would also empty note
		DoUpdates: clause.AssignmentColumns([]string{"name", "price_satang", "updated_at"}),
		// "excluded" is the incoming row. Without this every row counts as
		// written and updated_at moves although nothing changed
		Where: clause.Where{Exprs: []clause.Expression{gorm.Expr(
			"products.name IS DISTINCT FROM excluded.name OR products.price_satang IS DISTINCT FROM excluded.price_satang")}},
	}
}

func Import(ctx core.IContext, feed []FeedRow) (Result, core.IError) {
	rows := lastPerSKU(feed)
	out := Result{Received: len(rows)}

	// a transaction per batch, so a long feed never holds its locks for all of
	// it. Running the feed again is safe, which is what makes that acceptable
	for start := 0; start < len(rows); start += batchSize {
		batch := rows[start:min(start+batchSize, len(rows))]
		// DB() for the row count: Upsert does not answer one
		res := repository.New[Product](ctx).Clauses(bySKU()).DB().Create(&batch)
		if res.Error != nil {
			return out, ctx.NewError(res.Error, errmsgs.DBError, "from_row", start)
		}
		out.Written += res.RowsAffected
		out.Unchanged += int64(len(batch)) - res.RowsAffected
	}
	return out, nil
}

// #endregion upsert

// #region dedupe

// lastPerSKU keeps the last row of each sku. Postgres refuses a statement that
// would update one row twice; sqlite does not, so only production would fail.
func lastPerSKU(feed []FeedRow) []Product {
	at := make(map[string]int, len(feed))
	rows := make([]Product, 0, len(feed))
	for _, f := range feed {
		p := Product{SKU: f.SKU, Name: f.Name, PriceSatang: f.PriceSatang}
		if i, seen := at[f.SKU]; seen {
			rows[i] = p
			continue
		}
		at[f.SKU] = len(rows)
		rows = append(rows, p)
	}
	return rows
}

// #endregion dedupe

// #region one

// Put upserts one product and answers the row as it is in the table. p.ID after
// the insert is not enough: when the sku was there, it is an id nobody stored.
func Put(ctx core.IContext, p *Product) (*Product, core.IError) {
	products := repository.New[Product](ctx)
	// one row and nothing to count, so no WHERE: updated_at moves on every Put
	if err := products.Upsert(p, repository.OnConflict("sku").Update("name", "price_satang")); err != nil {
		return nil, ctx.NewError(err, err)
	}
	saved, err := products.FindOne("sku = ?", p.SKU)
	if err != nil {
		return nil, ctx.NewError(err, err)
	}
	return saved, nil
}

// #endregion one
