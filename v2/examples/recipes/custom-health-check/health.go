// Package customhealthcheck adds a service's own dependencies to /readyz: a
// partner API and a job that has to have run lately.
package customhealthcheck

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
)

const (
	JobSyncRates = "shipping.sync-rates"
	syncEvery    = time.Hour
	probeTimeout = 2 * time.Second
)

// #region module

// Module is the shipping feature. It names what it depends on, and the probe
// reports each one as "shipping.<name>".
type Module struct{ checks []core.HealthCheck }

func New(app *core.App) *Module {
	return &Module{checks: []core.HealthCheck{
		{
			Name: "carrier-api",
			// not critical: with the carrier down we cannot quote a price, but
			// orders, invoices and everything else still work
			Critical: false,
			Check:    Cached(30*time.Second, carrierAnswers(app.ENV().String("carrier_url"))),
		},
		{
			Name:  "rates-sync",
			Check: Cached(time.Minute, ranWithin(app, JobSyncRates, 3*syncEvery)),
		},
	}}
}

func (*Module) Name() string { return "shipping" }

func (m *Module) HealthChecks() []core.HealthCheck { return m.checks }

// #endregion module

// #region checks

func carrierAnswers(baseURL string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()

		r := core.Requester(ctx)
		_, err := r.Send(r.R(), http.MethodGet, baseURL+"/status")
		return err
	}
}

// ranWithin asks about success, not about the last run: a job that fails every
// hour runs on time.
func ranWithin(app *core.App, job string, limit time.Duration) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		last, err := repository.New[core.JobRun](app.NewContext(ctx)).
			Select("id", "finished_at").
			Where("job_name = ? AND status = ?", job, core.RunSucceeded).
			Order("finished_at DESC").
			Limit(1).
			FindAll()
		if err != nil {
			return err
		}
		if len(last) == 0 || last[0].FinishedAt == nil {
			return fmt.Errorf("%s has never succeeded", job)
		}
		if age := time.Since(*last[0].FinishedAt); age > limit {
			return fmt.Errorf("%s last succeeded %s ago", job, age.Round(time.Minute))
		}
		return nil
	}
}

// #endregion checks

// #region cached

// Cached asks at most once per ttl and answers from memory in between. While one
// probe is asking, the others get the previous answer instead of queueing.
func Cached(ttl time.Duration, check func(ctx context.Context) error) func(ctx context.Context) error {
	var (
		mu     sync.Mutex
		asking bool
		at     time.Time
		last   error
	)
	return func(ctx context.Context) error {
		mu.Lock()
		if asking || (!at.IsZero() && time.Since(at) < ttl) {
			defer mu.Unlock()
			return last
		}
		asking = true
		mu.Unlock()

		err := fmt.Errorf("the check did not finish") // what a panic leaves behind
		defer func() {
			mu.Lock()
			asking, at, last = false, time.Now(), err
			mu.Unlock()
		}()
		err = check(ctx)
		return err
	}
}

// #endregion cached

// #region probes

// NewServer mounts both probes. /healthz answers from the process alone, and
// stays that way: whatever fails here, a restart would not fix it.
func NewServer(app *core.App) (*core.Server, core.IError) {
	mods, err := core.NewModules(New(app))
	if err != nil {
		return nil, err
	}
	e := core.NewHTTPServer(app, &core.HTTPOptions{SkipRequestLogPaths: []string{"/healthz", "/readyz"}})
	core.RegisterHealthRoutes(e, core.HealthOptions{
		Checks:  mods.HealthChecks(),
		Timeout: probeTimeout, // below the orchestrator's own, or it never sees the answer
	})
	mods.MountHTTP(e)
	return e, nil
}

// #endregion probes
