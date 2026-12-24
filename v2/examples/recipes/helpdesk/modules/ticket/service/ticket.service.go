package service

import (
	"slices"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/consts"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/emsgs"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/models"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/ticket/store"
)

type ITicketService interface {
	Create(caller *core.ContextUser, input *CreatePayload) (*models.Ticket, core.IError)
	List(caller *core.ContextUser, status string, opts *core.PageOptions) (*core.Page[models.Ticket], core.IError)
	Find(caller *core.ContextUser, id string) (*models.Ticket, core.IError)
	Reply(caller *core.ContextUser, id, body string) (*models.Reply, core.IError)
	ChangeStatus(caller *core.ContextUser, id, to string) (*models.Ticket, core.IError)
	CloseIdle(idleSince time.Time) (int64, core.IError)
	ReplyWithTicket(replyID string) (*models.Reply, *models.Ticket, core.IError)
}

type ticketService struct {
	ctx    core.IContext
	notify Notifier
}

func NewTicketService(ctx core.IContext, notify Notifier) ITicketService {
	return &ticketService{ctx: ctx, notify: notify}
}

func (s *ticketService) Create(caller *core.ContextUser, input *CreatePayload) (*models.Ticket, core.IError) {
	ticket := &models.Ticket{
		BaseModel: models.NewBaseModel(),
		AccountID: caller.ID, Subject: input.Subject, Body: input.Body,
		Status: consts.TicketOpen, LastActivityAt: time.Now().UTC(),
	}
	if err := store.Ticket(s.ctx).Create(ticket); err != nil {
		return nil, s.ctx.NewError(err, err)
	}
	s.ctx.Log().Info("ticket created", "ticket_id", ticket.ID, "account_id", caller.ID)

	return ticket, nil
}

func (s *ticketService) List(caller *core.ContextUser, status string, opts *core.PageOptions) (*core.Page[models.Ticket], core.IError) {
	opts = opts.DefaultOrder("last_activity_at desc")
	// two tickets can share a timestamp; without a last word on the order, a row
	// can show up on two pages and another on none
	opts.OrderBy = append(opts.OrderBy, "id desc")

	page, err := store.Ticket(s.ctx).
		Scopes(store.VisibleTo(caller), store.WithStatus(status), store.SubjectContains(opts.Q)).
		Pagination(opts)
	if err != nil {
		return nil, s.ctx.NewError(err, err)
	}
	return page, nil
}

func (s *ticketService) Find(caller *core.ContextUser, id string) (*models.Ticket, core.IError) {
	ticket, err := store.Ticket(s.ctx).Scopes(store.VisibleTo(caller), store.WithReplies).FindOne("id = ?", id)
	if err != nil {
		return nil, s.ctx.NewError(err, err)
	}
	return ticket, nil
}

// #region reply
// Reply writes the reply, moves the ticket and queues the mail, or does none of
// the three.
func (s *ticketService) Reply(caller *core.ContextUser, id, body string) (*models.Reply, core.IError) {
	ticket, err := s.Find(caller, id)
	if err != nil {
		return nil, err
	}

	fromStaff := caller.Segment == consts.RoleStaff
	status := consts.TicketOpen // a customer's answer puts the ball back with staff
	if fromStaff {
		status = consts.TicketPending
	}
	reply := &models.Reply{
		BaseModel: models.NewBaseModel(),
		TicketID:  ticket.ID, AccountID: caller.ID, FromStaff: fromStaff, Body: body,
	}

	err = core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError {
		// the condition is in the UPDATE, not in an if above: the nightly job may
		// close the ticket between our read and this line
		moved, err := store.MoveUnlessClosed(ctx, ticket.ID, status)
		if err != nil {
			return ctx.NewError(err, err)
		}
		if !moved {
			return emsgs.TicketClosed
		}
		if err := store.Reply(ctx).Create(reply); err != nil {
			return ctx.NewError(err, err)
		}
		return s.notify.ReplyAdded(ctx, reply.ID)
	})
	if err != nil {
		return nil, err
	}
	s.ctx.Log().Info("reply added", "ticket_id", ticket.ID, "reply_id", reply.ID, "from_staff", fromStaff)

	return reply, nil
}

// #endregion reply

// #region transition
// transitions is the whole rule. A status with no entry is final.
var transitions = map[string][]string{
	consts.TicketOpen:     {consts.TicketPending, consts.TicketResolved, consts.TicketClosed},
	consts.TicketPending:  {consts.TicketOpen, consts.TicketResolved, consts.TicketClosed},
	consts.TicketResolved: {consts.TicketOpen, consts.TicketClosed},
}

func (s *ticketService) ChangeStatus(caller *core.ContextUser, id, to string) (*models.Ticket, core.IError) {
	ticket, err := s.Find(caller, id)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(transitions[ticket.Status], to) {
		return nil, emsgs.InvalidTransition.WithData(map[string]string{"from": ticket.Status, "to": to})
	}

	// the rule was checked against the status we read, so the write only lands
	// while that is still the status
	moved, err := store.MoveFrom(s.ctx, ticket.ID, ticket.Status, to)
	if err != nil {
		return nil, s.ctx.NewError(err, err)
	}
	if !moved {
		return nil, emsgs.TicketChanged
	}
	s.ctx.Log().Info("ticket status changed", "ticket_id", id, "from", ticket.Status, "to", to, "by", caller.ID)

	return s.Find(caller, id)
}

// #endregion transition

// CloseIdle leaves open tickets alone: those wait for us, and closing them would
// hide the ones nobody answered.
func (s *ticketService) CloseIdle(idleSince time.Time) (int64, core.IError) {
	n, err := store.CloseIdle(s.ctx, idleSince)
	if err != nil {
		return 0, s.ctx.NewError(err, err)
	}
	return n, nil
}

// ReplyWithTicket has no caller to check: it is for the service's own jobs and
// no route reaches it.
func (s *ticketService) ReplyWithTicket(replyID string) (*models.Reply, *models.Ticket, core.IError) {
	reply, err := store.Reply(s.ctx).FindOne("id = ?", replyID)
	if err != nil {
		return nil, nil, s.ctx.NewError(err, err)
	}
	ticket, err := store.Ticket(s.ctx).FindOne("id = ?", reply.TicketID)
	if err != nil {
		return nil, nil, s.ctx.NewError(err, err)
	}
	return reply, ticket, nil
}
