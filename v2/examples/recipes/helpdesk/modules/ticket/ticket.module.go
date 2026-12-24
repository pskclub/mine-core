// Package ticket owns the tickets and replies tables, and every decision about
// what may happen to a ticket.
package ticket

import (
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/ticket/service"
)

// #region module
// Notifier is what this module needs from outside, declared where it is used.
type Notifier = service.Notifier

type Module struct{ notify Notifier }

func New(notify Notifier) *Module { return &Module{notify: notify} }

func (*Module) Name() string { return "ticket" }

// #endregion module
