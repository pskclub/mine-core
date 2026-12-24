package workqueuetable

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

func newJob(t *testing.T) *coretest.Job {
	t.Helper()
	j := coretest.NewJob(t, coretest.WithAutoMigrate(&InvoicePDF{}))
	if !coretest.IsPostgres() {
		// ":memory:" is one database per connection: a second worker would open
		// a second, empty one
		db, err := j.Context().DB().DB()
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
	}
	return j
}

func get(t *testing.T, ctx core.IContext, id string) InvoicePDF {
	t.Helper()
	row, err := repository.New[InvoicePDF](ctx).FindOne("invoice_id = ?", id)
	require.Nil(t, err)
	return *row
}

func claim(t *testing.T, ctx core.IContext) *InvoicePDF {
	t.Helper()
	row, err := Claim(ctx)
	require.Nil(t, err)
	return row
}

func left(t *testing.T, ctx core.IContext) int64 {
	t.Helper()
	n, err := repository.New[InvoicePDF](ctx).Count()
	require.Nil(t, err)
	return n
}

// makeDue stands in for waiting out a backoff or a lease.
func makeDue(t *testing.T, ctx core.IContext, id string) {
	t.Helper()
	require.Nil(t, repository.New[InvoicePDF](ctx).Where("invoice_id = ?", id).Update("run_after", time.Now()))
}

// #region together

func TestDrain_severalWorkersDoEveryRowOnce(t *testing.T) {
	j := newJob(t)
	for i := range 20 {
		require.Nil(t, Enqueue(j.Context(), fmt.Sprintf("inv-%02d", i), 0))
	}
	var mu sync.Mutex
	rendered := map[string]int{}
	j.RegisterDef(DrainDef(), Drain(4, func(_ core.IContext, id string) error {
		mu.Lock()
		defer mu.Unlock()
		rendered[id]++
		return nil
	}))

	require.Equal(t, core.RunSucceeded, j.Run("invoice.render-pdfs", nil).Status)

	require.Len(t, rendered, 20)
	for id, times := range rendered {
		assert.Equal(t, 1, times, id)
	}
	assert.Zero(t, left(t, j.Context()))
}

// #endregion together

func TestClaim_mostUrgentFirstThenOldest(t *testing.T) {
	ctx := newJob(t).Context()
	require.Nil(t, Enqueue(ctx, "old", 0))
	require.Nil(t, Enqueue(ctx, "new", 0))
	require.Nil(t, Enqueue(ctx, "urgent", 10))
	for _, want := range []string{"urgent", "old", "new"} {
		assert.Equal(t, want, claim(t, ctx).InvoiceID)
	}
	assert.Nil(t, claim(t, ctx), "claimed rows are out of sight until their lease ends")
}

// #region parked

func TestFailure_waitsLongerEachTimeThenParks(t *testing.T) {
	j := newJob(t)
	ctx := j.Context()
	fail := true
	j.RegisterDef(DrainDef(), Drain(1, func(core.IContext, string) error {
		if fail {
			return errors.New("font missing")
		}
		return nil
	}))
	require.Nil(t, Enqueue(ctx, "inv-1", 0))

	for _, wait := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute} {
		require.Equal(t, core.RunSucceeded, j.Run("invoice.render-pdfs", nil).Status, "one bad row is not a failed run")
		row := get(t, ctx, "inv-1")
		assert.Equal(t, stateWaiting, row.State)
		assert.WithinDuration(t, time.Now().Add(wait), row.RunAfter, 5*time.Second)
		makeDue(t, ctx, "inv-1")
	}
	j.Run("invoice.render-pdfs", nil)
	row := get(t, ctx, "inv-1")
	assert.Equal(t, stateParked, row.State)
	assert.Equal(t, "font missing", row.LastError)

	// somebody fixed the font and asks again
	fail = false
	require.Nil(t, Enqueue(ctx, "inv-1", 0))
	j.Run("invoice.render-pdfs", nil)
	assert.Zero(t, left(t, ctx))
}

// #endregion parked

func TestLease_aDeadWorkersRowComesBackAndIsNotHandedOutForEver(t *testing.T) {
	j := newJob(t)
	ctx := j.Context()
	require.Nil(t, Enqueue(ctx, "inv-1", 0))
	for range maxAttempts { // claimed, then the pod is killed: nobody settles
		require.NotNil(t, claim(t, ctx))
		makeDue(t, ctx, "inv-1")
	}
	j.RegisterDef(DrainDef(), Drain(1, func(core.IContext, string) error {
		t.Error("work that kills its worker must not start again")
		return nil
	}))
	j.Run("invoice.render-pdfs", nil)
	assert.Equal(t, stateParked, get(t, ctx, "inv-1").State)
}

func TestSettle_onlyTheCurrentClaimMayWrite(t *testing.T) {
	ctx := newJob(t).Context()
	require.Nil(t, Enqueue(ctx, "inv-1", 0))
	row := claim(t, ctx)
	require.Nil(t, Enqueue(ctx, "inv-1", 0)) // the invoice changed while we worked on it
	require.Nil(t, settle(ctx, row, nil))
	assert.Equal(t, stateWaiting, get(t, ctx, "inv-1").State, "the new request is still there")
}

func TestStop_isNotAnAttempt(t *testing.T) {
	ctx := newJob(t).Context()
	require.Nil(t, Enqueue(ctx, "inv-1", 0))
	row := claim(t, ctx)

	stopping, stop := context.WithCancel(ctx)
	stop()
	require.Nil(t, settle(ctx.WithContext(stopping), row, stopping.Err()))
	again := claim(t, ctx)
	require.NotNil(t, again, "free at once, not after the lease")
	assert.Equal(t, 1, again.Attempts)
}

// #region postgres

// The lock itself only exists on postgres: TEST_DATABASE_URL=postgres://... go test
func TestClaim_passesOverARowAnotherTransactionIsClaiming(t *testing.T) {
	if !coretest.IsPostgres() {
		t.Skip("sqlite has no row locks")
	}
	ctx := newJob(t).Context()
	require.Nil(t, Enqueue(ctx, "first", 1))
	require.Nil(t, Enqueue(ctx, "second", 0))

	err := core.DBTransaction(ctx, func(tx core.IContext) core.IError {
		// joins this transaction, so its lock is still held on the next line
		assert.Equal(t, "first", claim(t, tx).InvoiceID)
		assert.Equal(t, "second", claim(t, ctx).InvoiceID)
		return nil
	})
	require.Nil(t, err)
}

// #endregion postgres
