// Package crudresource is one complete REST resource: create, list, get, patch
// and delete, written the way every other resource in a service should be.
package crudresource

import (
	"errors"
	"net/http"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

var ErrProductNotFound = core.New(http.StatusNotFound, "PRODUCT_NOT_FOUND", "product not found")

type Product struct {
	ID          string     `json:"id" gorm:"column:id;primaryKey"`
	SKU         string     `json:"sku" gorm:"column:sku;uniqueIndex"`
	Name        string     `json:"name" gorm:"column:name"`
	PriceSatang int64      `json:"price_satang" gorm:"column:price_satang"`
	Active      bool       `json:"active" gorm:"column:active"`
	CreatedAt   *time.Time `json:"created_at" gorm:"column:created_at"`
	UpdatedAt   *time.Time `json:"updated_at" gorm:"column:updated_at"`
}

func (Product) TableName() string { return "products" }

// Routes is what the service's module calls; add its auth middleware here.
func Routes(e *core.Server) {
	e.POST("/products", create)
	e.GET("/products", list)
	e.GET("/products/:id", find)
	e.PATCH("/products/:id", update)
	e.DELETE("/products/:id", remove)
}

// #region request
type CreateRequest struct {
	SKU         *string `json:"sku"`
	Name        *string `json:"name"`
	PriceSatang *int64  `json:"price_satang"`
	Active      *bool   `json:"active"`
}

func (r *CreateRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("sku", r.SKU).Trim().Required().Max(40).Unique("products", "sku")
	v.Str("name", r.Name).Trim().Required().Max(120)
	v.Int("price_satang", r.PriceSatang).Required().Min(0)
	return v.Error()
}

type IDRequest struct {
	ID *string `param:"id" json:"-"`
}

func (r *IDRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("id", r.ID).Required().UUID()
	return v.Error()
}

type UpdateRequest struct {
	IDRequest
	SKU         *string `json:"sku"`
	Name        *string `json:"name"`
	PriceSatang *int64  `json:"price_satang"`
	Active      *bool   `json:"active"`
}

func (r *UpdateRequest) Valid(ctx core.IContext) core.IError {
	// the id first, on its own: Except below puts it in a query, where postgres
	// answers a malformed uuid with an error, and that would be a 500
	if err := r.IDRequest.Valid(ctx); err != nil {
		return err
	}
	v := valid.New(ctx)
	v.Str("sku", r.SKU).Trim().NotBlank().Max(40).Unique("products", "sku", valid.Except("id", *r.ID))
	v.Str("name", r.Name).Trim().NotBlank().Max(120)
	v.Int("price_satang", r.PriceSatang).Min(0)
	return v.Error()
}

// #endregion request

// #region service
func Create(ctx core.IContext, req *CreateRequest) (*Product, core.IError) {
	p := &Product{
		ID: utils.NewUUID(), SKU: *req.SKU, Name: *req.Name, PriceSatang: *req.PriceSatang,
		Active: utils.ToNonPointerOr(req.Active, true),
	}
	if err := repository.New[Product](ctx).Create(p); err != nil {
		return nil, ctx.NewError(err, err)
	}
	return p, nil
}

func Find(ctx core.IContext, id string) (*Product, core.IError) {
	p, err := repository.New[Product](ctx).FindOne("id = ?", id)
	if errors.Is(err, errmsgs.NotFound) {
		return nil, ctx.NewError(err, ErrProductNotFound)
	}
	if err != nil {
		return nil, ctx.NewError(err, err)
	}
	return p, nil
}

func Update(ctx core.IContext, req *UpdateRequest) (*Product, core.IError) {
	if _, err := Find(ctx, *req.ID); err != nil {
		return nil, err
	}
	// a map, not a Product: Updates skips the zero fields of a struct, so
	// active=false and price_satang=0 would be dropped without an error
	fields := map[string]any{}
	if req.SKU != nil {
		fields["sku"] = *req.SKU
	}
	if req.Name != nil {
		fields["name"] = *req.Name
	}
	if req.PriceSatang != nil {
		fields["price_satang"] = *req.PriceSatang
	}
	if req.Active != nil {
		fields["active"] = *req.Active
	}
	if len(fields) > 0 {
		if err := repository.New[Product](ctx).Where("id = ?", *req.ID).Updates(fields); err != nil {
			return nil, ctx.NewError(err, err)
		}
	}
	return Find(ctx, *req.ID)
}

func Delete(ctx core.IContext, id string) core.IError {
	// Affected for the row count: Repo.Delete reports a missing id as success
	n, err := repository.New[Product](ctx).Where("id = ?", id).Affected().Delete()
	if err != nil {
		return ctx.NewError(err, err)
	}
	if n == 0 {
		return ctx.NewError(nil, ErrProductNotFound)
	}
	return nil
}

// #endregion service

// #region handler
func create(c core.IHTTPContext) error {
	req := &CreateRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}
	p, err := Create(c, req)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, p)
}

func update(c core.IHTTPContext) error {
	req := &UpdateRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}
	p, err := Update(c, req)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, p)
}

func remove(c core.IHTTPContext) error {
	req := &IDRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}
	if err := Delete(c, *req.ID); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

// #endregion handler

func find(c core.IHTTPContext) error {
	req := &IDRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}
	p, err := Find(c, *req.ID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, p)
}

func list(c core.IHTTPContext) error {
	opts := c.GetPageOptionsWithAllowed("created_at", "name", "price_satang").DefaultOrder("created_at desc")
	opts.OrderBy = append(opts.OrderBy, "id desc") // behind the client's order too: no row on two pages when rows tie
	page, err := repository.New[Product](c).Pagination(opts)
	if err != nil {
		return c.NewError(err, err)
	}
	return c.JSON(http.StatusOK, page)
}
