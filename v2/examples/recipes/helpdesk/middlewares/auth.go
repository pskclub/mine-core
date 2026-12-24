// Package middlewares is what a route picks up by name. It imports no module:
// every module's routes import it, so the cycle would close at once.
package middlewares

import (
	"github.com/labstack/echo/v5"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/consts"
)

// AuthRequire lets a request through only with a valid token. The Auth is the one
// cmd registered on the App, so two Apps in one test process never share it.
func AuthRequire(e *core.Server) echo.MiddlewareFunc {
	return e.App().Auth().Middleware()
}

// StaffRequire goes after AuthRequire: it reads the user that one resolved.
func StaffRequire(e *core.Server) echo.MiddlewareFunc {
	return e.App().Auth().RequireRole(consts.RoleStaff)
}
