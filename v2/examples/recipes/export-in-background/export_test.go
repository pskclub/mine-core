package exportinbackground

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"gorm.io/gorm"
)

const may = `{"from":"2026-05-01T00:00:00+07:00","to":"2026-06-01T00:00:00+07:00"}`

// as signs in as whoever the token names.
func as(name string) map[string]string { return map[string]string{"Authorization": "Bearer " + name} }

func newServer(t *testing.T) (*coretest.Server, *core.JobRunner) {
	t.Helper()
	app := coretest.NewApp(t,
		coretest.WithAutoMigrate(&Order{}),
		coretest.WithAppOptions(core.WithStorage(core.NewMemoryStorage())),
	)
	runner := core.NewJobRunner(app, core.NewJobRegistry())
	require.Nil(t, Register(runner.Registry()))
	t.Cleanup(func() { _ = runner.Stop(context.Background()) })

	srv := coretest.NewServerWithApp(t, app, nil)
	auth := core.NewAuth(func(_ context.Context, token string) (*core.ContextUser, error) {
		return &core.ContextUser{ID: token}, nil
	})
	Mount(srv.Server, auth.Middleware(), runner)
	return srv, runner
}

func start(srv *coretest.Server, who string) string {
	view := ExportView{}
	srv.Post("/exports", may, as(who)).RequireStatus(http.StatusAccepted).JSON(&view)
	return view.ID
}

// #region flow
func TestExport_fromRequestToDownloadLink(t *testing.T) {
	srv, runner := newServer(t)
	require.Nil(t, repository.New[Order](srv.Context()).Create(&Order{
		ID: utils.NewUUID(), Customer: "มาลี", TotalSatang: 5000, PlacedAt: time.Date(2026, 5, 9, 0, 0, 0, 0, time.UTC),
	}))
	runner.Start()

	id := start(srv, "malee")
	_, err := runner.Wait(t.Context(), id)
	require.Nil(t, err)

	view := ExportView{}
	srv.Get("/exports/"+id, as("malee")).RequireStatus(http.StatusOK).JSON(&view)
	assert.Equal(t, core.RunSucceeded, view.Status)
	assert.Equal(t, "1 rows", view.Message)
	assert.Contains(t, view.DownloadURL, "expires=900")

	file, err := srv.Context().Storage().GetBytes("exports/malee/" + id + ".csv")
	require.Nil(t, err)
	assert.Contains(t, string(file), "มาลี,5000")
}

// #endregion flow

// #region owner
func TestExport_onlyItsOwnerMaySeeIt(t *testing.T) {
	srv, _ := newServer(t) // the runner is not started, so the runs stay queued

	id := start(srv, "malee")
	assert.Equal(t, id, start(srv, "malee"), "a second click joins the same run")
	assert.NotEqual(t, id, start(srv, "somchai"), "another person gets their own")

	srv.Get("/exports/"+id, as("somchai")).RequireStatus(http.StatusNotFound)
	srv.Delete("/exports/"+id, as("somchai")).RequireStatus(http.StatusNotFound)

	srv.Delete("/exports/"+id, as("malee")).RequireStatus(http.StatusAccepted)
	assert.Equal(t, "canceled", srv.Get("/exports/"+id, as("malee")).Map()["status"])
}

// #endregion owner

// #region cancel
func TestExport_cancelStopsARunningJob(t *testing.T) {
	srv, runner := newServer(t)

	// hold the job at its first query until it is cancelled
	reached, once := make(chan struct{}), sync.Once{}
	db := srv.Context().DB()
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:hold", func(tx *gorm.DB) {
		once.Do(func() { close(reached) })
		<-tx.Statement.Context.Done()
	}))
	runner.Start()

	id := start(srv, "malee")
	<-reached
	srv.Delete("/exports/"+id, as("malee")).RequireStatus(http.StatusAccepted)

	run, err := runner.Wait(t.Context(), id)
	require.Nil(t, err)
	assert.Equal(t, core.RunCanceled, run.Status)
	srv.Delete("/exports/"+id, as("malee")).RequireStatus(http.StatusConflict) // already over
	view := srv.Get("/exports/"+id, as("malee")).Map()
	assert.NotContains(t, view, "download_url")
}

// #endregion cancel
