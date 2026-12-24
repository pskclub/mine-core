package service

import (
	"strings"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/consts"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/emsgs"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/models"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/attachment/store"
)

// linkTTL is short because the link is the permission: whoever holds it can read
// the file.
const linkTTL = 5 * time.Minute

type IAttachmentService interface {
	Upload(caller *core.ContextUser, ticketID string, input *UploadPayload) (*models.Attachment, core.IError)
	List(caller *core.ContextUser, ticketID string) ([]models.Attachment, core.IError)
	Link(caller *core.ContextUser, ticketID, id string) (*Link, core.IError)
}

type attachmentService struct {
	ctx     core.IContext
	tickets Tickets
}

func NewAttachmentService(ctx core.IContext, tickets Tickets) IAttachmentService {
	return &attachmentService{ctx: ctx, tickets: tickets}
}

func (s *attachmentService) Upload(caller *core.ContextUser, ticketID string, input *UploadPayload) (*models.Attachment, core.IError) {
	ticket, err := s.tickets.Find(caller, ticketID)
	if err != nil {
		return nil, err
	}
	if ticket.Status == consts.TicketClosed {
		return nil, emsgs.TicketClosed
	}
	if !accepted(input.ContentType) {
		return nil, emsgs.FileUnsupported
	}

	attachment := &models.Attachment{
		BaseModel: models.NewBaseModel(),
		TicketID:  ticket.ID, AccountID: caller.ID,
		Name: input.Name, ContentType: input.ContentType, Size: input.Size,
	}
	// the key is ours, never the client's file name
	attachment.Key = "tickets/" + ticket.ID + "/" + attachment.ID

	// file first, row second: a file without a row is waste, a row without a file
	// is a download that fails in front of the user
	files := s.ctx.Storage()
	if err := files.Put(attachment.Key, input.Content, core.StoragePutOptions{ContentType: input.ContentType}); err != nil {
		return nil, s.ctx.NewError(err, err)
	}
	if err := store.Attachment(s.ctx).Create(attachment); err != nil {
		_ = files.Delete(attachment.Key)
		return nil, s.ctx.NewError(err, err)
	}
	s.ctx.Log().Info("attachment stored", "ticket_id", ticket.ID, "attachment_id", attachment.ID, "size", attachment.Size)

	return attachment, nil
}

func (s *attachmentService) List(caller *core.ContextUser, ticketID string) ([]models.Attachment, core.IError) {
	ticket, err := s.tickets.Find(caller, ticketID)
	if err != nil {
		return nil, err
	}
	items, err := store.Attachment(s.ctx).Where("ticket_id = ?", ticket.ID).Order("created_at, id").FindAll()
	if err != nil {
		return nil, s.ctx.NewError(err, err)
	}
	return items, nil
}

// #region link
func (s *attachmentService) Link(caller *core.ContextUser, ticketID, id string) (*Link, core.IError) {
	ticket, err := s.tickets.Find(caller, ticketID)
	if err != nil {
		return nil, err
	}
	// both ids: the caller may see this ticket, which says nothing about a file
	// that hangs on another one
	attachment, err := store.Attachment(s.ctx).FindOne("id = ? AND ticket_id = ?", id, ticket.ID)
	if err != nil {
		return nil, s.ctx.NewError(err, err)
	}
	url, err := s.ctx.Storage().PresignGet(attachment.Key, linkTTL, core.StoragePresignOptions{Attachment: attachment.Name})
	if err != nil {
		return nil, s.ctx.NewError(err, err)
	}
	return &Link{URL: url, ExpiresInSeconds: int(linkTTL.Seconds())}, nil
}

// #endregion link

func accepted(contentType string) bool {
	switch contentType {
	case "image/png", "image/jpeg", "application/pdf":
		return true
	}
	return strings.HasPrefix(contentType, "text/plain")
}
