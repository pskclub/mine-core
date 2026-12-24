// Package onetimecode sends a six-digit code and accepts it once.
//
// Everything lives in the cache: when the cache is gone there is no code to
// compare with, so losing it refuses people instead of letting them guess.
package onetimecode

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

const (
	codeTTL    = 5 * time.Minute
	maxGuesses = 5 // per code
	sendWindow = 15 * time.Minute
	maxSends   = 3 // per address in sendWindow
)

var (
	// one answer for wrong, expired, used and never sent
	ErrCodeInvalid    = core.New(http.StatusBadRequest, "CODE_INVALID", "the code is wrong or has expired")
	ErrTooManyGuesses = core.New(http.StatusTooManyRequests, "CODE_LOCKED", "too many wrong codes, please ask for a new one")
	ErrTooManySends   = core.New(http.StatusTooManyRequests, "CODE_SEND_LIMIT", "too many codes sent, please try again later")
	ErrUnavailable    = core.New(http.StatusServiceUnavailable, "CODE_UNAVAILABLE", "codes cannot be sent right now")
)

// Sender delivers the code: ByMail below, or an SMS client of your own.
type Sender func(ctx core.IContext, to, code string) core.IError

func ByMail(ctx core.IContext, to, code string) core.IError {
	return core.Mailer(ctx).Send(core.EmailMessage{
		To:      []string{to},
		Subject: "Your verification code",
		Text:    fmt.Sprintf("Your code is %s. It works for %d minutes.", code, int(codeTTL.Minutes())),
	})
}

type Codes struct {
	secret string
	send   Sender
}

func New(secret string, send Sender) Codes { return Codes{secret: secret, send: send} }

// challenge is what the cache holds. ID ties the guess counter and the used
// mark to this code, so a new code starts clean without deleting anything.
type challenge struct {
	ID  string `json:"id"`
	MAC []byte `json:"mac"`
}

// mac is keyed: a plain hash of six digits is undone by trying a million.
func (s Codes) mac(id, to, code string) []byte {
	m := hmac.New(sha256.New, []byte(s.secret))
	fmt.Fprintf(m, "%s|%s|%s", id, to, code)
	return m.Sum(nil)
}

// #region send
func (s Codes) Send(ctx core.IContext, to string) core.IError {
	cache := ctx.Cache()
	if !cache.Enabled() {
		return ErrUnavailable // a disabled cache drops the code and counts nothing
	}
	sends, err := cache.Incr("otp:send:"+to, 1, sendWindow)
	if err != nil {
		return ctx.NewError(err, err)
	}
	if sends > maxSends {
		return ErrTooManySends
	}

	n, randErr := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if randErr != nil {
		return ctx.NewError(randErr, errmsgs.InternalServerError)
	}
	code := fmt.Sprintf("%06d", n.Int64())

	id := utils.NewUUID()
	if err := cache.Set("otp:code:"+to, challenge{ID: id, MAC: s.mac(id, to, code)}, codeTTL); err != nil {
		return ctx.NewError(err, err)
	}
	if err := s.send(ctx, to, code); err != nil {
		return ctx.NewError(err, err)
	}
	return nil
}

// #endregion send

// #region verify
func (s Codes) Verify(ctx core.IContext, to, code string) core.IError {
	cache := ctx.Cache()
	sent, err := core.GetJSON[challenge](cache, "otp:code:"+to)
	if errors.Is(err, core.ErrCacheMiss) {
		return ErrCodeInvalid
	}
	if err != nil {
		return ctx.NewError(err, err)
	}

	// counted before comparing: guesses sent at the same time each take one
	guesses, err := cache.Incr("otp:guess:"+sent.ID, 1, codeTTL)
	if err != nil {
		return ctx.NewError(err, err)
	}
	if guesses > maxGuesses {
		return ErrTooManyGuesses
	}
	if !hmac.Equal(sent.MAC, s.mac(sent.ID, to, code)) { // constant time
		return ErrCodeInvalid
	}

	// of two requests with the right code, one gets to set the mark
	first, err := cache.SetNX("otp:used:"+sent.ID, 1, codeTTL)
	if err != nil {
		return ctx.NewError(err, err)
	}
	if !first {
		return ErrCodeInvalid
	}
	return nil
}

// #endregion verify

type SendRequest struct {
	Email *string `json:"email"`
}

func (r *SendRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("email", r.Email).Trim().Lower().Required().Email()
	return v.Error()
}

type VerifyRequest struct {
	Email *string `json:"email"`
	Code  *string `json:"code"`
}

func (r *VerifyRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("email", r.Email).Trim().Lower().Required().Email()
	v.Str("code", r.Code).Trim().Required().Numeric().Length(6, 6)
	return v.Error()
}

// #region routes
func Mount(e *core.Server, codes Codes) {
	// Send is limited per address, this per caller: one machine cannot mail a
	// code to every address it can think of
	e.POST("/codes", func(c core.IHTTPContext) error {
		req := &SendRequest{}
		if err := c.BindWithValidate(req); err != nil {
			return err
		}
		if err := codes.Send(c, *req.Email); err != nil {
			return err
		}
		return c.JSON(http.StatusAccepted, map[string]any{"expires_in": int(codeTTL.Seconds())})
	}, core.RateLimit(e.App().Cache(), 20, time.Minute))

	e.POST("/codes/verify", func(c core.IHTTPContext) error {
		req := &VerifyRequest{}
		if err := c.BindWithValidate(req); err != nil {
			return err
		}
		if err := codes.Verify(c, *req.Email, *req.Code); err != nil {
			return err
		}
		return c.NoContent(http.StatusNoContent) // the address is proven: sign in, or mark it verified
	})
}

// #endregion routes
