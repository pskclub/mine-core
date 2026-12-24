package core

import (
	"net/http"

	"github.com/labstack/echo/v5"
)

// authKey is a type of its own so a name cannot meet a type Provide stored.
type authKey string

// RegisterAuth names an Auth on this App, "default" for the service's main one.
// Call it where the modules are assembled, before any route is registered.
//
//	app.RegisterAuth("default", core.NewAuth(core.HashedTokenVerifier(auth.FindCaller)))
//	app.RegisterAuth("admin", core.NewAuth(core.HashedTokenVerifier(staff.FindCaller)))
//
// Two names over two token tables are two locks: a customer's token is not in
// the staff table, so no forgotten role check can let it through.
func (a *App) RegisterAuth(name string, auth *Auth) {
	a.provided.Store(authKey(name), auth)
}

// Auth returns the Auth registered under name, "default" when called without
// one.
//
//	e.GET("/notes", c.List, app.Auth().Middleware())
//	e.GET("/admin/users", c.Users, app.Auth("admin").Middleware())
//
// Never nil. A name nobody registered is logged here, while routes are being
// registered, and gives an Auth that answers every request with a 500: a guard
// that is missing must not be a door that is open, Optional included.
func (a *App) Auth(name ...string) *Auth {
	key := defaultConn
	if len(name) > 0 && name[0] != "" {
		key = name[0]
	}
	stored, _ := a.provided.Load(authKey(key))
	if auth, ok := stored.(*Auth); ok && auth != nil {
		return auth
	}
	a.log.Error("auth is not configured",
		"auth", key, "hint", "call app.RegisterAuth before registering routes")
	return &Auth{lookup: bearerToken, refuse: errNotConfigured("auth \"" + key + "\"")}
}

// Require authenticates the request as Middleware does, then lets check decide.
// check gets the caller, never nil, and returns nil to go on or the error to
// answer with.
//
//	func RequireStaff(app *core.App) echo.MiddlewareFunc {
//	    return app.Auth("admin").Require(func(_ *echo.Context, u *core.ContextUser) error {
//	        if u.Segment != "staff" {
//	            return emsgs.StaffOnly
//	        }
//	        return nil
//	    })
//	}
//
// It authenticates by itself, so chaining it after Middleware looks the token up
// twice. That is on purpose: taking a caller somebody else attached would let a
// token accepted by one Auth pass the rule of another. RequireRole is the
// opposite, a bare check that must follow Middleware.
func (a *Auth) Require(check func(ec *echo.Context, user *ContextUser) error) echo.MiddlewareFunc {
	authenticate := a.Middleware()
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return authenticate(func(ec *echo.Context) error {
			user := ContextUserOf(ec)
			if user == nil {
				return errUnauthorized("authentication required")
			}
			if err := check(ec, user); err != nil {
				return err
			}
			return next(ec)
		})
	}
}

// NotConfigured is the middleware for a guard whose dependency was never
// provided. It logs once, now, and refuses every request with a 500.
//
//	lookup, ok := core.Resolve[PermissionLookup](app)
//	if !ok {
//	    return app.NotConfigured("permission lookup")
//	}
func (a *App) NotConfigured(what string) echo.MiddlewareFunc {
	a.log.Error("guard is not configured", "missing", what,
		"hint", "call core.Provide before registering routes")
	return refuseWith(errNotConfigured(what))
}

func refuseWith(err IError) echo.MiddlewareFunc {
	return func(echo.HandlerFunc) echo.HandlerFunc {
		return func(*echo.Context) error { return err }
	}
}

func errNotConfigured(what string) IError {
	return Newf(http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "%s is not configured", what)
}
