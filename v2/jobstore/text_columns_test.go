package jobstore_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/jobstore"
)

// A driver may hand the JSON columns back as a string: pgx does for text, and
// sqlite does for a value written as text, which is how CI sees this without a
// postgres. One such row used to fail the poll, so no worker claimed anything.
func TestRepoStore_readsJSONTheDriverReturnsAsString(t *testing.T) {
	db := newSQLite(t)
	require.Nil(t, jobstore.Migrate(db))
	app := newApp(t, db)
	ctx := ctxT(t)
	store := jobstore.New(app)
	queue := jobstore.NewQueue(app, jobstore.WithPollInterval(20*time.Millisecond))
	t.Cleanup(func() { _ = queue.Close() })

	run := newRun("text-row")
	require.Nil(t, store.Create(ctx, run))
	require.NoError(t, db.Exec(`UPDATE job_runs SET params = '{"n":1}', result = '{"rows":3}' WHERE id = ?`, run.ID).Error)

	got, err := store.Get(ctx, run.ID)
	require.Nil(t, err)
	assert.JSONEq(t, `{"n":1}`, string(got.Params))
	assert.JSONEq(t, `{"rows":3}`, string(got.Result))

	claimed, _, err := queue.Reserve(ctx, []string{core.DefaultQueue})
	require.Nil(t, err, "a run with params must not stop the poll")
	assert.Equal(t, run.ID, claimed.ID)
}

// The payload is stored as given. Parsing it here would turn one bad row into a
// poll that fails for every run, which is the bug this file guards against.
func TestRepoStore_payloadIsKeptVerbatim(t *testing.T) {
	db := newSQLite(t)
	require.Nil(t, jobstore.Migrate(db))
	store := jobstore.New(newApp(t, db))
	ctx := ctxT(t)

	for name, tc := range map[string]struct{ in, want json.RawMessage }{
		"none":          {nil, nil},
		"empty":         {json.RawMessage{}, nil},
		"null":          {json.RawMessage(`null`), json.RawMessage(`null`)},
		"html and thai": {json.RawMessage(`{ "q": "<b>ก&ข</b>" }`), json.RawMessage(`{ "q": "<b>ก&ข</b>" }`)},
		"not json":      {json.RawMessage(`oops`), json.RawMessage(`oops`)},
	} {
		t.Run(name, func(t *testing.T) {
			run := newRun("verbatim", func(r *core.JobRun) { r.Params, r.Result = tc.in, tc.in })
			require.Nil(t, store.Create(ctx, run))
			got, err := store.Get(ctx, run.ID)
			require.Nil(t, err)
			assert.Equal(t, tc.want, got.Params)
			assert.Equal(t, tc.want, got.Result)

			var nulls int64
			require.NoError(t, db.Model(&core.JobRun{}).Where("id = ? AND params IS NULL", run.ID).Count(&nulls).Error)
			assert.Equal(t, tc.want == nil, nulls == 1, "no payload is NULL, not an empty string jsonb would reject")
		})
	}
}
