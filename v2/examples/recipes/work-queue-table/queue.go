// Package workqueuetable uses a table as a work queue that several workers, in
// several pods, drain together.
package workqueuetable

import (
	"context"
	"errors"
	"sync"
	"time"

	"gorm.io/gorm/clause"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
)

const (
	stateWaiting = "waiting"
	stateParked  = "parked" // gave up: a person has to look

	maxAttempts = 5
	// lease is how long a claimed row stays invisible. workTimeout is shorter, so
	// a worker always gives up before another one may take its row.
	lease       = 5 * time.Minute
	workTimeout = 4 * time.Minute
)

// backoff doubles from 30s up to an hour.
var backoff = core.ExponentialBackoff(30*time.Second, time.Hour)

var errNeverReported = errors.New("every attempt ended with its worker, none reported a result")

// #region model

// InvoicePDF is one invoice whose PDF has to be rendered. The invoice id is the
// key, so asking twice leaves one row.
type InvoicePDF struct {
	InvoiceID string `gorm:"primaryKey"`
	State     string `gorm:"index:idx_invoice_pdfs_due,priority:1"`
	Priority  int    `gorm:"index:idx_invoice_pdfs_due,priority:2,sort:desc"`
	// RunAfter does three jobs: when a new row is due, when a failed one is
	// tried again, and when a claimed one is free again if its worker dies.
	RunAfter time.Time `gorm:"index:idx_invoice_pdfs_due,priority:3"`
	Attempts int
	// ClaimID changes on every claim, so a worker can tell its own claim from a
	// later one of the same row.
	ClaimID   string
	LastError string
}

func (InvoicePDF) TableName() string { return "invoice_pdfs" }

// #endregion model

// #region claim

// Enqueue asks for an invoice's PDF. Called inside a DBTransaction it commits
// with the invoice. A row that is already there starts over: that is how a
// parked one is retried, and how a change made while a worker holds the row is
// not lost, because the worker no longer owns it when it finishes.
func Enqueue(ctx core.IContext, invoiceID string, priority int) core.IError {
	// UpdateAll and not Upsert, which names its columns: starting over means every
	// one, and a column added later and not named would survive the reset
	return repository.New[InvoicePDF](ctx).
		Clauses(clause.OnConflict{UpdateAll: true}).
		Create(&InvoicePDF{InvoiceID: invoiceID, State: stateWaiting, Priority: priority, RunAfter: time.Now()})
}

// Claim takes the most urgent row that is due, or nil when there is none.
//
// FOR UPDATE SKIP LOCKED is what lets workers claim side by side on postgres:
// each one passes over the rows another is claiming instead of waiting for them.
// GORM leaves the clause out on sqlite, which has a single writer anyway.
func Claim(ctx core.IContext) (*InvoicePDF, core.IError) {
	var claimed *InvoicePDF
	err := core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		now := time.Now()
		due, err := repository.New[InvoicePDF](ctx).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("state = ? AND run_after <= ?", stateWaiting, now).
			Order("priority DESC, run_after").Limit(1).FindAll()
		if err != nil {
			return ctx.NewError(err, err)
		}
		if len(due) == 0 {
			return nil
		}
		row := due[0]
		// Counted here and not on failure: work that kills its process never
		// reports one, and would otherwise be handed out for ever.
		row.Attempts++
		row.ClaimID, row.RunAfter = utils.NewUUID(), now.Add(lease)
		if err := repository.New[InvoicePDF](ctx).Where("invoice_id = ?", row.InvoiceID).Updates(&row); err != nil {
			return ctx.NewError(err, err)
		}
		claimed = &row
		return nil
	})
	return claimed, err
}

// #endregion claim

// #region settle

// settle writes the outcome, only while the row is still this claim's. It
// detaches from the run's cancellation, or a row finished during a shutdown
// would stay claimed until its lease ran out.
func settle(ctx core.IContext, row *InvoicePDF, cause error) core.IError {
	base, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	mine := repository.New[InvoicePDF](ctx.WithContext(base)).
		Where("invoice_id = ? AND claim_id = ?", row.InvoiceID, row.ClaimID)

	var err core.IError
	switch {
	case cause == nil:
		err = mine.Delete()
	case ctx.Err() != nil: // told to stop, which is not a failed attempt
		err = mine.Updates(map[string]any{"attempts": row.Attempts - 1, "claim_id": "", "run_after": time.Now()})
	case row.Attempts >= maxAttempts:
		err = mine.Updates(map[string]any{"state": stateParked, "claim_id": "", "last_error": cause.Error()})
	default:
		err = mine.Updates(map[string]any{"claim_id": "", "last_error": cause.Error(),
			"run_after": time.Now().Add(backoff(row.Attempts + 1))})
	}
	if err != nil {
		return ctx.NewError(err, err)
	}
	return nil
}

// #endregion settle

// #region drain

func DrainDef() core.JobDef {
	return core.JobDef{
		Name:          "invoice.render-pdfs",
		Schedule:      core.Every(10 * time.Second),
		Timeout:       time.Hour, // a backlog takes a while; the rows survive it anyway
		MaxConcurrent: 1,
		Concurrency:   core.ConcurrencySkip,
	}
}

// Drain is the job: it empties the queue with several workers and returns when
// nothing is due. Run it on a short schedule, in as many pods as needed.
func Drain(workers int, render func(ctx core.IContext, invoiceID string) error) core.JobFunc {
	return func(c core.ICronjobContext) error {
		errs := make([]error, workers)
		var wg sync.WaitGroup
		for i := range workers {
			wg.Go(func() {
				defer core.Recover(&errs[i])
				if err := work(c, render); err != nil {
					errs[i] = err
				}
			})
		}
		wg.Wait()
		return errors.Join(append(errs, c.Err())...)
	}
}

func work(c core.ICronjobContext, render func(core.IContext, string) error) core.IError {
	for !c.IsStopping() {
		row, err := Claim(c)
		if err != nil || row == nil {
			return err
		}
		if err := settle(c, row, attempt(c, row, render)); err != nil {
			return err
		}
	}
	return nil
}

func attempt(c core.IContext, row *InvoicePDF, render func(core.IContext, string) error) (err error) {
	if row.Attempts > maxAttempts {
		return errNeverReported
	}
	defer core.Recover(&err) // one bad invoice must not take the other workers down
	ctx, cancel := context.WithTimeout(c, workTimeout)
	defer cancel()
	return render(c.WithContext(ctx), row.InvoiceID)
}

// #endregion drain
