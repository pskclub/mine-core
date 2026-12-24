// Package ownedbyme serves rows that belong to the caller. Ownership is a
// condition inside every statement, reads and writes alike.
package ownedbyme

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v5"
	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

// ErrAddressNotFound answers both "no such id" and "not yours".
var ErrAddressNotFound = core.New(http.StatusNotFound, "ADDRESS_NOT_FOUND", "address not found")

type Address struct {
	ID        string `json:"id" gorm:"column:id;primaryKey"`
	UserID    string `json:"-" gorm:"column:user_id;index"`
	Label     string `json:"label" gorm:"column:label"`
	Line      string `json:"line" gorm:"column:line"`
	IsDefault bool   `json:"is_default" gorm:"column:is_default"`
}

func (Address) TableName() string { return "addresses" }

// #region mine
// mine is the only way this package reaches the addresses table: a repository
// already limited to the caller's rows, so no query can forget the condition.
func mine(ctx core.IContext) *repository.Repo[Address] {
	repo := repository.New[Address](ctx)
	user := ctx.GetUser()
	if user == nil || user.ID == "" {
		// a route registered without its auth middleware: run no query at all
		denied := repo.DB()
		_ = denied.AddError(errmsgs.Unauthorized)
		return repository.NewWithDB[Address](ctx, denied)
	}
	return repo.Where("user_id = ?", user.ID)
}

// #endregion mine

type SaveRequest struct {
	Label *string `json:"label"`
	Line  *string `json:"line"`
}

func (r *SaveRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("label", r.Label).Trim().Required().Max(60)
	v.Str("line", r.Line).Trim().Required().Max(500)
	return v.Error()
}

// #region write
func Create(ctx core.IContext, req *SaveRequest) (*Address, core.IError) {
	user := ctx.GetUser()
	if user == nil {
		return nil, ctx.NewError(nil, errmsgs.Unauthorized)
	}
	// the owner comes from the token. SaveRequest has no user_id to send
	a := &Address{ID: utils.NewUUID(), UserID: user.ID, Label: *req.Label, Line: *req.Line}
	if err := repository.New[Address](ctx).Create(a); err != nil {
		return nil, ctx.NewError(err, err)
	}
	return a, nil
}

func Update(ctx core.IContext, id string, req *SaveRequest) core.IError {
	n, err := mine(ctx).Where("id = ?", id).Affected().
		Updates(map[string]any{"label": *req.Label, "line": *req.Line})
	return oneRow(ctx, n, err)
}

// SetDefault makes id the caller's only default address.
func SetDefault(ctx core.IContext, id string) core.IError {
	if _, err := Find(ctx, id); err != nil {
		return err
	}
	// one statement for "this one yes, my others no", so two requests at once
	// cannot leave two defaults behind
	if err := mine(ctx).Updates(map[string]any{"is_default": gorm.Expr("id = ?", id)}); err != nil {
		return ctx.NewError(err, err)
	}
	return nil
}

func Delete(ctx core.IContext, id string) core.IError {
	n, err := mine(ctx).Where("id = ?", id).Affected().Delete()
	return oneRow(ctx, n, err)
}

// oneRow turns "the statement matched nothing" into a 404. Without it a write
// to somebody else's id changes nothing and still answers success.
func oneRow(ctx core.IContext, affected int64, err core.IError) core.IError {
	if err != nil {
		return ctx.NewError(err, err)
	}
	if affected == 0 {
		return ctx.NewError(nil, ErrAddressNotFound)
	}
	return nil
}

// #endregion write

func Find(ctx core.IContext, id string) (*Address, core.IError) {
	a, err := mine(ctx).FindOne("id = ?", id)
	if errors.Is(err, errmsgs.NotFound) {
		return nil, ctx.NewError(err, ErrAddressNotFound)
	}
	if err != nil {
		return nil, ctx.NewError(err, err)
	}
	return a, nil
}

func List(ctx core.IContext, opts *core.PageOptions) (*core.Page[Address], core.IError) {
	opts.OrderBy = []string{"is_default desc", "id"}
	page, err := mine(ctx).Pagination(opts)
	if err != nil {
		return nil, ctx.NewError(err, err)
	}
	return page, nil
}

// Routes puts auth on the group, so a route added later has it too.
func Routes(e *core.Server, auth echo.MiddlewareFunc) {
	g := e.Group("/me/addresses", auth)
	g.GET("", func(c core.IHTTPContext) error {
		page, err := List(c, c.GetPageOptions())
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, page)
	})
	g.POST("", func(c core.IHTTPContext) error {
		req := &SaveRequest{}
		if err := c.BindWithValidate(req); err != nil {
			return err
		}
		a, err := Create(c, req)
		if err != nil {
			return err
		}
		return c.JSON(http.StatusCreated, a)
	})
	g.GET("/:id", byID(func(c core.IHTTPContext, id string) error {
		a, err := Find(c, id)
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, a)
	}))
	g.PUT("/:id", byID(func(c core.IHTTPContext, id string) error {
		req := &SaveRequest{}
		if err := c.BindWithValidate(req); err != nil {
			return err
		}
		return noContent(c, Update(c, id, req))
	}))
	g.PUT("/:id/default", byID(func(c core.IHTTPContext, id string) error { return noContent(c, SetDefault(c, id)) }))
	g.DELETE("/:id", byID(func(c core.IHTTPContext, id string) error { return noContent(c, Delete(c, id)) }))
}

// byID answers a malformed id like any other id the caller does not have. Passed
// on, a postgres uuid column refuses it with an error and the write is a 500.
func byID(h func(c core.IHTTPContext, id string) error) core.HandlerFunc {
	return func(c core.IHTTPContext) error {
		id := c.Param("id")
		if !utils.IsUUID(id) {
			return ErrAddressNotFound
		}
		return h(c, id)
	}
}

func noContent(c core.IHTTPContext, err core.IError) error {
	if err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}
