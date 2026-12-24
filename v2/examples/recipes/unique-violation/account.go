// Package uniqueviolation answers a taken email or username as an error on that
// field, whether validation saw it or the unique index did.
package uniqueviolation

import (
	"net/http"

	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

// #region model

// The index names are written out because code reads them back. They must be the
// names in the migration.
type Account struct {
	ID       string `json:"id" gorm:"column:id;primaryKey"`
	Email    string `json:"email" gorm:"column:email;uniqueIndex:accounts_email_key"`
	Username string `json:"username" gorm:"column:username;uniqueIndex:accounts_username_key"`
}

func (Account) TableName() string { return "accounts" }

// #endregion model

func (a *Account) BeforeCreate(*gorm.DB) error {
	if a.ID == "" {
		a.ID = utils.NewUUID()
	}
	return nil
}

type CreateRequest struct {
	Email    *string `json:"email"`
	Username *string `json:"username"`
}

// #region valid

// Valid finds the ordinary case, and can report both fields at once.
func (r *CreateRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("email", r.Email).Trim().Lower().Required().Email().Unique("accounts", "email")
	v.Str("username", r.Username).Trim().Lower().Required().Length(3, 30).Unique("accounts", "username")
	return v.Error()
}

// #endregion valid

// #region create
func Create(ctx core.IContext, account *Account) core.IError {
	err := repository.New[Account](ctx).Create(account)
	if err == nil {
		return nil
	}
	if field := takenField(ctx, err, account); field != "" {
		// built with valid, so a lost race answers the body Valid answers
		v := valid.New(ctx)
		v.Must(field, "UNIQUE", false)
		return v.Error()
	}
	return ctx.NewError(err, err)
}

// #endregion create

// #region taken-field

// takenField says which field a unique index refused, or "" when err is something
// else or the index is none of ours.
func takenField(ctx core.IContext, err error, account *Account) string {
	index, refused := repository.UniqueViolation(err)
	switch {
	case !refused:
		return ""
	case index == "accounts_email_key":
		return "email"
	case index == "accounts_username_key":
		return "username"
	case index != "":
		return ""
	}

	// sqlite, which the tests run on, does not name the index: ask which value
	// is there now
	accounts := repository.New[Account](ctx)
	if taken, _ := accounts.Where("email = ?", account.Email).Exists(); taken {
		return "email"
	}
	if taken, _ := accounts.Where("username = ?", account.Username).Exists(); taken {
		return "username"
	}
	return ""
}

// #endregion taken-field

func Handler(c core.IHTTPContext) error {
	req := &CreateRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}
	account := &Account{Email: *req.Email, Username: *req.Username}
	if err := Create(c, account); err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, account)
}
