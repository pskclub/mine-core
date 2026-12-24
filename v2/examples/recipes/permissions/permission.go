// Package permissions guards each route with a named permission and has a test
// that finds the route somebody forgot to guard.
package permissions

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v5"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
)

// #region names

// A route asks for a permission, never for a role: a new role is then one more
// line in grants, not an edit to every route it may use.
const (
	OrdersRead   = "orders.read"
	OrdersRefund = "orders.refund"
	StaffManage  = "staff.manage"
)

func grants(role string) []string {
	switch role {
	case "support":
		return []string{OrdersRead}
	case "finance":
		return []string{OrdersRead, OrdersRefund}
	case "owner":
		return []string{OrdersRead, OrdersRefund, StaffManage}
	}
	return nil // a role nobody knows may do nothing
}

// #endregion names

// ContextUser.Data holds strings only, so the permissions are kept as one list
// and read back through Can alone.
const dataPermissions = "permissions"

func withRoles(user *core.ContextUser, roles []string) *core.ContextUser {
	var perms []string
	for _, role := range roles {
		perms = append(perms, grants(role)...)
	}
	user.Data = map[string]string{dataPermissions: strings.Join(perms, ",")}
	return user
}

// Can reports whether the caller holds perm. Nobody signed in holds none.
func Can(user *core.ContextUser, perm string) bool {
	return user != nil && slices.Contains(strings.Split(user.Data[dataPermissions], ","), perm)
}

// #region guard

// SignedIn answers 401 to a request without a valid token. The Auth is the one
// registered on the App, so no module has to be handed it.
func SignedIn(e *core.Server) echo.MiddlewareFunc { return e.App().Auth().Middleware() }

// RequirePermission answers 401 to nobody and 403 to somebody who may not. It
// authenticates by itself, so a route has one guard to write and no order to
// get wrong.
func RequirePermission(e *core.Server, perm string) echo.MiddlewareFunc {
	return e.App().Auth().Require(func(_ *echo.Context, user *core.ContextUser) error {
		if !Can(user, perm) {
			return errmsgs.Forbidden.WithMessage("this action needs the permission " + perm)
		}
		return nil
	})
}

// #endregion guard

// #region in-token

// RolesInToken reads the roles the token was signed with. No query, and a role
// taken away still works until the token expires.
func RolesInToken(secret string) core.TokenVerifier {
	return core.JWTVerifier(secret, func(claims jwt.MapClaims) (*core.ContextUser, error) {
		user, err := subject(claims)
		if err != nil {
			return nil, err
		}
		// a JSON array decodes to []any: claims["roles"].([]string) never matches
		list, _ := claims["roles"].([]any)
		var roles []string
		for _, item := range list {
			if role, ok := item.(string); ok {
				roles = append(roles, role)
			}
		}
		return withRoles(user, roles), nil
	})
}

// #endregion in-token

type StaffRole struct {
	StaffID string `gorm:"column:staff_id;primaryKey"`
	Role    string `gorm:"column:role;primaryKey"`
}

func (StaffRole) TableName() string { return "staff_roles" }

// #region in-db

// RolesInDB uses the token for who and the table for what. One query per
// request, and a role change counts from the next one.
func RolesInDB(app *core.App, secret string) core.TokenVerifier {
	verify := core.JWTVerifier(secret, subject)
	return func(reqCtx context.Context, token string) (*core.ContextUser, error) {
		user, err := verify(reqCtx, token)
		if err != nil {
			return nil, err
		}
		ctx := app.NewContext(reqCtx, core.ModeHTTP)
		var roles []string
		if err := repository.New[StaffRole](ctx).Where("staff_id = ?", user.ID).Pluck("role", &roles); err != nil {
			return nil, ctx.NewError(err, err)
		}
		return withRoles(user, roles), nil
	}
}

// #endregion in-db

func subject(claims jwt.MapClaims) (*core.ContextUser, error) {
	id, _ := claims["sub"].(string)
	if id == "" {
		return nil, errmsgs.Unauthorized
	}
	return &core.ContextUser{ID: id}, nil
}

// #region routes
func Routes(e *core.Server) {
	e.GET("/healthz", ok)
	e.GET("/me", me, SignedIn(e))

	e.GET("/orders", ok, RequirePermission(e, OrdersRead))
	e.GET("/orders/:id", ok, RequirePermission(e, OrdersRead))
	e.POST("/orders/:id/refund", ok, RequirePermission(e, OrdersRefund))
	e.PUT("/staff/:id/roles", ok, RequirePermission(e, StaffManage))
}

// #endregion routes

// me tells the front end which buttons to show; the routes above still decide.
func me(c core.IHTTPContext) error {
	perms := strings.FieldsFunc(c.GetUser().Data[dataPermissions], func(r rune) bool { return r == ',' })
	return c.JSON(http.StatusOK, map[string]any{"id": c.GetUser().ID, "permissions": perms})
}

func ok(c core.IHTTPContext) error { return c.JSON(http.StatusOK, map[string]any{"ok": true}) }
