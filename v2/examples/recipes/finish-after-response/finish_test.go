package finishafterresponse

import (
	"context"
	"net/http"
	"net/http/httptest"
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
	j := coretest.NewJob(t, coretest.WithAutoMigrate(&Order{}))
	j.Register("order.receipt", func(core.ICronjobContext) error { return nil })
	require.Nil(t, repository.New[Order](j.Context()).Create(&Order{ID: "o-1", Amount: 900, Status: statusUnpaid}))
	return j
}

// #region hangup

// The browser hangs up while the gateway is still working on the charge.
func TestPay_isSavedWhenTheClientHangsUp(t *testing.T) {
	j := newJob(t)
	charging, release := make(chan struct{}), make(chan struct{})
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(charging)
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"ch_1"}`))
	}))
	defer gateway.Close()
	checkout := &Checkout{GatewayURL: gateway.URL, Jobs: j.Runner()}

	server := core.NewHTTPServer(j.App(), nil)
	requestGone, handled := make(chan struct{}), make(chan struct{})
	server.POST("/orders/:id/pay", func(c core.IHTTPContext) error {
		defer close(handled)
		context.AfterFunc(c.Request().Context(), func() { close(requestGone) })
		order, err := checkout.Pay(c, c.Param("id"))
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, order)
	})
	client := coretest.Serve(t, server)

	browser, hangUp := context.WithCancel(t.Context())
	req, _ := http.NewRequestWithContext(browser, http.MethodPost, client.BaseURL()+"/orders/o-1/pay", nil)
	go func() { _, _ = http.DefaultClient.Do(req) }()

	<-charging
	hangUp()
	<-requestGone // the server has seen it: the request's own ctx is dead now
	close(release)
	<-handled

	order, err := repository.New[Order](j.Context()).FindOne("id = ?", "o-1")
	require.Nil(t, err)
	assert.Equal(t, statusPaid, order.Status)
	assert.Equal(t, "ch_1", order.ChargeID)
}

// #endregion hangup

func TestPay_twiceChargesOnce(t *testing.T) {
	j := newJob(t)
	charges := 0
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		charges++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"ch_1"}`))
	}))
	defer gateway.Close()
	checkout := &Checkout{GatewayURL: gateway.URL, Jobs: j.Runner()}

	_, err := checkout.Pay(j.Context(), "o-1")
	require.Nil(t, err)
	_, err = checkout.Pay(j.Context(), "o-1")
	coretest.RequireIs(t, err, ErrOrderNotPayable)
	assert.Equal(t, 1, charges)

}

func TestDetach_leavesTheTransactionAndTheCancellation(t *testing.T) {
	ctx := coretest.NewContext(t)
	request, cancelRequest := context.WithCancel(ctx)

	err := core.DBTransaction(ctx.WithContext(request), func(tx core.IContext) core.IError {
		detached, cancel := Detach(tx, time.Minute)
		defer cancel()
		assert.False(t, core.InDBTransaction(detached))

		// WithoutCancel alone keeps the transaction, which is the trap
		assert.True(t, core.InDBTransaction(tx.WithContext(context.WithoutCancel(tx))))

		cancelRequest()
		assert.Error(t, tx.Err())
		assert.NoError(t, detached.Err())
		return ErrOrderNotPayable
	})
	require.NotNil(t, err)
}

// #region background
func TestBackground_shutdownWaitsAndPanicsStayInside(t *testing.T) {
	ctx := coretest.NewContext(t)
	var bg Background
	release, finished := make(chan struct{}), false

	bg.Go(ctx, "boom", time.Second, func(core.IContext) error { panic("boom") })
	bg.Go(ctx, "warm", time.Second, func(core.IContext) error {
		<-release
		finished = true
		return nil
	})

	short, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	assert.ErrorIs(t, bg.Stop(short), context.DeadlineExceeded, "still running")

	close(release)
	require.NoError(t, bg.Stop(t.Context()))
	assert.True(t, finished)
}

// #endregion background
