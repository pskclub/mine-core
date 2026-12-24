// Package apikeys issues opaque API keys for machines and accepts them on the
// same routes as the users' JWT.
package apikeys

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

// Who is calling, read from c.GetUser().Segment.
const (
	SegmentUser    = "user"
	SegmentMachine = "machine"
)

// lastUsedEvery keeps a busy key from writing its row on every request.
const lastUsedEvery = time.Minute

var ErrKeyNotFound = core.New(http.StatusNotFound, "API_KEY_NOT_FOUND", "api key not found")

type APIKey struct {
	ID      string `json:"id" gorm:"column:id;primaryKey"`
	OwnerID string `json:"-" gorm:"column:owner_id;index"`
	Name    string `json:"name" gorm:"column:name"`
	// Hint is the start of the key, for telling two keys apart in a list
	Hint       string     `json:"hint" gorm:"column:hint"`
	KeyHash    string     `json:"-" gorm:"column:key_hash;uniqueIndex"`
	ExpiresAt  *time.Time `json:"expires_at" gorm:"column:expires_at"`
	RevokedAt  *time.Time `json:"revoked_at" gorm:"column:revoked_at"`
	LastUsedAt *time.Time `json:"last_used_at" gorm:"column:last_used_at"`
	CreatedAt  *time.Time `json:"created_at" gorm:"column:created_at"`
}

func (APIKey) TableName() string { return "api_keys" }

// #region issue

type CreateRequest struct {
	Name      *string `json:"name"`
	ExpiresIn *int64  `json:"expires_in_days"`
}

func (r *CreateRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("name", r.Name).Trim().Required().Max(100)
	v.Int("expires_in_days", r.ExpiresIn).Required().Between(1, 365)
	return v.Error()
}

func create(c core.IHTTPContext) error {
	req := &CreateRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}
	// 130 random bits. The prefix lets a secret scanner, and a person reading a
	// config file, recognise what this is.
	raw := "shop_" + rand.Text()
	expires := time.Now().UTC().AddDate(0, 0, int(*req.ExpiresIn))
	key := &APIKey{
		ID: utils.NewUUID(), OwnerID: c.GetUser().ID, Name: *req.Name,
		Hint: raw[:9], KeyHash: utils.SHA256(raw), ExpiresAt: &expires,
	}
	if err := repository.New[APIKey](c).Create(key); err != nil {
		return c.NewError(err, err)
	}
	// the only time the key itself leaves the service
	return c.JSON(http.StatusCreated, map[string]any{"key": raw, "api_key": key})
}

// #endregion issue

// #region verify

// lookup answers who a key belongs to. It reads the row on every request, which
// is what makes a revoke take effect on the next one.
func lookup(app *core.App) func(context.Context, string) (*core.ContextUser, error) {
	return func(reqCtx context.Context, hash string) (*core.ContextUser, error) {
		ctx := app.NewContext(reqCtx, core.ModeHTTP)
		now := time.Now().UTC()

		key, err := repository.New[APIKey](ctx).
			Where("key_hash = ? AND revoked_at IS NULL AND expires_at > ?", hash, now).
			FindOne()
		if errors.Is(err, errmsgs.NotFound) {
			return nil, errmsgs.Unauthorized // returned as is, NOT_FOUND would answer 404
		}
		if err != nil {
			return nil, ctx.NewError(err, err) // not checked, so not a 401
		}

		if key.LastUsedAt == nil || now.Sub(*key.LastUsedAt) > lastUsedEvery {
			if err := repository.New[APIKey](ctx).Where("id = ?", key.ID).Update("last_used_at", now); err != nil {
				ctx.Log().Warn("api key last_used_at not saved", "api_key_id", key.ID, "err", err)
			}
		}
		return &core.ContextUser{ID: key.OwnerID, Segment: SegmentMachine, Data: map[string]string{"api_key_id": key.ID}}, nil
	}
}

func resolveUser(claims jwt.MapClaims) (*core.ContextUser, error) {
	id, _ := claims["sub"].(string)
	if id == "" {
		return nil, errmsgs.Unauthorized
	}
	return &core.ContextUser{ID: id, Segment: SegmentUser}, nil
}

// #endregion verify

// #region mount
func Mount(e *core.Server, jwtSecret string) {
	auth := core.NewAuth(core.ChainVerifiers(
		core.JWTVerifier(jwtSecret, resolveUser), // needs no query, so it goes first
		core.HashedTokenVerifier(lookup(e.App())),
	))

	e.GET("/orders", listOrders, auth.Middleware()) // people and machines

	// people only: a leaked key must not be able to make itself a new one
	e.POST("/api-keys", create, auth.Middleware(), auth.RequireRole(SegmentUser))
	e.GET("/api-keys", list, auth.Middleware(), auth.RequireRole(SegmentUser))
	e.DELETE("/api-keys/:id", revoke, auth.Middleware(), auth.RequireRole(SegmentUser))
}

// #endregion mount

func ownedBy(id string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB { return db.Where("owner_id = ?", id) }
}

func list(c core.IHTTPContext) error {
	keys, err := repository.New[APIKey](c).Scopes(ownedBy(c.GetUser().ID)).Order("created_at desc").FindAll()
	if err != nil {
		return c.NewError(err, err)
	}
	return c.JSON(http.StatusOK, keys)
}

// #region revoke
func revoke(c core.IHTTPContext) error {
	n, err := repository.New[APIKey](c).Scopes(ownedBy(c.GetUser().ID)).
		Where("id = ? AND revoked_at IS NULL", c.Param("id")).
		Affected().Update("revoked_at", time.Now().UTC())
	if err != nil {
		return c.NewError(err, err)
	}
	if n == 0 {
		return ErrKeyNotFound // no such key, somebody else's, or already revoked
	}
	return c.NoContent(http.StatusNoContent)
}

// #endregion revoke

func listOrders(c core.IHTTPContext) error {
	return c.JSON(http.StatusOK, map[string]any{"owner_id": c.GetUser().ID, "caller": c.GetUser().Segment})
}
