package handler

import (
	"io"
	"net/http"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/emsgs"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/attachment/service"
)

const MaxUploadBytes = 10 << 20

type AttachmentHandler struct{ tickets service.TicketsFor }

func New(tickets service.TicketsFor) *AttachmentHandler { return &AttachmentHandler{tickets: tickets} }

func (h *AttachmentHandler) attachments(ctx core.IContext) service.IAttachmentService {
	return service.NewAttachmentService(ctx, h.tickets(ctx))
}

func (h *AttachmentHandler) Upload(c core.IHTTPContext) error {
	file, err := c.FormFile("file")
	if err != nil {
		// the cause is kept: a body over the limit fails here too, and only the
		// cause lets BodyLimit answer 413 instead of this 400
		return emsgs.FileRequired.WithCause(err)
	}
	src, err := file.Open()
	if err != nil {
		return c.NewError(err, errmsgs.InternalServerError)
	}
	defer func() { _ = src.Close() }()

	// what the client says the file is proves nothing, the first bytes do
	head := make([]byte, 512)
	n, _ := io.ReadFull(src, head)
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return c.NewError(err, errmsgs.InternalServerError)
	}

	attachment, sErr := h.attachments(c).Upload(c.GetUser(), c.Param("id"), &service.UploadPayload{
		Name: file.Filename, ContentType: http.DetectContentType(head[:n]), Size: file.Size, Content: src,
	})
	if sErr != nil {
		return sErr
	}
	return c.JSON(http.StatusCreated, attachment)
}

func (h *AttachmentHandler) List(c core.IHTTPContext) error {
	items, err := h.attachments(c).List(c.GetUser(), c.Param("id"))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, map[string]any{"items": items})
}

func (h *AttachmentHandler) Link(c core.IHTTPContext) error {
	link, err := h.attachments(c).Link(c.GetUser(), c.Param("id"), c.Param("attachment_id"))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, link)
}
