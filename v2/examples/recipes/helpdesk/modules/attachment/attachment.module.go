// Package attachment owns the attachments table and the files behind it.
package attachment

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/middlewares"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/attachment/handler"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/attachment/service"
)

type (
	Tickets    = service.Tickets
	TicketsFor = service.TicketsFor
)

type Module struct{ tickets TicketsFor }

func New(tickets TicketsFor) *Module { return &Module{tickets: tickets} }

func (*Module) Name() string { return "attachment" }

func (m *Module) Routes(e *core.Server) {
	h := handler.New(m.tickets)

	e.POST("/tickets/:id/attachments", h.Upload, middlewares.AuthRequire(e), core.BodyLimit(handler.MaxUploadBytes))
	e.GET("/tickets/:id/attachments", h.List, middlewares.AuthRequire(e))
	e.GET("/tickets/:id/attachments/:attachment_id/link", h.Link, middlewares.AuthRequire(e))
}
