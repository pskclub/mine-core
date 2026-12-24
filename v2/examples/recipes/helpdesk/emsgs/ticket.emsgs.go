package emsgs

import (
	"net/http"

	core "github.com/pskclub/mine-core/v2"
)

// Errors of the ticket module.
var (
	TicketClosed      = core.New(http.StatusConflict, "TICKET_CLOSED", "the ticket is closed")
	InvalidTransition = core.New(http.StatusConflict, "INVALID_TRANSITION", "the ticket cannot move to this status")
	// TicketChanged is a lost race, not a broken rule: reading the ticket again
	// and retrying is the right thing for a client to do.
	TicketChanged = core.New(http.StatusConflict, "TICKET_CHANGED", "the ticket was changed by someone else, reload and try again")
)
