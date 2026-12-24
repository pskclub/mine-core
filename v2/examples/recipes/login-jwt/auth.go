// Package loginjwt registers an account, signs it in with a password and
// guards routes with the JWT it answers.
package loginjwt

import (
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

const accessTokenTTL = time.Hour

var (
	ErrInvalidCredentials = core.New(http.StatusUnauthorized, "INVALID_CREDENTIALS", "email or password is incorrect")
	ErrEmailTaken         = core.New(http.StatusConflict, "EMAIL_TAKEN", "this email is already registered")
	ErrNoSecret           = core.New(http.StatusInternalServerError, "CONFIG_ERROR", "JWT_SECRET is not set")
)

type Account struct {
	ID           string `json:"id" gorm:"column:id;primaryKey"`
	Email        string `json:"email" gorm:"column:email;uniqueIndex"`
	Name         string `json:"name" gorm:"column:name"`
	PasswordHash string `json:"-" gorm:"column:password_hash"`
}

func (Account) TableName() string { return "accounts" }

func (a *Account) BeforeCreate(*gorm.DB) error {
	if a.ID == "" {
		a.ID = utils.NewUUID()
	}
	return nil
}

type RegisterRequest struct {
	Email    *string `json:"email"`
	Name     *string `json:"name"`
	Password *string `json:"password"`
}

func (r *RegisterRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("email", r.Email).Trim().Lower().Required().Email()
	v.Str("name", r.Name).Trim().Required().Max(100)
	v.Str("password", r.Password).Required().Min(10)
	// bcrypt refuses more than 72 bytes, and Max counts characters: a Thai
	// character is three bytes, so 25 of them are already too long
	v.Must("password", "PASSWORD_TOO_LONG", len(utils.ToNonPointer(r.Password)) <= 72).
		Message("The password field must be at most 72 bytes")
	return v.Error()
}

type LoginRequest struct {
	Email    *string `json:"email"`
	Password *string `json:"password"`
}

func (r *LoginRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("email", r.Email).Trim().Lower().Required()
	v.Str("password", r.Password).Required()
	return v.Error()
}

type handler struct {
	auth *core.Auth
	// decoyHash is compared when the email is unknown, so that both failures
	// cost one bcrypt and take the same time
	decoyHash string
}

// #region mount

// Mount registers the routes. It refuses to start without a secret: a token
// signed with an empty key is one anybody can sign.
func Mount(e *core.Server) core.IError {
	secret := e.App().Config().JWTSecret
	if secret == "" {
		return ErrNoSecret
	}
	decoy, err := utils.HashPassword(utils.NewUUID())
	if err != nil {
		return core.Wrap(err, "hash the decoy password")
	}
	h := &handler{auth: core.NewJWTAuth(secret, core.WithUserResolver(resolveUser)), decoyHash: decoy}

	e.POST("/auth/register", h.register)
	e.POST("/auth/login", h.login, core.RateLimit(e.App().Cache(), 10, time.Minute))
	e.GET("/me", h.me, h.auth.Middleware())
	return nil
}

// resolveUser refuses a token with no subject. The default resolver accepts it
// and hands the handler a user whose ID is "".
func resolveUser(claims jwt.MapClaims) (*core.ContextUser, error) {
	id, _ := claims["sub"].(string)
	if id == "" {
		return nil, errmsgs.Unauthorized
	}
	return &core.ContextUser{ID: id}, nil
}

// #endregion mount

// #region register
func (h *handler) register(c core.IHTTPContext) error {
	req := &RegisterRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}
	hash, hashErr := utils.HashPassword(*req.Password)
	if hashErr != nil {
		return c.NewError(hashErr, errmsgs.InternalServerError)
	}
	account := &Account{Email: *req.Email, Name: *req.Name, PasswordHash: hash}
	if err := repository.New[Account](c).Create(account); err != nil {
		// the unique index decides, so two sign-ups at once cannot both win
		if errors.Is(err, errmsgs.DuplicateKey) {
			return ErrEmailTaken
		}
		return c.NewError(err, err)
	}
	return c.JSON(http.StatusCreated, account)
}

// #endregion register

// #region login
func (h *handler) login(c core.IHTTPContext) error {
	req := &LoginRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}
	account, err := h.checkPassword(c, *req.Email, *req.Password)
	if err != nil {
		return err
	}
	// only what identifies the caller: a claim cannot be changed, or taken
	// back, before the token expires
	token, err := h.auth.SignToken(jwt.MapClaims{"sub": account.ID}, accessTokenTTL)
	if err != nil {
		return c.NewError(err, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"access_token": token, "expires_in": int(accessTokenTTL.Seconds())})
}

func (h *handler) checkPassword(ctx core.IContext, email, password string) (*Account, core.IError) {
	account, err := repository.New[Account](ctx).FindOne("email = ?", email)
	if errors.Is(err, errmsgs.NotFound) {
		utils.ComparePassword(h.decoyHash, password)
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, ctx.NewError(err, err) // the database is down, not a wrong password
	}
	if !utils.ComparePassword(account.PasswordHash, password) {
		return nil, ErrInvalidCredentials
	}
	return account, nil
}

// #endregion login

func (h *handler) me(c core.IHTTPContext) error {
	account, err := repository.New[Account](c).FindOne("id = ?", c.GetUser().ID)
	if errors.Is(err, errmsgs.NotFound) {
		return errmsgs.Unauthorized // the token outlived the account
	}
	if err != nil {
		return c.NewError(err, err)
	}
	return c.JSON(http.StatusOK, account)
}
