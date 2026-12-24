package cheatsheet

import (
	"errors"
	"net/http"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/valid"
)

// #region transaction
// Everything called with the inner ctx is in the transaction, however deep.
func Transfer(ctx core.IContext, from, to string) core.IError {
	return core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		if err := repository.New[Article](ctx).Where("author_id = ?", from).
			Updates(map[string]any{"author_id": to}); err != nil {
			return ctx.NewError(err, err) // any error rolls everything back
		}
		// runs only if the outermost transaction really commits
		core.AfterDBCommit(ctx, func(ctx core.IContext) {
			if err := core.Mailer(ctx).Send(core.EmailMessage{
				To: []string{to + "@example.com"}, Subject: "Articles moved to you", Text: "…",
			}); err != nil {
				ctx.Log().Warn("transfer mail not sent", "to", to, "error", err)
			}
		})
		return nil
	})
}

// #endregion transaction

// #region requester
type Rate struct {
	Code  string  `json:"code"`
	Value float64 `json:"value"`
}

var (
	ErrRateNotFound    = core.New(http.StatusNotFound, "RATE_NOT_FOUND", "no rate for this currency")
	ErrRateUnavailable = core.New(http.StatusBadGateway, "RATE_UNAVAILABLE", "the rate service is unavailable")
)

// GetRate calls another API and maps its failures to ours.
func GetRate(ctx core.IContext, baseURL, code string) (Rate, core.IError) {
	rate, hit := core.GetJSON[Rate](ctx.Cache(), "rate:"+code)
	if hit == nil {
		return rate, nil
	}
	client := core.Requester(ctx) // bound to ctx: its deadline and request id travel along
	_, err := client.Send(client.R().SetPathParam("code", code).SetResult(&rate), http.MethodGet, baseURL+"/rates/{code}")
	switch {
	case err != nil && err.GetStatus() == http.StatusNotFound:
		return Rate{}, ErrRateNotFound
	case err != nil:
		return Rate{}, ctx.NewError(err, ErrRateUnavailable) // the cause goes to the log and Sentry
	}
	if err := core.SetJSON(ctx.Cache(), "rate:"+code, rate, 10*time.Minute); err != nil {
		ctx.Log().Warn("rate not cached", "error", err)
	}
	return rate, nil
}

// #endregion requester

// #region job
var bangkok = time.FixedZone("ICT", 7*60*60)

type PurgeParams struct {
	Before *string `json:"before"` // empty on a scheduled run: never Required()
}

func (p *PurgeParams) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("before", p.Before).Date()
	return v.Error()
}

func RegisterJobs(reg *core.JobRegistry) core.IError {
	return core.RegisterJob(reg, core.JobDef{
		Name:          "article.purge-drafts",
		Schedule:      core.CronIn(bangkok, "0 2 * * *"), // core.Cron uses the process zone, UTC in a container
		Timeout:       10 * time.Minute,
		MaxAttempts:   3, // total tries, not extra ones
		MaxConcurrent: 1,
		Concurrency:   core.ConcurrencySkip,
	}, purgeDrafts)
}

func purgeDrafts(c core.ICronjobContext, p PurgeParams) error {
	before := time.Now().In(bangkok).AddDate(0, -1, 0)
	if p.Before != nil {
		before, _ = time.ParseInLocation(time.DateOnly, *p.Before, bangkok)
	}
	removed := 0
	for !c.IsStopping() { // Go cannot kill a goroutine: every loop checks
		rows, err := repository.New[Article](c).Where("created_at < ?", before.UTC()).Limit(500).FindAll()
		if err != nil {
			return err // returned, not logged: the runner logs it and retries
		}
		if len(rows) == 0 {
			c.Log().Info("drafts purged", "count", removed)
			return nil
		}
		ids := make([]string, len(rows))
		for i, row := range rows {
			ids[i] = row.ID
		}
		if err := repository.New[Article](c).Where("id IN ?", ids).Delete(); err != nil {
			return err
		}
		removed += len(rows)
	}
	return errors.Join(c.Err(), errors.New("stopped before the end"))
}

// #endregion job
