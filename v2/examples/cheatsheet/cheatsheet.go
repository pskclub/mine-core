// Package cheatsheet is the code of the one-page quick reference and of the
// AGENTS.md that services hand to their coding agents. Both quote the regions
// below, so what an agent copies is code that compiled and passed its tests.
package cheatsheet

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

// #region model
type Article struct {
	ID        string     `json:"id" gorm:"column:id;primaryKey"`
	Slug      string     `json:"slug" gorm:"column:slug;uniqueIndex"`
	Title     string     `json:"title" gorm:"column:title"`
	Pinned    bool       `json:"pinned" gorm:"column:pinned"`
	AuthorID  string     `json:"author_id" gorm:"column:author_id"`
	CreatedAt *time.Time `json:"created_at" gorm:"column:created_at"`
	UpdatedAt *time.Time `json:"updated_at" gorm:"column:updated_at"`
}

func (Article) TableName() string { return "articles" }

// #endregion model

// #region errors
// the service's own errors, compared with errors.Is; framework ones are in errmsgs
var ErrArticleNotFound = core.New(http.StatusNotFound, "ARTICLE_NOT_FOUND", "article not found")

// #endregion errors

// #region request
type CreateRequest struct {
	Slug   *string `json:"slug"` // pointers: nil means "not sent"
	Title  *string `json:"title"`
	Pinned *bool   `json:"pinned"`
}

func (r *CreateRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("slug", r.Slug).Trim().Lower().Required().Max(80).Unique("articles", "slug")
	v.Str("title", r.Title).Trim().Required().Length(3, 200)
	return v.Error()
}

type UpdateRequest struct {
	ID     *string `param:"id" json:"-"`
	Title  *string `json:"title"`
	Pinned *bool   `json:"pinned"`
}

func (r *UpdateRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("id", r.ID).Required().UUID()
	v.Str("title", r.Title).Trim().NotBlank().Length(3, 200) // NotBlank: "" is refused, absent is fine
	return v.Error()
}

// #endregion request

// #region handler
// Routes is called once with the server; one middleware per line says who may call.
func Routes(e *core.Server, auth *core.Auth) {
	e.GET("/articles", list)
	e.POST("/articles", create, auth.Middleware())
	e.PATCH("/articles/:id", update, auth.Middleware())
	e.DELETE("/articles/:id", remove, auth.Middleware(), auth.RequireRole("editor"))
}

func create(c core.IHTTPContext) error {
	req := &CreateRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err // 400 {code, message, fields}
	}
	article, err := Create(c, c.GetUser().ID, req)
	if err != nil {
		return err // any core.IError renders itself
	}
	return c.JSON(http.StatusCreated, article)
}

// GET /articles?page=1&limit=20&q=go&order_by=title asc
func list(c core.IHTTPContext) error {
	opts := c.GetPageOptionsWithAllowed("created_at", "title") // never sort by an unlisted column
	// DefaultOrder and not .Order(), which would win over what the client asked for
	page, err := repository.New[Article](c).Pagination(opts.DefaultOrder("created_at desc", "id desc"))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, page) // {items, total, count, page, limit, …}
}

// #endregion handler

func update(c core.IHTTPContext) error {
	req := &UpdateRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}
	article, err := Update(c, req)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, article)
}

func remove(c core.IHTTPContext) error {
	if err := Delete(c, c.Param("id")); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

// #region service
// Business code takes core.IContext, so a request, a job and a test all call it.
func Create(ctx core.IContext, authorID string, req *CreateRequest) (*Article, core.IError) {
	article := &Article{
		ID: utils.NewUUID(), Slug: *req.Slug, Title: *req.Title,
		Pinned: utils.ToNonPointerOr(req.Pinned, false), AuthorID: authorID,
	}
	if err := repository.New[Article](ctx).Create(article); err != nil {
		return nil, ctx.NewError(err, err) // keeps its status, reports a 5xx once
	}
	return article, nil
}

func Find(ctx core.IContext, id string) (*Article, core.IError) {
	article, err := repository.New[Article](ctx).FindOne("id = ?", id)
	if errors.Is(err, errmsgs.NotFound) {
		return nil, ctx.NewError(err, ErrArticleNotFound)
	}
	if err != nil {
		return nil, ctx.NewError(err, err)
	}
	return article, nil
}

func Update(ctx core.IContext, req *UpdateRequest) (*Article, core.IError) {
	if _, err := Find(ctx, *req.ID); err != nil {
		return nil, err
	}
	fields := map[string]any{} // a map: Updates(struct) silently skips false, 0 and ""
	if req.Title != nil {
		fields["title"] = *req.Title
	}
	if req.Pinned != nil {
		fields["pinned"] = *req.Pinned
	}
	if len(fields) > 0 {
		if err := repository.New[Article](ctx).Where("id = ?", *req.ID).Updates(fields); err != nil {
			return nil, ctx.NewError(err, err)
		}
	}
	return Find(ctx, *req.ID)
}

func Delete(ctx core.IContext, id string) core.IError {
	// plain Delete does not say whether a row was there
	n, err := repository.New[Article](ctx).Where("id = ?", id).Affected().Delete()
	if err != nil {
		return ctx.NewError(err, err)
	}
	if n == 0 {
		return ErrArticleNotFound
	}
	return nil
}

// #endregion service
