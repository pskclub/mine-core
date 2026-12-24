package service

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/consts"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/emsgs"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/models"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/account/store"
	"github.com/pskclub/mine-core/v2/utils"
)

// SessionTTL is also how long a removed role keeps working: the role is inside
// the token.
const SessionTTL = 12 * time.Hour

type IAccountService interface {
	Register(input *RegisterPayload) (*models.Account, core.IError)
	EnsureStaff(input *RegisterPayload) core.IError
	Login(email, password string) (*Session, core.IError)
	Find(id string) (*models.Account, core.IError)
}

type accountService struct{ ctx core.IContext }

func NewAccountService(ctx core.IContext) IAccountService { return &accountService{ctx: ctx} }

// Register always creates a customer. Nothing a request carries can ask for
// another role.
func (s *accountService) Register(input *RegisterPayload) (*models.Account, core.IError) {
	return s.create(input, consts.RoleCustomer)
}

// EnsureStaff creates a staff account unless the email exists already, so it can
// run at every boot of every replica.
func (s *accountService) EnsureStaff(input *RegisterPayload) core.IError {
	exists, err := store.Account(s.ctx).Where("email = ?", input.Email).Exists()
	if err != nil {
		return s.ctx.NewError(err, err)
	}
	if exists {
		return nil
	}
	// two replicas booting together can still both get here; the index picks one
	_, err = s.create(input, consts.RoleStaff)
	if errors.Is(err, emsgs.EmailTaken) {
		return nil
	}
	return err
}

func (s *accountService) create(input *RegisterPayload, role string) (*models.Account, core.IError) {
	hash, hErr := utils.HashPassword(input.Password)
	if hErr != nil {
		return nil, s.ctx.NewError(hErr, errmsgs.InternalServerError)
	}
	account := &models.Account{
		BaseModel: models.NewBaseModel(),
		Email:     input.Email, FullName: input.FullName, Role: role, Password: hash,
	}
	// the unique index decides, not a SELECT before the INSERT: two requests at
	// the same moment would both pass that check
	if err := store.Account(s.ctx).Create(account); err != nil {
		if errors.Is(err, errmsgs.DuplicateKey) {
			return nil, emsgs.EmailTaken
		}
		return nil, s.ctx.NewError(err, err)
	}
	s.ctx.Log().Info("account created", "account_id", account.ID, "role", role)

	return account, nil
}

func (s *accountService) Login(email, password string) (*Session, core.IError) {
	account, err := store.Account(s.ctx).FindOne("email = ?", email)
	if errors.Is(err, errmsgs.NotFound) {
		s.ctx.Log().Warn("sign-in failed", "reason", "unknown_email")
		return nil, emsgs.InvalidCredentials
	}
	if err != nil {
		return nil, s.ctx.NewError(err, err)
	}
	if !utils.ComparePassword(account.Password, password) {
		s.ctx.Log().Warn("sign-in failed", "reason", "wrong_password", "account_id", account.ID)
		return nil, emsgs.InvalidCredentials
	}

	token, err := core.SignJWT(s.ctx.ENV().Config().JWTSecret, jwt.MapClaims{
		"sub": account.ID, "role": account.Role,
	}, SessionTTL)
	if err != nil {
		return nil, s.ctx.NewError(err, err)
	}
	return &Session{Token: token, ExpiresAt: time.Now().UTC().Add(SessionTTL), Account: account}, nil
}

func (s *accountService) Find(id string) (*models.Account, core.IError) {
	account, err := store.Account(s.ctx).FindOne("id = ?", id)
	if err != nil {
		return nil, s.ctx.NewError(err, err)
	}
	return account, nil
}
