package handler

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/consts"
	"github.com/pskclub/mine-core/v2/valid"
)

const maxBody = 10_000

var statuses = []string{consts.TicketOpen, consts.TicketPending, consts.TicketResolved, consts.TicketClosed}

type CreateRequest struct {
	Subject *string `json:"subject"`
	Body    *string `json:"body"`
}

func (r *CreateRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("subject", r.Subject).Trim().Required().Max(150)
	v.Str("body", r.Body).Trim().Required().Max(maxBody)

	return v.Error()
}

type ListRequest struct {
	Status *string `query:"status"`
}

func (r *ListRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("status", r.Status).In(statuses...)

	return v.Error()
}

type ReplyRequest struct {
	Body *string `json:"body"`
}

func (r *ReplyRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("body", r.Body).Trim().Required().Max(maxBody)

	return v.Error()
}

type StatusRequest struct {
	Status *string `json:"status"`
}

func (r *StatusRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("status", r.Status).Required().In(statuses...)

	return v.Error()
}
