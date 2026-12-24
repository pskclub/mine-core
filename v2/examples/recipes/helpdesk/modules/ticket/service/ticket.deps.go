package service

import core "github.com/pskclub/mine-core/v2"

// Notifier tells the other party there is a new reply. It is called inside the
// transaction that writes the reply, so it must take part in it: queue the work,
// never send from here.
type Notifier interface {
	ReplyAdded(ctx core.IContext, replyID string) core.IError
}
