// Package optimisticlock lets two people edit one article without the later
// save silently erasing the earlier one.
package optimisticlock

import (
	"errors"
	"net/http"
	"time"

	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/valid"
)

var (
	ErrArticleNotFound = core.New(http.StatusNotFound, "ARTICLE_NOT_FOUND", "article not found")
	ErrVersionConflict = core.New(http.StatusConflict, "VERSION_CONFLICT", "somebody else has saved this article since you opened it")
)

type Article struct {
	ID        string     `json:"id" gorm:"column:id;primaryKey"`
	Title     string     `json:"title" gorm:"column:title"`
	Body      string     `json:"body" gorm:"column:body"`
	Version   int64      `json:"version" gorm:"column:version;not null;default:1"`
	UpdatedAt *time.Time `json:"updated_at" gorm:"column:updated_at"`
}

func (Article) TableName() string { return "articles" }

type UpdateRequest struct {
	ID      string  `param:"id" json:"-"`
	Title   *string `json:"title"`
	Body    *string `json:"body"`
	Version *int64  `json:"version"` // the version the editor opened
}

func (r *UpdateRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("title", r.Title).Trim().Required().Max(200)
	v.Str("body", r.Body).Required()
	v.Int("version", r.Version).Required().Min(1)
	return v.Error()
}

// #region save

// save writes changes only if the article is still at version. The comparison
// and the write are one statement, so of two saves at once one matches no row.
func save(ctx core.IContext, id string, version int64, changes map[string]any) core.IError {
	changes["version"] = gorm.Expr("version + 1")
	saved, err := repository.New[Article](ctx).
		Where("id = ? AND version = ?", id, version).
		Affected().Updates(changes)
	if err != nil {
		return ctx.NewError(err, err)
	}
	if saved == 1 {
		return nil
	}

	current, err := find(ctx, id) // moved on, or gone?
	if err != nil {
		return err
	}
	return ErrVersionConflict.WithFields(map[string]any{"version": map[string]any{
		"code":    "VERSION_CONFLICT",
		"message": "the article has moved on",
		"data":    map[string]any{"current": current.Version},
	}})
}

// #endregion save

func find(ctx core.IContext, id string) (*Article, core.IError) {
	article, err := repository.New[Article](ctx).FindOne("id = ?", id)
	if errors.Is(err, errmsgs.NotFound) {
		return nil, ErrArticleNotFound
	}
	if err != nil {
		return nil, ctx.NewError(err, err)
	}
	return article, nil
}

// #region handler

// Get answers the version with the article, and the editor sends it back.
func Get(c core.IHTTPContext) error {
	article, err := find(c, c.Param("id"))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, article)
}

func Update(c core.IHTTPContext) error {
	req := &UpdateRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}
	if err := save(c, req.ID, *req.Version, map[string]any{"title": *req.Title, "body": *req.Body}); err != nil {
		return err // a person decides what to do with a 409; never retry it for them
	}
	return Get(c)
}

// #endregion handler

// #region retry

// Change is for code editing an article: read it, work out the change, save. On
// a conflict it starts over from the new row, so change must be computed from
// the article it is given and have no side effect.
func Change(ctx core.IContext, id string, change func(Article) map[string]any) core.IError {
	policy := core.RetryPolicy{
		Attempts: 5,
		Base:     10 * time.Millisecond,
		RetryIf:  func(err error) bool { return errors.Is(err, ErrVersionConflict) },
	}
	err := core.Retry(ctx, policy, func(int) error {
		article, err := find(ctx, id)
		if err != nil {
			return err
		}
		changes := change(*article)
		if len(changes) == 0 {
			return nil // nothing to do any more
		}
		return save(ctx, id, article.Version, changes)
	})
	if err != nil {
		return core.From(err)
	}
	return nil
}

// #endregion retry
