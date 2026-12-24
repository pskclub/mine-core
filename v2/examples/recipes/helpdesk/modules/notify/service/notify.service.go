package service

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/models"
)

type Tickets interface {
	ReplyWithTicket(replyID string) (*models.Reply, *models.Ticket, core.IError)
}

type Accounts interface {
	Find(id string) (*models.Account, core.IError)
}

type (
	TicketsFor  func(ctx core.IContext) Tickets
	AccountsFor func(ctx core.IContext) Accounts
)

type INotifyService interface {
	ReplyMail(replyID string) core.IError
}

type notifyService struct {
	ctx      core.IContext
	tickets  Tickets
	accounts Accounts
}

func NewNotifyService(ctx core.IContext, tickets Tickets, accounts Accounts) INotifyService {
	return &notifyService{ctx: ctx, tickets: tickets, accounts: accounts}
}

// #region mail
// ReplyMail tells the owner when staff answered, and the support inbox when the
// customer did. The mail carries a link and not the text of the reply: a mailbox
// is read on more screens than the ticket is.
func (s *notifyService) ReplyMail(replyID string) core.IError {
	reply, ticket, err := s.tickets.ReplyWithTicket(replyID)
	if err != nil {
		return err
	}

	to := s.ctx.ENV().String("support_email")
	if reply.FromStaff {
		owner, err := s.accounts.Find(ticket.AccountID)
		if err != nil {
			return err
		}
		to = owner.Email
	}

	link := s.ctx.ENV().String("public_url") + "/tickets/" + ticket.ID
	if err := core.Mailer(s.ctx).Send(core.EmailMessage{
		To:      []string{to},
		Subject: "มีข้อความใหม่: " + ticket.Subject,
		Text:    "มีข้อความใหม่ใน ticket ของคุณ เปิดอ่านได้ที่\n" + link + "\n",
	}); err != nil {
		return err
	}
	s.ctx.Log().Info("reply mail sent", "ticket_id", ticket.ID, "reply_id", reply.ID, "to_owner", reply.FromStaff)

	return nil
}

// #endregion mail
