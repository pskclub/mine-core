// Package exportinbackground turns an export that takes minutes into a job: the
// request answers at once with an id, and the file waits in object storage.
package exportinbackground

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/labstack/echo/v5"
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/valid"
	"gorm.io/gorm"
)

const (
	JobName = "orders.export"
	linkTTL = 15 * time.Minute
)

var ErrExportNotFound = core.New(http.StatusNotFound, "EXPORT_NOT_FOUND", "export is not found")

type Order struct {
	ID          string    `json:"id" gorm:"column:id;type:uuid;primaryKey" csv:"order_id"`
	Customer    string    `json:"customer" gorm:"column:customer" csv:"customer"`
	TotalSatang int64     `json:"total_satang" gorm:"column:total_satang" csv:"total_satang"`
	PlacedAt    time.Time `json:"placed_at" gorm:"column:placed_at;index" csv:"placed_at"`
}

func (Order) TableName() string { return "orders" }

// ExportParams is stored with the run. The owner is filled in by the server.
type ExportParams struct {
	OwnerID string    `json:"owner_id"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
}

// fileKey names the file after its run, so a retry writes over its own attempt.
func fileKey(owner, runID string) string { return "exports/" + owner + "/" + runID + ".csv" }

// #region job
func Register(reg *core.JobRegistry) core.IError {
	return core.RegisterJob(reg, core.JobDef{
		Name:          JobName,
		Timeout:       30 * time.Minute,
		MaxAttempts:   2,
		MaxConcurrent: 2, // the rest wait in the queue instead of loading the database together
	}, exportOrders)
}

func exportOrders(c core.ICronjobContext, p ExportParams) error {
	// a temporary file, so memory stays at one batch however long the export is
	file, ferr := os.CreateTemp("", "export-*.csv")
	if ferr != nil {
		return ferr
	}
	defer func() { _ = file.Close(); _ = os.Remove(file.Name()) }()

	csv, err := core.NewCSVWriter[Order](file, core.CSVOptions{BOM: true}) // the BOM is for Thai text in Excel
	if err != nil {
		return err
	}
	orders := repository.New[Order](c).Where("placed_at >= ? AND placed_at < ?", p.From.UTC(), p.To.UTC())
	total, err := orders.Count()
	if err != nil {
		return err
	}

	var written int64
	var batch []Order
	if err := orders.FindInBatches(&batch, 1000, func(*gorm.DB, int) error {
		if c.IsStopping() {
			return c.Err()
		}
		if err := csv.Write(batch...); err != nil {
			return err
		}
		written += int64(len(batch))
		c.Progress(int(min(written*90/max(total, 1), 90)), fmt.Sprintf("%d/%d", written, total))
		return nil
	}); err != nil {
		return err
	}
	if err := csv.Flush(); err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}

	if err := c.Storage().Put(fileKey(p.OwnerID, c.RunID()), file,
		core.StoragePutOptions{ContentType: "text/csv; charset=utf-8"}); err != nil {
		return err
	}
	c.Progress(100, fmt.Sprintf("%d rows", written))
	return nil
}

// #endregion job

// #region start
type handler struct{ runner *core.JobRunner }

func Mount(e *core.Server, auth echo.MiddlewareFunc, runner *core.JobRunner) {
	h := handler{runner: runner}
	g := e.Group("/exports", auth)
	g.POST("", h.start)
	g.GET("/:id", h.status)
	g.DELETE("/:id", h.cancel)
}

type StartRequest struct {
	From *time.Time `json:"from"`
	To   *time.Time `json:"to"`
}

func (r *StartRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Time("from", r.From).Required()
	to := v.Time("to", r.To).Required()
	if r.From != nil {
		to.After(*r.From)
	}
	return v.Error()
}

func (h handler) start(c core.IHTTPContext) error {
	input := &StartRequest{}
	if err := c.BindWithValidate(input); err != nil {
		return err
	}
	owner := c.GetUser().ID
	run, err := h.runner.Trigger(c, JobName, ExportParams{OwnerID: owner, From: *input.From, To: *input.To},
		core.TriggerOptions{
			By: owner,
			// a second click joins the run in progress. The owner is part of the key:
			// without it the second person would be handed the first one's run
			IdemKey: fmt.Sprintf("%s:%s:%d-%d", JobName, owner, input.From.Unix(), input.To.Unix()),
		})
	if err != nil {
		return err
	}
	return c.JSON(http.StatusAccepted, ExportView{ID: run.ID, Status: run.Status})
}

// #endregion start

// #region status
// ExportView is what the owner sees. The run itself stays inside: it carries the
// parameters, the stack trace and the last log lines.
type ExportView struct {
	ID          string         `json:"id"`
	Status      core.RunStatus `json:"status"`
	Progress    int            `json:"progress"`
	Message     string         `json:"message,omitempty"`
	DownloadURL string         `json:"download_url,omitempty"`
}

// ownRun answers 404 for a run of another person or of another job.
func (h handler) ownRun(c core.IHTTPContext) (*core.JobRun, core.IError) {
	run, err := h.runner.Run(c, c.Param("id"))
	if err != nil && !errmsgs.IsNotFoundError(err) {
		return nil, err
	}
	if err != nil || run.JobName != JobName || run.TriggeredBy != c.GetUser().ID {
		return nil, ErrExportNotFound
	}
	return run, nil
}

func (h handler) status(c core.IHTTPContext) error {
	run, err := h.ownRun(c)
	if err != nil {
		return err
	}
	view := ExportView{ID: run.ID, Status: run.Status, Progress: run.Progress, Message: run.ProgressMessage}
	if run.Status == core.RunSucceeded {
		// signed on every call, so the link never outlives the check above by more than linkTTL
		url, err := c.Storage().PresignGet(fileKey(run.TriggeredBy, run.ID), linkTTL,
			core.StoragePresignOptions{Attachment: "orders.csv"})
		if err != nil {
			return err
		}
		view.DownloadURL = url
	}
	return c.JSON(http.StatusOK, view)
}

func (h handler) cancel(c core.IHTTPContext) error {
	run, err := h.ownRun(c)
	if err != nil {
		return err
	}
	if err := h.runner.Cancel(c, run.ID, c.GetUser().ID, "canceled by its owner"); err != nil {
		return err // 409 when it has already finished
	}
	return c.NoContent(http.StatusAccepted) // the job stops at its next check, not right now
}

// #endregion status
