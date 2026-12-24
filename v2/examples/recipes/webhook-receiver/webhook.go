// Package webhookreceiver takes events another system pushes to us: verified,
// answered at once, and applied exactly once however often they are delivered.
package webhookreceiver

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

const (
	headerTimestamp = "X-Webhook-Timestamp"
	headerSignature = "X-Webhook-Signature"
	tolerance       = 5 * time.Minute
	processJob      = "webhook.process"
)

var (
	// one answer for every failed check: a caller probing us learns nothing
	ErrSignature      = core.New(http.StatusUnauthorized, "WEBHOOK_SIGNATURE_INVALID", "the signature is not valid")
	ErrPayload        = core.New(http.StatusBadRequest, "WEBHOOK_PAYLOAD_INVALID", "the body must be a JSON event with an id")
	ErrInvoiceMissing = core.New(http.StatusNotFound, "INVOICE_NOT_FOUND", "the event names an invoice we do not have")
)

// Event is one delivery, kept as it came. The sender's event id is the primary
// key: the database, not a lookup, is what refuses the second copy.
type Event struct {
	ID          string     `gorm:"column:id;primaryKey"`
	Type        string     `gorm:"column:type"`
	Payload     string     `gorm:"column:payload;type:text"`
	ReceivedAt  time.Time  `gorm:"column:received_at"`
	ProcessedAt *time.Time `gorm:"column:processed_at;index"`
}

func (Event) TableName() string { return "webhook_events" }

type Invoice struct {
	ID     string `gorm:"column:id;primaryKey"`
	Status string `gorm:"column:status"`
}

func (Invoice) TableName() string { return "invoices" }

type Receiver struct {
	Secrets []string // more than one while a secret is being rotated
	Runner  *core.JobRunner
}

func (h *Receiver) Mount(srv *core.Server) {
	srv.POST("/webhooks/billing", h.Receive, core.BodyLimit(256<<10))
}

// #region receive
// Receive verifies, records and queues. Nothing here waits for the real work.
func (h *Receiver) Receive(c core.IHTTPContext) error {
	// the raw bytes: JSON decoded and encoded again is not what was signed
	body, err := io.ReadAll(c.Request().Body)
	if err != nil {
		return c.NewError(err, errmsgs.BadRequest)
	}
	header := c.Request().Header
	if !verify(h.Secrets, header.Get(headerTimestamp), header.Get(headerSignature), body, time.Now()) {
		return c.NewError(nil, ErrSignature)
	}

	var in struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.ID == "" {
		return c.NewError(err, ErrPayload)
	}

	// one transaction: no event without its job, no job for an event rolled back.
	// A copy we already had is a 200 like the first: anything but 2xx makes the
	// sender send it again
	ierr := core.DBTransaction(c, func(ctx core.IContext) core.IError {
		event := &Event{ID: in.ID, Type: in.Type, Payload: string(body), ReceivedAt: time.Now()}
		created, err := repository.New[Event](ctx).CreateIfNotExists(event, "id")
		if err != nil || !created {
			return err
		}
		_, err = h.Runner.Trigger(ctx, processJob, &ProcessParams{EventID: &in.ID},
			core.TriggerOptions{Trigger: core.TriggerEvent})
		return err
	})
	if ierr != nil {
		return c.NewError(ierr, ierr) // not recorded, so let the sender retry
	}
	return c.NoContent(http.StatusOK)
}

// #endregion receive

// #region verify
// verify checks HMAC-SHA256(secret, timestamp + "." + body). The timestamp is
// part of what is signed, or an old request could be replayed with a new one.
func verify(secrets []string, timestamp, signature string, body []byte, now time.Time) bool {
	sent, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || now.Sub(time.Unix(sent, 0)).Abs() > tolerance {
		return false
	}
	got, err := hex.DecodeString(signature)
	if err != nil {
		return false
	}
	ok := false
	for _, secret := range secrets {
		if secret == "" {
			continue // an unset variable is a key everybody knows
		}
		if hmac.Equal(got, sign(secret, timestamp, body)) { // constant time, unlike ==
			ok = true
		}
	}
	return ok
}

func sign(secret, timestamp string, body []byte) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	return mac.Sum(nil)
}

// #endregion verify

// #region process
type ProcessParams struct {
	EventID *string `json:"event_id"`
}

func (p *ProcessParams) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("event_id", p.EventID).Required()
	return v.Error()
}

func RegisterJobs(reg *core.JobRegistry) core.IError {
	return core.RegisterJob(reg, core.JobDef{Name: processJob, MaxAttempts: 5}, Process)
}

// Process applies an event. A job can run twice as well, so the claim on
// processed_at and the change itself commit together, or both roll back and
// leave the event for the retry.
func Process(c core.ICronjobContext, p ProcessParams) error {
	return core.DBTransaction(c, func(ctx core.IContext) core.IError {
		claimed, err := repository.New[Event](ctx).Where("id = ? AND processed_at IS NULL", *p.EventID).
			Affected().Update("processed_at", utils.NowPtr())
		if err != nil {
			return err
		}
		if claimed == 0 {
			return nil // applied by an earlier run
		}
		event, err := repository.New[Event](ctx).FindOne("id = ?", *p.EventID)
		if err != nil {
			return err
		}
		return apply(ctx, event)
	})
}

func apply(ctx core.IContext, event *Event) core.IError {
	if event.Type != "invoice.paid" {
		return nil // senders add event types without asking
	}
	var in struct {
		Data struct {
			InvoiceID string `json:"invoice_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(event.Payload), &in); err != nil {
		return core.WrapAs(err, ErrPayload, "decode webhook event")
	}
	n, err := repository.New[Invoice](ctx).Where("id = ?", in.Data.InvoiceID).Affected().Update("status", "paid")
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrInvoiceMissing // the event can beat our own commit: retrying is right
	}
	return nil
}

// #endregion process
