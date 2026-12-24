// Package listsearchfilter is a list endpoint an admin table can sit on: a
// search box, typed filters, sorting the client controls, and stable pages.
package listsearchfilter

import (
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/valid"
)

const maxPageSize = 100

// a fixed zone needs no tzdata in the image, and Thailand has no daylight saving
var bangkok = time.FixedZone("ICT", 7*60*60)

type Invoice struct {
	ID           string    `gorm:"column:id;primaryKey"`
	Number       string    `gorm:"column:number;uniqueIndex"`
	CustomerName string    `gorm:"column:customer_name"`
	Status       string    `gorm:"column:status;index:idx_invoices_status_issued,priority:1"`
	TotalSatang  int64     `gorm:"column:total_satang"`
	IssuedAt     time.Time `gorm:"column:issued_at;index:idx_invoices_status_issued,priority:2"`
	InternalNote string    `gorm:"column:internal_note"`
}

func (Invoice) TableName() string { return "invoices" }

// InvoiceItem is what the client sees: a column added to Invoice stays private
// until somebody adds it here.
type InvoiceItem struct {
	ID           string    `json:"id"`
	Number       string    `json:"number"`
	CustomerName string    `json:"customer_name"`
	Status       string    `json:"status"`
	TotalSatang  int64     `json:"total_satang"`
	IssuedAt     time.Time `json:"issued_at"`
}

func toItem(i Invoice) InvoiceItem {
	return InvoiceItem{
		ID: i.ID, Number: i.Number, CustomerName: i.CustomerName,
		Status: i.Status, TotalSatang: i.TotalSatang, IssuedAt: i.IssuedAt,
	}
}

// #region filter
// ListFilter binds ?status=sent&status=overdue&issued_from=2026-03-01&issued_to=2026-03-31.
type ListFilter struct {
	Status     []string `query:"status"`
	IssuedFrom *string  `query:"issued_from"`
	IssuedTo   *string  `query:"issued_to"`
}

func (f *ListFilter) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Arr("status", f.Status).In("draft", "sent", "paid", "overdue")
	from := v.Str("issued_from", f.IssuedFrom).Date().AsTime().Value()
	to := v.Str("issued_to", f.IssuedTo).Date().AsTime().Value()
	if from != nil && to != nil {
		v.Must("issued_to", "INVALID_DATE_RANGE", !to.Before(*from)).
			Message("issued_to must not be before issued_from")
	}
	return v.Error()
}

// scope adds a condition only for what was sent, so it is safe on an empty filter.
func (f *ListFilter) scope(db *gorm.DB) *gorm.DB {
	if len(f.Status) > 0 {
		db = db.Where("status IN ?", f.Status)
	}
	if day, ok := startOfDay(f.IssuedFrom); ok {
		db = db.Where("issued_at >= ?", day.UTC())
	}
	if day, ok := startOfDay(f.IssuedTo); ok {
		// up to, not including, the next midnight: the whole last day counts
		db = db.Where("issued_at < ?", day.AddDate(0, 0, 1).UTC())
	}
	return db
}

// startOfDay reads the date as the user meant it: midnight in Thailand, not UTC.
func startOfDay(s *string) (time.Time, bool) {
	if s == nil {
		return time.Time{}, false
	}
	return valid.ParseTimeIn(bangkok, *s, time.DateOnly)
}

// #endregion filter

// #region search
// "!" rather than a backslash, which MySQL and Postgres read differently in a literal
var likeEscaper = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

// search matches q anywhere in number or customer_name, whatever its case.
// LOWER + LIKE because ILIKE exists on postgres only.
func search(q string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		q = strings.TrimSpace(q)
		if q == "" {
			return db
		}
		like := "%" + likeEscaper.Replace(strings.ToLower(q)) + "%"
		return db.Where("(LOWER(number) LIKE ? ESCAPE '!' OR LOWER(customer_name) LIKE ? ESCAPE '!')", like, like)
	}
}

// #endregion search

// #region list
func ListInvoices(ctx core.IContext, filter *ListFilter, opts *core.PageOptions) (*core.Page[InvoiceItem], core.IError) {
	opts = opts.DefaultOrder("issued_at desc")
	// not part of the default: an order the client chose needs it as well. Last,
	// so it only decides between rows the columns before it call equal
	opts.OrderBy = append(opts.OrderBy, "id desc")
	opts.Limit = min(opts.Limit, maxPageSize)

	page, err := repository.New[Invoice](ctx).Scopes(filter.scope, search(opts.Q)).Pagination(opts)
	if err != nil {
		return nil, ctx.NewError(err, err)
	}
	return core.MapPage(page, toItem), nil
}

func list(c core.IHTTPContext) error {
	filter := &ListFilter{}
	if err := c.BindWithValidate(filter); err != nil {
		return err
	}
	page, err := ListInvoices(c, filter, c.GetPageOptionsWithAllowed("issued_at", "total_satang", "number"))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, page)
}

// #endregion list

// Routes is what the service's module calls; add its auth middleware here.
func Routes(e *core.Server) {
	e.GET("/invoices", list)
}
