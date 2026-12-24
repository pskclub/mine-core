// Package testkit is the test helper package every service ends up with, next to
// a service just big enough to need all of it: invoices that belong to a user,
// are priced by an upstream and fall due by the clock.
package testkit

import (
	"net/http"
	"time"

	"github.com/labstack/echo/v5"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

type Invoice struct {
	ID         string    `json:"id" gorm:"primaryKey;size:36"`
	UserID     string    `json:"user_id" gorm:"size:36;not null;index"`
	AmountUSD  int64     `json:"amount_usd" gorm:"not null"`
	AmountBaht int64     `json:"amount_baht" gorm:"not null"`
	DueAt      time.Time `json:"due_at" gorm:"not null"`
}

func (Invoice) TableName() string { return "invoices" }

// AllModels is every table of the service.
func AllModels() []any { return []any{&Invoice{}} }

// Modules is the composition root, what cmd/modules.go is in a real service. Now
// is a parameter so that a test can stop the clock; main passes time.Now.
func Modules(now func() time.Time) (*core.ModuleSet, core.IError) {
	return core.NewModules(&invoiceModule{now: now})
}

type invoiceModule struct{ now func() time.Time }

func (*invoiceModule) Name() string { return "invoice" }

func (m *invoiceModule) Routes(e *core.Server) {
	e.POST("/invoices", m.create, authRequire(e))
	e.GET("/invoices", m.list, authRequire(e))
}

func authRequire(e *core.Server) echo.MiddlewareFunc {
	return core.NewJWTAuth(e.App().Config().JWTSecret).Middleware()
}

type createRequest struct {
	AmountUSD *int64 `json:"amount_usd"`
}

func (r *createRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Int("amount_usd", r.AmountUSD).Required().Positive()

	return v.Error()
}

func (m *invoiceModule) create(c core.IHTTPContext) error {
	input := &createRequest{}
	if err := c.BindWithValidate(input); err != nil {
		return err
	}

	var rate struct {
		Baht int64 `json:"baht"`
	}
	r := core.Requester(c)
	if _, err := r.Send(r.R().SetResult(&rate), http.MethodGet, c.ENV().String("rate_url")+"/rates/usd"); err != nil {
		return core.New(http.StatusBadGateway, "RATE_UNAVAILABLE", "the exchange rate is not available").WithCause(err)
	}

	invoice := &Invoice{
		ID: utils.NewUUID(), UserID: c.GetUser().ID,
		AmountUSD: *input.AmountUSD, AmountBaht: *input.AmountUSD * rate.Baht,
		DueAt: m.now().UTC().AddDate(0, 0, 30),
	}
	if err := repository.New[Invoice](c).Create(invoice); err != nil {
		return c.NewError(err, err)
	}
	return c.JSON(http.StatusCreated, invoice)
}

func (m *invoiceModule) list(c core.IHTTPContext) error {
	page, err := repository.New[Invoice](c).Where("user_id = ?", c.GetUser().ID).
		Pagination(c.GetPageOptionsWithAllowed().DefaultOrder("id"))
	if err != nil {
		return c.NewError(err, err)
	}
	return c.JSON(http.StatusOK, page)
}
