package customhealthcheck_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	customhealthcheck "github.com/pskclub/mine-core/v2/examples/recipes/custom-health-check"
	"github.com/pskclub/mine-core/v2/jobstore"
	"github.com/pskclub/mine-core/v2/repository"
)

// service starts a server whose carrier answers status and whose sync last
// succeeded that long ago (0: never).
func service(t *testing.T, carrierStatus int, synced time.Duration) (*coretest.Client, *core.App, *atomic.Int64) {
	t.Helper()
	asked := &atomic.Int64{}
	carrier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.WriteHeader(carrierStatus)
	}))
	t.Cleanup(carrier.Close)

	app := coretest.NewApp(t, coretest.WithEnv(map[string]string{"carrier_url": carrier.URL, "log_level": "error"}))
	ctx := app.NewContext(t.Context(), core.ModeTest)
	coretest.RequireNoError(t, jobstore.Migrate(ctx.DB()))
	if synced > 0 {
		at := time.Now().UTC().Add(-synced)
		coretest.RequireNoError(t, repository.New[core.JobRun](ctx).Create(&core.JobRun{
			ID: "run-1", JobName: customhealthcheck.JobSyncRates, Status: core.RunSucceeded, FinishedAt: &at,
		}))
		// the newest run failed, which must not count as fresh
		now := time.Now().UTC()
		coretest.RequireNoError(t, repository.New[core.JobRun](ctx).Create(&core.JobRun{
			ID: "run-2", JobName: customhealthcheck.JobSyncRates, Status: core.RunFailed, FinishedAt: &now,
		}))
	}

	// one connection: sqlite in memory gives each new one an empty database
	db, err := ctx.DB().DB()
	require.NoError(t, err)
	if !coretest.IsPostgres() {
		db.SetMaxOpenConns(1)
	}
	e, sErr := customhealthcheck.NewServer(app)
	coretest.RequireNoError(t, sErr)
	return coretest.Serve(t, e), app, asked
}

// #region degraded

func TestReady_ourOwnChecksDegradeButKeepServing(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		carrier int
		synced  time.Duration
		want    map[string]string
		status  string
	}{
		"all well":      {http.StatusOK, time.Hour, map[string]string{"shipping.carrier-api": core.HealthUp, "shipping.rates-sync": core.HealthUp}, core.HealthUp},
		"carrier down":  {http.StatusBadGateway, time.Hour, map[string]string{"shipping.carrier-api": core.HealthDown, "shipping.rates-sync": core.HealthUp}, core.HealthDegraded},
		"sync is stale": {http.StatusOK, 5 * time.Hour, map[string]string{"shipping.carrier-api": core.HealthUp, "shipping.rates-sync": core.HealthDown}, core.HealthDegraded},
		"never synced":  {http.StatusOK, 0, map[string]string{"shipping.carrier-api": core.HealthUp, "shipping.rates-sync": core.HealthDown}, core.HealthDegraded},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, _, _ := service(t, tc.carrier, tc.synced)

			var report core.HealthReport
			client.Get("/readyz").RequireStatus(http.StatusOK).JSON(&report)
			assert.Equal(t, tc.status, report.Status)
			for check, want := range tc.want {
				assert.Equal(t, want, report.Checks[check].Status, "%s: %s", check, report.Checks[check].Error)
			}
			client.Get("/healthz").RequireStatus(http.StatusOK)
		})
	}
}

// #endregion degraded

// #region critical

func TestReady_withoutTheDatabaseLeavesRotationButDoesNotRestart(t *testing.T) {
	t.Parallel()
	client, app, _ := service(t, http.StatusOK, time.Hour)
	db, err := app.NewContext(t.Context()).DB().DB()
	require.NoError(t, err)
	require.NoError(t, db.Close())

	client.Get("/readyz").RequireStatus(http.StatusServiceUnavailable)
	client.Get("/healthz").RequireStatus(http.StatusOK)
}

// #endregion critical

// #region caching

func TestReady_probesDoNotBecomeTrafficForTheCarrier(t *testing.T) {
	t.Parallel()
	client, _, asked := service(t, http.StatusOK, time.Hour)
	for range 10 {
		client.Get("/readyz").RequireStatus(http.StatusOK)
	}
	assert.EqualValues(t, 1, asked.Load())
}

func TestCached_aSlowCheckHoldsUpOneProbeOnly(t *testing.T) {
	t.Parallel()
	started, release := make(chan struct{}), make(chan struct{})
	check := customhealthcheck.Cached(time.Hour, func(context.Context) error {
		close(started)
		<-release
		return errors.New("down")
	})

	first := make(chan error, 1)
	go func() { first <- check(t.Context()) }()
	<-started
	require.NoError(t, check(t.Context()), "answered at once with what was known before")

	close(release)
	require.EqualError(t, <-first, "down")
	assert.EqualError(t, check(t.Context()), "down", "a failure is remembered as well")
}

// #endregion caching
