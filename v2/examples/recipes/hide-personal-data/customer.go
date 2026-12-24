package hidepersonaldata

import (
	"errors"
	"net/http"
	"regexp"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

type Customer struct {
	ID       string   `json:"id" gorm:"primaryKey;size:36"`
	FullName string   `json:"full_name" gorm:"size:120;not null"`
	IDCard   Personal `json:"id_card" gorm:"size:13;uniqueIndex;not null"`
	Phone    Personal `json:"phone" gorm:"size:20;not null"`
}

func (Customer) TableName() string { return "customers" }

// The message names the field, never the value: it goes to the client, to the
// log and to Sentry.
var IDCardTaken = core.New(http.StatusConflict, "ID_CARD_TAKEN", "this id card is already registered")

var (
	idCardFormat = regexp.MustCompile(`^\d{13}$`)
	phoneFormat  = regexp.MustCompile(`^0\d{8,9}$`)
)

type CreateRequest struct {
	FullName *string `json:"full_name"`
	IDCard   *string `json:"id_card"`
	Phone    *string `json:"phone"`
}

func (r *CreateRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("full_name", r.FullName).Trim().Required().Max(120)
	v.Str("id_card", r.IDCard).Required().Match(idCardFormat)
	v.Str("phone", r.Phone).Required().Match(phoneFormat)

	return v.Error()
}

func Create(c core.IHTTPContext) error {
	input := &CreateRequest{}
	if err := c.BindWithValidate(input); err != nil {
		return err
	}
	customer := &Customer{
		ID: utils.NewUUID(), FullName: *input.FullName,
		IDCard: Personal(*input.IDCard), Phone: Personal(*input.Phone),
	}
	if err := repository.New[Customer](c).Create(customer); err != nil {
		if errors.Is(err, errmsgs.DuplicateKey) {
			return IDCardTaken
		}
		return c.NewError(err, err)
	}
	c.Log().Info("customer created", "customer_id", customer.ID, "phone", customer.Phone)

	return c.JSON(http.StatusCreated, customer)
}

type SearchRequest struct {
	IDCard *string `json:"id_card"`
}

func (r *SearchRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("id_card", r.IDCard).Required().Match(idCardFormat)

	return v.Error()
}

// #region search

// Search is a POST so that the ID number travels in the body. In a path it would
// be in our access log, and in a query string in every proxy's before us.
func Search(c core.IHTTPContext) error {
	input := &SearchRequest{}
	if err := c.BindWithValidate(input); err != nil {
		return err
	}
	// as Personal, so that the value is masked if this query is logged as slow
	customer, err := repository.New[Customer](c).FindOne("id_card = ?", Personal(*input.IDCard))
	if err != nil {
		return c.NewError(err, err)
	}
	return c.JSON(http.StatusOK, customer)
}

// #endregion search

// #region verify

// Verify asks a partner about the real number: Reveal at the one line that has
// to send it, and in the body for the same reason as Search.
func Verify(c core.IHTTPContext) error {
	customer, err := repository.New[Customer](c).FindOne("id = ?", c.Param("id"))
	if err != nil {
		return c.NewError(err, err)
	}
	r := core.Requester(c)
	req := r.R().SetBody(map[string]string{"id_card": customer.IDCard.Reveal()})
	if _, err := r.Send(req, http.MethodPost, c.ENV().String("partner_url")+"/verify"); err != nil {
		return c.NewError(err, core.New(http.StatusBadGateway, "VERIFY_FAILED", "the id card could not be verified"))
	}
	return c.NoContent(http.StatusNoContent)
}

// #endregion verify

// #region sentry

// SentryOptions adds the names the framework does not mask by itself. It matches
// parts of a key, so "phone" also covers contact_phone and phoneNumber.
func SentryOptions() core.SentryOptions {
	return core.SentryOptions{
		ScrubKeys: []string{"phone", "full_name", "fullname", "address", "birth", "account_no"},
	}
}

// NewApp is the wiring main uses.
func NewApp(env core.IENV) (*core.App, core.IError) {
	// besides DB_LOG_HIDE_VALUES=true, for a connection that must never show values
	// whatever the deployment forgot
	db, err := core.NewDatabase(env, core.WithDBLogValues(false))
	if err != nil {
		return nil, err
	}
	sentry, err := core.NewSentry(env, SentryOptions())
	if err != nil {
		return nil, err
	}
	return core.NewApp(env, core.WithSQL("default", db), core.WithSentry(sentry))
}

// #endregion sentry
