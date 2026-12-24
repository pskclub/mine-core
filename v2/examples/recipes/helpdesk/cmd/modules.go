package cmd

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/account"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/attachment"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/notify"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/ticket"
)

// #region modules
// Modules is the only place that knows every module and who gets whom. No module
// imports another; each one says what it needs as an interface of its own, and
// it is supplied here.
func Modules(runner *core.JobRunner) (*core.ModuleSet, core.IError) {
	notifier := notify.NewNotifier(runner)

	accounts := func(ctx core.IContext) notify.Accounts { return account.NewAccountService(ctx) }
	ticketsForMail := func(ctx core.IContext) notify.Tickets { return ticket.NewTicketService(ctx, notifier) }
	ticketsForFiles := func(ctx core.IContext) attachment.Tickets { return ticket.NewTicketService(ctx, notifier) }

	return core.NewModules(
		account.New(),
		ticket.New(notifier),
		attachment.New(ticketsForFiles),
		notify.New(ticketsForMail, accounts),
	)
}

// #endregion modules
