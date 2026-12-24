package service

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/models"
)

// #region deps
// Tickets is the one question this module asks about a ticket: may this caller
// see it. The answer, 404 included, belongs to the ticket module.
type Tickets interface {
	Find(caller *core.ContextUser, id string) (*models.Ticket, core.IError)
}

// TicketsFor is a factory and not a value: a service is bound to one request.
type TicketsFor func(ctx core.IContext) Tickets

// #endregion deps
