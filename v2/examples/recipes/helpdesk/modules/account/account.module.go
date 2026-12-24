// Package account owns the accounts table: registering, signing in, and who the
// caller is.
package account

import (
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/middlewares"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/account/handler"
)

type Module struct{}

func New() *Module { return &Module{} }

func (*Module) Name() string { return "account" }

func (*Module) Routes(e *core.Server) {
	h := &handler.AccountHandler{}
	// sign-in is what gets guessed at, so it is the route with a ceiling
	guesses := core.RateLimit(e.App().Cache(), 10, time.Minute)

	e.POST("/auth/register", h.Register, guesses)
	e.POST("/auth/login", h.Login, guesses)
	e.GET("/me", h.Me, middlewares.AuthRequire(e))
}
