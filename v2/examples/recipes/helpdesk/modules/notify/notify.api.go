package notify

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/notify/handler"
)

// #region notifier
// Notifier queues the mail. The runner writes the run through ctx, so inside a
// transaction the queued mail is committed, or rolled back, with the reply.
type Notifier struct{ runner *core.JobRunner }

func NewNotifier(runner *core.JobRunner) *Notifier { return &Notifier{runner: runner} }

func (n *Notifier) ReplyAdded(ctx core.IContext, replyID string) core.IError {
	_, err := n.runner.Trigger(ctx, handler.JobReplyMail, handler.ReplyMailParams{ReplyID: &replyID})
	return err
}

// #endregion notifier
