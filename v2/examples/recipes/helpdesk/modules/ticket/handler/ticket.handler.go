package handler

import (
	"net/http"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/consts"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/ticket/service"
	"github.com/pskclub/mine-core/v2/utils"
)

const maxPageSize = 100

type TicketHandler struct{ notify service.Notifier }

func New(notify service.Notifier) *TicketHandler { return &TicketHandler{notify: notify} }

// tickets builds the service for this request or this run: it carries the
// caller's deadline, trace and transaction, so it is never kept.
func (h *TicketHandler) tickets(ctx core.IContext) service.ITicketService {
	return service.NewTicketService(ctx, h.notify)
}

func (h *TicketHandler) Create(c core.IHTTPContext) error {
	input := &CreateRequest{}
	if err := c.BindWithValidate(input); err != nil {
		return err
	}
	payload, _ := utils.Copy[service.CreatePayload](input)

	ticket, err := h.tickets(c).Create(c.GetUser(), &payload)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, ticket)
}

func (h *TicketHandler) List(c core.IHTTPContext) error {
	input := &ListRequest{}
	if err := c.BindWithValidate(input); err != nil {
		return err
	}
	opts := c.GetPageOptionsWithAllowed("created_at", "last_activity_at")
	opts.Limit = min(opts.Limit, maxPageSize)

	page, err := h.tickets(c).List(c.GetUser(), utils.ToNonPointer(input.Status), opts)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, page)
}

func (h *TicketHandler) Find(c core.IHTTPContext) error {
	ticket, err := h.tickets(c).Find(c.GetUser(), c.Param("id"))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, ticket)
}

// #region reply
func (h *TicketHandler) Reply(c core.IHTTPContext) error {
	input := &ReplyRequest{}
	if err := c.BindWithValidate(input); err != nil {
		return err
	}
	reply, err := h.tickets(c).Reply(c.GetUser(), c.Param("id"), *input.Body)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, reply)
}

// #endregion reply

func (h *TicketHandler) ChangeStatus(c core.IHTTPContext) error {
	input := &StatusRequest{}
	if err := c.BindWithValidate(input); err != nil {
		return err
	}
	ticket, err := h.tickets(c).ChangeStatus(c.GetUser(), c.Param("id"), *input.Status)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, ticket)
}

func (h *TicketHandler) Close(c core.IHTTPContext) error {
	ticket, err := h.tickets(c).ChangeStatus(c.GetUser(), c.Param("id"), consts.TicketClosed)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, ticket)
}
