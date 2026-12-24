package handler

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/notify/service"
	"github.com/pskclub/mine-core/v2/valid"
)

const JobReplyMail = "notify.reply-mail"

// ReplyMailParams holds an id and nothing else: params are stored in the runs
// table, where the text of a ticket has no business being.
type ReplyMailParams struct {
	ReplyID *string `json:"reply_id"`
}

func (p *ReplyMailParams) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("reply_id", p.ReplyID).Required().UUID()

	return v.Error()
}

type NotifyHandler struct {
	tickets  service.TicketsFor
	accounts service.AccountsFor
}

func New(tickets service.TicketsFor, accounts service.AccountsFor) *NotifyHandler {
	return &NotifyHandler{tickets: tickets, accounts: accounts}
}

func (h *NotifyHandler) ReplyMail(c core.ICronjobContext, params ReplyMailParams) error {
	return service.NewNotifyService(c, h.tickets(c), h.accounts(c)).ReplyMail(*params.ReplyID)
}
