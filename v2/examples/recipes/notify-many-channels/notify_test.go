package notifymanychannels

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

// flakyChat is a provider that can be down.
type flakyChat struct {
	core.IChat
	down atomic.Bool
}

func (f *flakyChat) WithContext(context.Context) core.IChat { return f }
func (f *flakyChat) Send(m core.ChatMessage) (core.ChatResult, core.IError) {
	if f.down.Load() {
		return core.ChatResult{}, core.New(503, "CHAT_SEND_FAILED", "line is down")
	}
	return f.IChat.Send(m)
}

type outbox struct {
	mailer core.IMailer
	pusher core.IPusher
	slack  core.IChat
	line   *flakyChat
}

func setup(t *testing.T, contact Contact) (*coretest.Job, outbox) {
	t.Helper()
	templates, err := Templates()
	require.Nil(t, err)
	out := outbox{core.NewMemoryMailer(templates), core.NewMemoryPusher(), core.NewMemoryChat(), &flakyChat{IChat: core.NewMemoryChat()}}
	j := coretest.NewJob(t,
		coretest.WithAutoMigrate(&Order{}, &Contact{}, &DeviceToken{}, &Delivery{}),
		coretest.WithAppOptions(core.WithMailer(out.mailer), core.WithPusher(out.pusher),
			core.WithChat("default", out.slack), core.WithChat("line", out.line)))
	def := NotifyDef()
	def.Backoff = func(int) time.Duration { return 0 }
	require.Nil(t, core.RegisterJob(j.Runner().Registry(), def, NotifyShipped))

	contact.UserID, contact.Email, contact.LineID = "u-1", "nida@example.com", "U123"
	ctx := j.Context()
	require.Nil(t, repository.New[Order](ctx).Create(&Order{ID: "o-1", UserID: "u-1", Status: "packed"}))
	require.Nil(t, repository.New[Contact](ctx).Create(&contact))
	require.Nil(t, repository.New[DeviceToken](ctx).Create(&DeviceToken{Token: "phone", UserID: "u-1"}))
	return j, out
}

// #region partial

func TestNotify_oneChannelDownDoesNotStopOrRepeatTheOthers(t *testing.T) {
	j, out := setup(t, Contact{WantsMail: true, WantsPush: true, WantsLine: true})
	out.line.down.Store(true)

	run := j.Run("order.notify-shipped", ShippedParams{OrderID: "o-1"})
	require.Equal(t, core.RunFailed, run.Status)
	assert.Equal(t, 5, run.Attempt)
	assert.Contains(t, run.Error.Message, "line is down")
	assert.Len(t, core.SentMail(out.mailer), 1, "five attempts, one email")
	assert.Len(t, core.SentPushes(out.pusher), 1)
	assert.Len(t, core.SentChatMessages(out.slack), 1, "after the broken one, and still sent")

	out.line.down.Store(false)
	run = j.Run("order.notify-shipped", ShippedParams{OrderID: "o-1"})
	require.Equal(t, core.RunSucceeded, run.Status)
	assert.Len(t, core.SentChatMessages(out.line.IChat), 1)
	assert.Len(t, core.SentMail(out.mailer), 1)
}

// #endregion partial

// #region wording

func TestNotify_sendsOnlyWhatTheUserWants(t *testing.T) {
	j, out := setup(t, Contact{WantsMail: true})
	run := j.Run("order.notify-shipped", ShippedParams{OrderID: "o-1"})
	require.Equal(t, core.RunSucceeded, run.Status)

	sent := core.SentMail(out.mailer)
	require.Len(t, sent, 1)
	assert.Equal(t, []string{"nida@example.com"}, sent[0].To)
	assert.Contains(t, sent[0].HTML, "<b>o-1</b>")
	assert.Empty(t, core.SentPushes(out.pusher))
	assert.Empty(t, core.SentChatMessages(out.line.IChat))
}

// #endregion wording

func TestShip_aRollbackNotifiesNobody(t *testing.T) {
	j, out := setup(t, Contact{WantsMail: true})
	err := core.DBTransaction(j.Context(), func(ctx core.IContext) core.IError {
		require.Nil(t, Ship(ctx, j.Runner(), "o-1"))
		return core.New(409, "OUT_OF_STOCK", "")
	})
	require.NotNil(t, err)
	assert.Empty(t, core.SentMail(out.mailer))

	require.Nil(t, Ship(j.Context(), j.Runner(), "o-1"))
	require.Eventually(t, func() bool {
		runs, err := j.Runner().Runs(t.Context(), core.JobRunFilter{Statuses: []core.RunStatus{core.RunSucceeded}})
		return err == nil && len(runs.Items) == 1
	}, 5*time.Second, 5*time.Millisecond)
	assert.Len(t, core.SentMail(out.mailer), 1)
}
