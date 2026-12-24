// Package directupload lets a browser send a file straight to the bucket and
// has the API check it before anything trusts it.
package directupload

import (
	"errors"
	"io"
	"net/http"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

const (
	maxUploadBytes = 10 << 20
	formTTL        = 10 * time.Minute
	// far longer than formTTL, so the cleanup never races a slow upload
	staleAfter = 24 * time.Hour

	statusPending = "pending"
	statusReady   = "ready"
)

var (
	ErrNotUploaded = core.New(http.StatusConflict, "FILE_NOT_UPLOADED", "the file has not reached the storage yet")
	ErrBadFile     = core.New(http.StatusUnprocessableEntity, "FILE_REJECTED", "the file is too large or is not the declared type")
)

// Upload is the row the rest of the service reads. Only a ready one has a Key.
type Upload struct {
	ID          string    `json:"id" gorm:"column:id;primaryKey"`
	OwnerID     string    `json:"-" gorm:"column:owner_id;index"`
	Filename    string    `json:"filename" gorm:"column:filename"`
	ContentType string    `json:"content_type" gorm:"column:content_type"`
	Status      string    `json:"status" gorm:"column:status;index:idx_uploads_stale,priority:1"`
	Key         string    `json:"-" gorm:"column:storage_key"`
	Size        int64     `json:"size" gorm:"column:size"`
	CreatedAt   time.Time `json:"created_at" gorm:"column:created_at;index:idx_uploads_stale,priority:2"`
}

func (Upload) TableName() string { return "uploads" }

// incomingKey is the only key a browser ever holds a signature for.
func (u *Upload) incomingKey() string { return "incoming/" + u.ID }

type StartRequest struct {
	Filename    *string `json:"filename"`
	ContentType *string `json:"content_type"`
}

func (r *StartRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("filename", r.Filename).Trim().Required().Length(1, 200)
	v.Str("content_type", r.ContentType).Required().In("image/png", "image/jpeg", "application/pdf")
	return v.Error()
}

// #region start
// Start records the upload and signs a form for one key, one type and one size range.
func Start(ctx core.IContext, ownerID string, req *StartRequest) (*Upload, *core.StoragePostForm, core.IError) {
	up := &Upload{
		ID: utils.NewUUID(), OwnerID: ownerID, Status: statusPending, CreatedAt: time.Now(),
		Filename: *req.Filename, ContentType: *req.ContentType,
	}
	if err := repository.New[Upload](ctx).Create(up); err != nil {
		return nil, nil, ctx.NewError(err, err)
	}
	form, err := ctx.Storage().PresignPost(up.incomingKey(), formTTL, core.StoragePostOptions{
		ContentType: up.ContentType,
		MinSize:     1,
		MaxSize:     maxUploadBytes, // the bucket refuses the rest before we ever see it
	})
	if err != nil {
		return nil, nil, ctx.NewError(err, err)
	}
	return up, form, nil
}

// #endregion start

// #region confirm
// Confirm turns a pending upload into a ready one. Calling it again is safe.
func Confirm(ctx core.IContext, ownerID, id string) (*Upload, core.IError) {
	uploads := repository.New[Upload](ctx).Where("id = ? AND owner_id = ?", id, ownerID)
	up, err := uploads.FindOne()
	if err != nil {
		return nil, ctx.NewError(err, err) // somebody else's id is a plain 404
	}
	if up.Status == statusReady {
		return up, nil
	}

	// Copy first, then check the copy: the form stays valid for minutes, so the
	// browser can still replace the object at incomingKey after a check.
	store := ctx.Storage()
	key := "attachments/" + utils.NewUUID()
	if err := store.Copy(up.incomingKey(), key); err != nil {
		if !errors.Is(err, core.ErrObjectNotFound) {
			return nil, ctx.NewError(err, err)
		}
		// a second click may have confirmed and moved it a moment ago
		if again, err := uploads.FindOne(); err == nil && again.Status == statusReady {
			return again, nil
		}
		return nil, ctx.NewError(nil, ErrNotUploaded)
	}
	size, err := inspect(store, key, up.ContentType)
	if err != nil {
		_ = store.Delete(key, up.incomingKey())
		return nil, ctx.NewError(err, err)
	}

	// status in the WHERE: of two confirms at once, one wins
	n, err := uploads.Where("status = ?", statusPending).Affected().
		Updates(map[string]any{"status": statusReady, "storage_key": key, "size": size})
	if err != nil {
		return nil, ctx.NewError(err, err)
	}
	if n == 0 {
		_ = store.Delete(key) // the winner has a copy of its own
		return uploads.FindOne()
	}
	_ = store.Delete(up.incomingKey())
	up.Status, up.Key, up.Size = statusReady, key, size
	return up, nil
}

// inspect trusts the bytes, not the Content-Type the browser declared.
func inspect(store core.IStorage, key, contentType string) (int64, core.IError) {
	info, err := store.Stat(key)
	if err != nil {
		return 0, err
	}
	if info.Size == 0 || info.Size > maxUploadBytes {
		return 0, ErrBadFile
	}
	body, err := store.Get(key)
	if err != nil {
		return 0, err
	}
	defer func() { _ = body.Close() }()

	head, rerr := io.ReadAll(io.LimitReader(body, 512)) // all DetectContentType looks at
	if rerr != nil {
		return 0, core.Wrap(rerr, "read upload")
	}
	if http.DetectContentType(head) != contentType {
		return 0, ErrBadFile
	}
	return info.Size, nil
}

// #endregion confirm

// #region cleanup
// CleanStale is a job: it removes uploads nobody confirmed.
func CleanStale(c core.ICronjobContext) error {
	stale := repository.New[Upload](c).
		Where("status = ? AND created_at < ?", statusPending, time.Now().Add(-staleAfter))
	for !c.IsStopping() {
		batch, err := stale.Order("created_at").Limit(500).FindAll()
		if err != nil || len(batch) == 0 {
			return err
		}
		ids := make([]string, len(batch))
		keys := make([]string, len(batch))
		for i := range batch {
			ids[i], keys[i] = batch[i].ID, batch[i].incomingKey()
		}
		// object first: while the row exists, the next run still knows the key
		if err := c.Storage().Delete(keys...); err != nil {
			return err
		}
		if err := stale.HardDelete("id IN ?", ids); err != nil {
			return err
		}
	}
	return c.Err()
}

// #endregion cleanup

func Mount(srv *core.Server, auth *core.Auth) {
	srv.POST("/uploads", func(c core.IHTTPContext) error {
		req := &StartRequest{}
		if err := c.BindWithValidate(req); err != nil {
			return err
		}
		up, form, err := Start(c, c.GetUser().ID, req)
		if err != nil {
			return err
		}
		return c.JSON(http.StatusCreated, map[string]any{"id": up.ID, "url": form.URL, "fields": form.Fields})
	}, auth.Middleware())

	srv.POST("/uploads/:id/confirm", func(c core.IHTTPContext) error {
		up, err := Confirm(c, c.GetUser().ID, c.Param("id"))
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, up)
	}, auth.Middleware())
}
