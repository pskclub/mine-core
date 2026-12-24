// Package store is the only code that touches the tickets and replies tables.
package store

import (
	"strings"
	"time"

	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/consts"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/models"
	"github.com/pskclub/mine-core/v2/repository"
)

func Ticket(ctx core.IContext) *repository.Repo[models.Ticket] {
	return repository.New[models.Ticket](ctx)
}

func Reply(ctx core.IContext) *repository.Repo[models.Reply] {
	return repository.New[models.Reply](ctx)
}

// #region scopes
// VisibleTo is who may see a ticket, as a WHERE. Somebody else's ticket and one
// that does not exist are then the same 404, and no caller can forget the check
// after loading the row.
func VisibleTo(caller *core.ContextUser) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if caller.Segment == consts.RoleStaff {
			return db
		}
		return db.Where("account_id = ?", caller.ID)
	}
}

// #endregion scopes

func WithStatus(status string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if status == "" {
			return db
		}
		return db.Where("status = ?", status)
	}
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func SubjectContains(q string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if q == "" {
			return db
		}
		return db.Where(`LOWER(subject) LIKE ? ESCAPE '\'`, "%"+likeEscaper.Replace(strings.ToLower(q))+"%")
	}
}

func WithReplies(db *gorm.DB) *gorm.DB {
	return db.Preload("Replies", func(db *gorm.DB) *gorm.DB { return db.Order("created_at, id") })
}

// #region move
// MoveFrom sets the status only while the ticket is still in the one the caller
// decided from, and reports whether it was.
func MoveFrom(ctx core.IContext, id, from, to string) (bool, core.IError) {
	n, err := move(Ticket(ctx).Where("id = ? AND status = ?", id, from), to)
	return n == 1, err
}

// MoveUnlessClosed is the same for a caller that accepts any living status.
func MoveUnlessClosed(ctx core.IContext, id, to string) (bool, core.IError) {
	n, err := move(Ticket(ctx).Where("id = ? AND status <> ?", id, consts.TicketClosed), to)
	return n == 1, err
}

// CloseIdle closes every ticket that waits for its customer and has not moved
// since idleSince.
func CloseIdle(ctx core.IContext, idleSince time.Time) (int64, core.IError) {
	return move(Ticket(ctx).
		Where("status IN ?", []string{consts.TicketPending, consts.TicketResolved}).
		Where("last_activity_at < ?", idleSince.UTC()), consts.TicketClosed)
}

// move answers how many tickets it changed: for its callers that number is the
// answer.
func move(tickets *repository.Repo[models.Ticket], to string) (int64, core.IError) {
	now := time.Now().UTC()
	set := map[string]any{"status": to, "last_activity_at": now}
	if to == consts.TicketClosed {
		set["closed_at"] = now
	}
	return tickets.Affected().Updates(set)
}

// #endregion move
