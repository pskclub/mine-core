package ticket

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/ticket/service"
)

// What the composition root may hand to other modules.
type ITicketService = service.ITicketService

func NewTicketService(ctx core.IContext, notify Notifier) ITicketService {
	return service.NewTicketService(ctx, notify)
}
