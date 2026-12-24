package onetimecode

import (
	"net/http"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
)

const ann = "ann@example.com"

// inbox stands in for the mail server and keeps the last code.
type inbox struct{ code string }

func (i *inbox) take(_ core.IContext, _, code string) core.IError {
	i.code = code
	return nil
}

func (i *inbox) wrong() string {
	if i.code == "000000" {
		return "000001"
	}
	return "000000"
}

func newCodes(t *testing.T) (core.IContext, Codes, *inbox) {
	t.Helper()
	ctx := coretest.NewContext(t, coretest.WithAppOptions(core.WithCache("default", core.NewMemoryCache())))
	in := &inbox{}
	return ctx, New("a-secret-only-for-this-test", in.take), in
}

func TestVerify_acceptsACodeOnce(t *testing.T) {
	ctx, codes, in := newCodes(t)
	require.Nil(t, codes.Send(ctx, ann))
	require.Len(t, in.code, 6)

	var accepted atomic.Int32
	var wg sync.WaitGroup
	for range maxGuesses {
		wg.Go(func() {
			if codes.Verify(ctx, ann, in.code) == nil {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	assert.EqualValues(t, 1, accepted.Load())
}

// #region guesses
func TestVerify_theRightCodeIsRefusedAfterFiveWrongOnes(t *testing.T) {
	ctx, codes, in := newCodes(t)
	require.Nil(t, codes.Send(ctx, ann))

	for range maxGuesses {
		coretest.RequireCode(t, codes.Verify(ctx, ann, in.wrong()), "CODE_INVALID")
	}
	coretest.RequireCode(t, codes.Verify(ctx, ann, in.code), "CODE_LOCKED")

	require.Nil(t, codes.Send(ctx, ann)) // a new code has guesses of its own
	assert.Nil(t, codes.Verify(ctx, ann, in.code))
}

// #endregion guesses

func TestSend_isLimitedPerAddress(t *testing.T) {
	ctx, codes, _ := newCodes(t)
	for range maxSends {
		require.Nil(t, codes.Send(ctx, ann))
	}
	coretest.RequireCode(t, codes.Send(ctx, ann), "CODE_SEND_LIMIT")
	assert.Nil(t, codes.Send(ctx, "bob@example.com"))
}

func TestSend_replacesTheOldCodeAndExpires(t *testing.T) {
	ctx, codes, in := newCodes(t)
	require.Nil(t, codes.Send(ctx, ann))
	old := in.code
	for in.code == old { // one in a million
		require.Nil(t, codes.Send(ctx, ann))
	}
	coretest.RequireCode(t, codes.Verify(ctx, ann, old), "CODE_INVALID")

	ttl, err := ctx.Cache().TTL("otp:code:" + ann)
	require.Nil(t, err)
	assert.LessOrEqual(t, ttl, codeTTL)
	assert.Positive(t, ttl)

	require.Nil(t, ctx.Cache().Del("otp:code:"+ann)) // what expiry does
	coretest.RequireCode(t, codes.Verify(ctx, ann, in.code), "CODE_INVALID")
}

func TestSend_refusesWithoutACache(t *testing.T) {
	_, codes, _ := newCodes(t)
	ctx := coretest.NewContext(t)

	coretest.RequireCode(t, codes.Send(ctx, ann), "CODE_UNAVAILABLE")
	coretest.RequireCode(t, codes.Verify(ctx, ann, "123456"), "CODE_INVALID")
}

func TestRoutes_mailTheCode(t *testing.T) {
	mailer := core.NewMemoryMailer()
	srv := coretest.NewServer(t, coretest.WithAppOptions(
		core.WithCache("default", core.NewMemoryCache()), core.WithMailer(mailer)))
	Mount(srv.Server, New("a-secret-only-for-this-test", ByMail))

	sent := srv.Post("/codes", map[string]any{"email": " Ann@Example.com"}).RequireStatus(http.StatusAccepted)
	require.Len(t, core.SentMail(mailer), 1)
	code := core.SentMail(mailer)[0].Text[len("Your code is "):][:6]

	assert.NotContains(t, sent.String(), code)
	srv.Post("/codes/verify", map[string]any{"email": ann, "code": code}).RequireStatus(http.StatusNoContent)
	srv.Post("/codes/verify", map[string]any{"email": ann, "code": code}).RequireStatus(http.StatusBadRequest)
}
