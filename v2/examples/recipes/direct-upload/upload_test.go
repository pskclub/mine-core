package directupload

import (
	"context"
	"encoding/base64"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
)

const png = "\x89PNG\r\n\x1a\n rest of the picture"

func fixture(t *testing.T) (core.IContext, core.IStorage) {
	store := core.NewMemoryStorage()
	return coretest.NewContext(t, coretest.WithAutoMigrate(&Upload{}),
		coretest.WithAppOptions(core.WithStorage(store))), store
}

// begin starts an upload; browserSends plays the browser posting the signed form.
func begin(t *testing.T, ctx core.IContext) *Upload {
	up, _, err := Start(ctx, "u1", &StartRequest{
		Filename: utils.ToPointer("สลิป.png"), ContentType: utils.ToPointer("image/png")})
	require.Nil(t, err)
	return up
}

func browserSends(t *testing.T, store core.IStorage, up *Upload, body string) {
	require.Nil(t, store.PutBytes(up.incomingKey(), []byte(body), core.StoragePutOptions{ContentType: up.ContentType}))
}

// #region confirm
func TestConfirm_checksWhatReallyArrived(t *testing.T) {
	ctx, store := fixture(t)
	up := begin(t, ctx)

	_, err := Confirm(ctx, "u1", up.ID)
	require.ErrorIs(t, err, ErrNotUploaded)

	browserSends(t, store, up, "<script>alert(1)</script>") // declared as image/png
	_, err = Confirm(ctx, "u1", up.ID)
	require.ErrorIs(t, err, ErrBadFile)

	browserSends(t, store, up, png)
	_, err = Confirm(ctx, "u2", up.ID)
	coretest.RequireStatus(t, err, http.StatusNotFound) // not the owner

	done, err := Confirm(ctx, "u1", up.ID)
	require.Nil(t, err)
	assert.Equal(t, int64(len(png)), done.Size)

	// the signed form is still alive, but it can no longer reach the checked file
	browserSends(t, store, up, "something else")
	again, err := Confirm(ctx, "u1", up.ID)
	require.Nil(t, err)
	kept, err := store.GetBytes(again.Key)
	require.Nil(t, err)
	assert.Equal(t, png, string(kept))
}

// #endregion confirm

// racing runs hook right before the first Copy: the moment a second confirm slips in.
type racing struct {
	core.IStorage
	hook func()
}

func (r *racing) WithContext(context.Context) core.IStorage { return r }
func (r *racing) Copy(src, dst string) core.IError {
	if hook := r.hook; hook != nil {
		r.hook = nil
		hook()
	}
	return r.IStorage.Copy(src, dst)
}

func TestConfirm_twiceAtOnce(t *testing.T) {
	store := &racing{IStorage: core.NewMemoryStorage()}
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Upload{}), coretest.WithAppOptions(core.WithStorage(store)))
	up := begin(t, ctx)
	browserSends(t, store, up, png)
	store.hook = func() {
		_, err := Confirm(ctx, "u1", up.ID)
		assert.Nil(t, err)
	}
	done, err := Confirm(ctx, "u1", up.ID)
	require.Nil(t, err)
	assert.Equal(t, statusReady, done.Status)
	all, err := store.List("")
	require.Nil(t, err)
	require.Len(t, all, 1, "one file, no leftovers")
	assert.Equal(t, done.Key, all[0].Key)
}

// #region policy
// Signing needs no network, so the real client can show what the bucket will enforce.
func TestForm_policyBindsKeyTypeAndSize(t *testing.T) {
	env := coretest.NewContext(t, coretest.WithEnv(map[string]string{
		"s3_bucket": "files", "s3_endpoint": "http://s3.test", "s3_access_key": "k", "s3_secret_key": "s",
	})).ENV()
	store, err := core.NewStorage(env)
	require.Nil(t, err)

	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Upload{}), coretest.WithAppOptions(core.WithStorage(store)))
	up, form, err := Start(ctx, "u1", &StartRequest{
		Filename: utils.ToPointer("a.png"), ContentType: utils.ToPointer("image/png")})
	require.Nil(t, err)
	policy, derr := base64.StdEncoding.DecodeString(form.Fields["policy"])
	require.NoError(t, derr)
	assert.Contains(t, string(policy), `["content-length-range",1,10485760]`)
	assert.Contains(t, string(policy), `{"Content-Type":"image/png"}`)
	assert.Contains(t, string(policy), `{"key":"incoming/`+up.ID+`"}`)

	// PUT: no size limit, and the metadata is dropped without an error
	link, err := store.PresignPut("k.png", time.Minute, core.StoragePutOptions{Metadata: map[string]string{"owner": "u1"}})
	require.Nil(t, err)
	assert.Contains(t, link, "X-Amz-SignedHeaders=content-type%3Bhost&")
}

// #endregion policy

// #region cleanup
func TestCleanStale_onlyOldAndUnconfirmed(t *testing.T) {
	store := core.NewMemoryStorage()
	j := coretest.NewJob(t, coretest.WithAutoMigrate(&Upload{}), coretest.WithAppOptions(core.WithStorage(store)))
	j.Register("clean-uploads", CleanStale)
	ctx := j.Context()

	old, confirmed, fresh := begin(t, ctx), begin(t, ctx), begin(t, ctx)
	for _, up := range []*Upload{old, confirmed, fresh} {
		browserSends(t, store, up, png)
	}
	confirmed, err := Confirm(ctx, "u1", confirmed.ID)
	require.Nil(t, err)
	uploads := repository.New[Upload](ctx)
	require.Nil(t, uploads.Where("id <> ?", fresh.ID).Update("created_at", time.Now().Add(-25*time.Hour)))

	require.Equal(t, core.RunSucceeded, j.Run("clean-uploads", nil).Status)

	var left []string
	require.Nil(t, uploads.Pluck("id", &left))
	assert.ElementsMatch(t, []string{confirmed.ID, fresh.ID}, left)
	for key, want := range map[string]bool{old.incomingKey(): false, confirmed.Key: true, fresh.incomingKey(): true} {
		got, err := store.Exists(key)
		require.Nil(t, err)
		assert.Equal(t, want, got, key)
	}
}

// #endregion cleanup

func TestRoutes(t *testing.T) {
	store := core.NewMemoryStorage()
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&Upload{}), coretest.WithAppOptions(core.WithStorage(store)))
	Mount(srv.Server, core.NewAuth(func(_ context.Context, token string) (*core.ContextUser, error) {
		return &core.ContextUser{ID: token}, nil
	}))
	user := map[string]string{"Authorization": "Bearer u1"}

	bad := srv.Post("/uploads", `{"filename":"x.exe","content_type":"application/x-msdownload"}`, user)
	assert.Contains(t, bad.RequireStatus(http.StatusBadRequest).FieldCodes(), "content_type")

	res := srv.Post("/uploads", `{"filename":"a.png","content_type":"image/png"}`, user).RequireStatus(http.StatusCreated).Map()
	fields := res["fields"].(map[string]any)
	require.Nil(t, store.PutBytes(fields["key"].(string), []byte(png)))
	srv.Post("/uploads/"+res["id"].(string)+"/confirm", nil, user).RequireStatus(http.StatusOK)
}
