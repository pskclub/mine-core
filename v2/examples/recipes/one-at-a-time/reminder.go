// Package oneatatime keeps two copies of the same work from running together,
// and makes it harmless when they do anyway.
package oneatatime

import (
	"context"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
)

const JobName = "invoices.remind-overdue"

type Invoice struct {
	ID         string     `json:"id" gorm:"column:id;type:uuid;primaryKey"`
	Email      string     `json:"email" gorm:"column:email"`
	DueAt      time.Time  `json:"due_at" gorm:"column:due_at;index"`
	RemindedAt *time.Time `json:"reminded_at" gorm:"column:reminded_at"`
}

func (Invoice) TableName() string { return "invoices" }

// #region limit
func Definition() core.JobDef {
	return core.JobDef{
		Name:     JobName,
		Schedule: core.Every(5 * time.Minute),
		Timeout:  30 * time.Minute,
		// Skip does nothing without a limit to run into
		MaxConcurrent: 1,
		Concurrency:   core.ConcurrencySkip,
	}
}

// NewRunner counts MaxConcurrent in redis, across every pod. The default limiter
// counts inside one process, where 1 means "one per pod".
func NewRunner(app *core.App, reg *core.JobRegistry, opts ...core.JobRunnerOption) (*core.JobRunner, core.IError) {
	limiter, err := core.NewRedisLimiter(app)
	if err != nil {
		if !app.ENV().IsDev() && !app.ENV().IsTest() {
			return nil, err // better not to start than to quietly run once per pod
		}
		app.Log().Warn("job limits are counted in this process only", "err", err)
		limiter = core.NewInProcessLimiter()
	}
	opts = append([]core.JobRunnerOption{core.WithJobLimiter(limiter)}, opts...)
	return core.NewJobRunner(app, reg, opts...), nil
}

// #endregion limit

// #region claim
// RemindOverdue is right even when two copies run at once: each invoice is claimed
// with an UPDATE that only one of them can win.
func RemindOverdue(ctx core.IContext, now time.Time) (int, core.IError) {
	overdue, err := repository.New[Invoice](ctx).
		Where("due_at < ? AND reminded_at IS NULL", now).Order("due_at").Limit(500).FindAll()
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, inv := range overdue {
		if err := ctx.Err(); err != nil { // same signal as c.IsStopping()
			return sent, core.Wrap(err, "remind overdue: stopped")
		}
		claimed, err := repository.New[Invoice](ctx).Where("id = ? AND reminded_at IS NULL", inv.ID).
			Affected().Update("reminded_at", now)
		if err != nil {
			return sent, ctx.NewError(err, err)
		}
		if claimed == 0 {
			continue // the other copy has it
		}
		if err := core.Mailer(ctx).Send(core.EmailMessage{
			To: []string{inv.Email}, Subject: "Invoice overdue", Text: "Please pay invoice " + inv.ID,
		}); err != nil {
			// not sent: hand the claim back so the next run tries again
			release := repository.New[Invoice](ctx).WithContext(context.WithoutCancel(ctx))
			_ = release.Where("id = ?", inv.ID).Update("reminded_at", nil)
			return sent, err
		}
		sent++
	}
	return sent, nil
}

// #endregion claim

// #region lock
// UploadFiles guards something that has no lock of its own, a partner's shared
// folder, against other jobs and other services. One lease has to cover one file;
// Extend covers the rest.
func UploadFiles(ctx core.IContext, lease time.Duration, files []string, upload func(name string) core.IError) core.IError {
	// WithoutCancel: a cancelled run must still be able to give the lock back
	cache := ctx.Cache().WithContext(context.WithoutCancel(ctx))
	lock, err := cache.Lock("partner-folder", lease)
	if err != nil {
		return err // 409 LOCK_NOT_ACQUIRED: somebody else is in there
	}
	defer func() { _ = lock.Unlock() }()

	for _, name := range files {
		if err := ctx.Err(); err != nil {
			return core.Wrap(err, "upload files: stopped")
		}
		if err := lock.Extend(lease); err != nil {
			return err // LOCK_LOST: the lease ran out and another holder may be working. Stop here.
		}
		if err := upload(name); err != nil {
			return err
		}
	}
	return nil
}

// #endregion lock
