package softdeleterestore

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
)

func newContext(t *testing.T) core.IContext {
	t.Helper()
	return coretest.NewContext(t, coretest.WithAutoMigrate(&Room{}))
}

func createRoom(t *testing.T, ctx core.IContext, code string) *Room {
	t.Helper()
	room := &Room{ID: utils.NewUUID(), Code: code, Name: "ห้อง " + code}
	require.Nil(t, repository.New[Room](ctx).Create(room))
	return room
}

func TestTrash_deleteListRestore(t *testing.T) {
	ctx := newContext(t)
	room := createRoom(t, ctx, "A101")

	require.Nil(t, Delete(ctx, room.ID))
	coretest.RequireCode(t, Delete(ctx, room.ID), "ROOM_NOT_FOUND") // already in the trash

	page, err := ListTrash(ctx, &core.PageOptions{})
	require.Nil(t, err)
	require.Len(t, page.Items, 1)
	assert.Equal(t, room.ID, page.Items[0].ID)

	restored, err := Restore(ctx, room.ID)
	require.Nil(t, err)
	assert.False(t, restored.DeletedAt.Valid)

	_, err = Restore(ctx, room.ID)
	coretest.RequireCode(t, err, "ROOM_NOT_FOUND") // no longer in the trash
}

// #region code-reuse
func TestCode_isUniqueAmongLiveRooms(t *testing.T) {
	ctx := newContext(t)
	old := createRoom(t, ctx, "A101")

	err := repository.New[Room](ctx).Create(&Room{ID: utils.NewUUID(), Code: "A101"})
	coretest.RequireIs(t, err, errmsgs.DuplicateKey)

	// once the old room is in the trash its code is free ...
	require.Nil(t, Delete(ctx, old.ID))
	createRoom(t, ctx, "A101")

	// ... and the old room cannot come back while somebody uses it
	_, err = Restore(ctx, old.ID)
	coretest.RequireStatus(t, err, http.StatusConflict)
	coretest.RequireCode(t, err, "ROOM_CODE_TAKEN")
}

// #endregion code-reuse

// #region purge
func TestPurge_removesOnlyWhatIsPastRetention(t *testing.T) {
	ctx := newContext(t)
	cutoff := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

	live := createRoom(t, ctx, "LIVE")
	recent, old := createRoom(t, ctx, "RECENT"), createRoom(t, ctx, "OLD")
	for id, deletedAt := range map[string]time.Time{
		recent.ID: cutoff.Add(time.Hour),
		old.ID:    cutoff.Add(-time.Hour),
	} {
		require.Nil(t, repository.New[Room](ctx).Where("id = ?", id).Update("deleted_at", deletedAt))
	}

	purged, err := PurgeTrash(ctx, cutoff)
	require.Nil(t, err)
	assert.EqualValues(t, 1, purged)

	var left []string
	require.Nil(t, repository.New[Room](ctx).Unscoped().Pluck("id", &left))
	assert.ElementsMatch(t, []string{live.ID, recent.ID}, left)
}

// #endregion purge

func TestPurgeJob_runs(t *testing.T) {
	j := coretest.NewJob(t, coretest.WithAutoMigrate(&Room{}))
	j.Register("rooms.purge-trash", PurgeTrashJob)
	assert.Equal(t, core.RunSucceeded, j.Run("rooms.purge-trash", nil).Status)
}
