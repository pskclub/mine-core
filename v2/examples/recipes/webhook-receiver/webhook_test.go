package webhookreceiver

import (
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

const paid = `{"id":"evt_1","type":"invoice.paid","data":{"invoice_id":"inv_1"}}`

func fixture(t *testing.T, secrets ...string) (*coretest.Server, *coretest.Job) {
	app := coretest.NewApp(t, coretest.WithAutoMigrate(&Event{}, &Invoice{}))
	srv, job := coretest.NewServerWithApp(t, app, nil), coretest.NewJobWithApp(t, app)
	// the request and the job share one in-memory sqlite, which lives in one connection
	db, err := srv.Context().DB().DB()
	require.NoError(t, err)
	db.SetMaxOpenConns(1)

	require.Nil(t, RegisterJobs(job.Runner().Registry()))
	(&Receiver{Secrets: secrets, Runner: job.Runner()}).Mount(srv.Server)
	return srv, job
}

func signed(secret, body string, at time.Time) map[string]string {
	ts := strconv.FormatInt(at.Unix(), 10)
	return map[string]string{headerTimestamp: ts, headerSignature: hex.EncodeToString(sign(secret, ts, []byte(body)))}
}

func runs(t *testing.T, job *coretest.Job) []core.JobRun {
	page, err := job.Runner().Runs(t.Context(), core.JobRunFilter{JobName: processJob})
	require.Nil(t, err)
	return page.Items
}

func invoice(t *testing.T, ctx core.IContext) string {
	inv, err := repository.New[Invoice](ctx).FindOne("id = ?", "inv_1")
	require.Nil(t, err)
	return inv.Status
}

// #region twice
func TestReceive_deliveredManyTimesProcessedOnce(t *testing.T) {
	srv, job := fixture(t, "s3cret")
	require.Nil(t, repository.New[Invoice](srv.Context()).Create(&Invoice{ID: "inv_1", Status: "open"}))

	var wg sync.WaitGroup
	for range 5 { // a sender that gave up waiting sends again while the first is still in flight
		wg.Go(func() {
			res := srv.Post("/webhooks/billing", paid, signed("s3cret", paid, time.Now()))
			assert.Equal(t, http.StatusOK, res.Code)
		})
	}
	wg.Wait()

	all := runs(t, job)
	require.Len(t, all, 1, "one event, one job")
	done, err := job.Runner().Wait(t.Context(), all[0].ID)
	require.Nil(t, err)
	assert.Equal(t, core.RunSucceeded, done.Status)
	assert.Equal(t, "paid", invoice(t, srv.Context()))
}

// #endregion twice

// #region refused
func TestReceive_refusesWhatItCannotTrust(t *testing.T) {
	srv, job := fixture(t, "", "new", "old") // "": a variable nobody set
	for name, header := range map[string]map[string]string{
		"no headers":        {},
		"wrong secret":      signed("guess", paid, time.Now()),
		"empty secret":      signed("", paid, time.Now()),
		"another body":      signed("new", strings.Replace(paid, "inv_1", "inv_2", 1), time.Now()),
		"captured last day": signed("new", paid, time.Now().Add(-24*time.Hour)),
		"old signature, new timestamp": {
			headerTimestamp: strconv.FormatInt(time.Now().Unix(), 10),
			headerSignature: signed("new", paid, time.Now().Add(-24*time.Hour))[headerSignature],
		},
	} {
		res := srv.Post("/webhooks/billing", paid, header)
		assert.Equal(t, http.StatusUnauthorized, res.Code, name)
	}
	assert.Empty(t, runs(t, job))

	srv.Post("/webhooks/billing", `{"type":"x"}`, signed("new", `{"type":"x"}`, time.Now())).RequireStatus(http.StatusBadRequest)
	big := strings.Repeat("x", 300<<10)
	srv.Post("/webhooks/billing", big, signed("new", big, time.Now())).RequireStatus(http.StatusRequestEntityTooLarge)
	srv.Post("/webhooks/billing", paid, signed("old", paid, time.Now())).RequireStatus(http.StatusOK) // mid-rotation
}

// #endregion refused

// #region retry
func TestProcess_failureKeepsTheEventForTheRetry(t *testing.T) {
	_, job := fixture(t)
	ctx := job.Context()
	require.Nil(t, repository.New[Event](ctx).Create(&Event{ID: "evt_1", Type: "invoice.paid", Payload: paid}))
	run := func() core.RunStatus {
		r, err := job.Runner().TriggerAndWait(t.Context(), processJob, map[string]string{"event_id": "evt_1"},
			core.TriggerOptions{MaxAttempts: 1})
		require.Nil(t, err)
		return r.Status
	}
	assert.Equal(t, core.RunFailed, run()) // the invoice is not here yet

	require.Nil(t, repository.New[Invoice](ctx).Create(&Invoice{ID: "inv_1", Status: "open"}))
	assert.Equal(t, core.RunSucceeded, run())
	assert.Equal(t, "paid", invoice(t, ctx))

	require.Nil(t, repository.New[Invoice](ctx).Where("id = ?", "inv_1").Update("status", "refunded"))
	assert.Equal(t, core.RunSucceeded, run())
	assert.Equal(t, "refunded", invoice(t, ctx), "a second run changes nothing")
}

// #endregion retry
