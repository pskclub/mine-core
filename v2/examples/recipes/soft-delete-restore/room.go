// Package softdeleterestore is a trash can for one table: delete, list what was
// deleted, put it back, and remove it for good after a retention period.
package softdeleterestore

import (
	"errors"
	"net/http"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"gorm.io/gorm"
)

var (
	ErrRoomNotFound  = core.New(http.StatusNotFound, "ROOM_NOT_FOUND", "room is not found")
	ErrRoomCodeTaken = core.New(http.StatusConflict, "ROOM_CODE_TAKEN", "another room is using this code")
)

// #region model
// Room codes are unique among the rooms that still exist, so the code of a
// deleted room can be used again.
type Room struct {
	ID        string         `json:"id" gorm:"column:id;type:uuid;primaryKey"`
	Code      string         `json:"code" gorm:"column:code;uniqueIndex:rooms_code_live,where:deleted_at IS NULL"`
	Name      string         `json:"name" gorm:"column:name"`
	DeletedAt gorm.DeletedAt `json:"deleted_at" gorm:"column:deleted_at;index"`
}

func (Room) TableName() string { return "rooms" }

// #endregion model

// trash is the only place that looks past deleted_at, so no other query has to.
func trash(ctx core.IContext) *repository.Repo[Room] {
	return repository.New[Room](ctx).Unscoped().Where("deleted_at IS NOT NULL")
}

// #region restore
func Delete(ctx core.IContext, id string) core.IError {
	// Repo.Delete alone answers nil even when nothing matched
	deleted, err := repository.New[Room](ctx).Where("id = ?", id).Affected().Delete()
	if err != nil {
		return ctx.NewError(err, err)
	}
	if deleted == 0 {
		return ErrRoomNotFound
	}
	return nil
}

func ListTrash(ctx core.IContext, opts *core.PageOptions) (*core.Page[Room], core.IError) {
	// the id breaks ties: rooms deleted together would otherwise move between pages
	return trash(ctx).Pagination(opts.DefaultOrder("deleted_at desc", "id desc"))
}

func Restore(ctx core.IContext, id string) (*Room, core.IError) {
	if _, err := trash(ctx).FindOne("id = ?", id); err != nil {
		if errmsgs.IsNotFoundError(err) {
			return nil, ErrRoomNotFound
		}
		return nil, err
	}
	// let the index decide: checking the code first would lose to a concurrent create
	if err := trash(ctx).Where("id = ?", id).Update("deleted_at", nil); err != nil {
		if errors.Is(err, errmsgs.DuplicateKey) {
			return nil, ctx.NewError(err, ErrRoomCodeTaken)
		}
		return nil, err
	}
	return repository.New[Room](ctx).FindOne("id = ?", id)
}

// #endregion restore

// #region purge
const (
	Retention  = 30 * 24 * time.Hour
	purgeBatch = 500
)

// PurgeTrash removes rooms deleted before cutoff. The cutoff is a parameter so a
// test can pick the instant instead of waiting a month.
func PurgeTrash(ctx core.IContext, cutoff time.Time) (int64, core.IError) {
	var purged int64
	for {
		if err := ctx.Err(); err != nil {
			return purged, core.Wrap(err, "purge trash: stopped")
		}
		var ids []string
		if err := trash(ctx).Where("deleted_at < ?", cutoff).Limit(purgeBatch).Pluck("id", &ids); err != nil {
			return purged, err
		}
		if len(ids) == 0 {
			return purged, nil
		}
		// the cutoff again: a room restored since the line above must survive
		n, err := trash(ctx).Where("id IN ? AND deleted_at < ?", ids, cutoff).Affected().HardDelete()
		if err != nil {
			return purged, ctx.NewError(err, err)
		}
		purged += n
	}
}

func PurgeTrashJob(c core.ICronjobContext) error {
	purged, err := PurgeTrash(c, time.Now().UTC().Add(-Retention))
	if err != nil {
		return err
	}
	c.Log().Info("rooms purged from trash", "count", purged)
	return nil
}

// #endregion purge
