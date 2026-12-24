// Package notify mails people about what happened to their ticket. It has no
// table and no route: work reaches it as a job.
package notify

import (
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/notify/handler"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/notify/service"
)

type (
	Tickets     = service.Tickets
	TicketsFor  = service.TicketsFor
	Accounts    = service.Accounts
	AccountsFor = service.AccountsFor
)

type Module struct {
	tickets  TicketsFor
	accounts AccountsFor
}

func New(tickets TicketsFor, accounts AccountsFor) *Module {
	return &Module{tickets: tickets, accounts: accounts}
}

func (*Module) Name() string { return "notify" }

// Jobs runs in every role: an api process never executes this job, but it has to
// know it to trigger it.
func (m *Module) Jobs(reg *core.JobRegistry) core.IError {
	return core.RegisterJob(reg, core.JobDef{
		Name:        handler.JobReplyMail,
		Description: "mail the other party about a new reply",
		Timeout:     time.Minute,
		MaxAttempts: 5,
	}, handler.New(m.tickets, m.accounts).ReplyMail)
}
