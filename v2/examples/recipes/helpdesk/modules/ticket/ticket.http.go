package ticket

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/middlewares"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/ticket/handler"
)

// #region routes
func (m *Module) Routes(e *core.Server) {
	h := handler.New(m.notify)

	e.POST("/tickets", h.Create, middlewares.AuthRequire(e))
	e.GET("/tickets", h.List, middlewares.AuthRequire(e))
	e.GET("/tickets/:id", h.Find, middlewares.AuthRequire(e))
	e.POST("/tickets/:id/replies", h.Reply, middlewares.AuthRequire(e))
	e.POST("/tickets/:id/close", h.Close, middlewares.AuthRequire(e))
	e.PATCH("/tickets/:id/status", h.ChangeStatus, middlewares.AuthRequire(e), middlewares.StaffRequire(e))
}

// #endregion routes
