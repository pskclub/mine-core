//go:build integration

package jobstore_test

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/jobstore"
)

// postgresApp is skipped without TEST_DATABASE_URL: sqlite accepts SQL postgres
// rejects, so a transaction test on it proves less than on the engine services
// run. Cleanup is scoped to jobName, the one job a test created, because the
// database may be shared with other tests or a developer's data.
func postgresApp(t *testing.T, jobName string) *core.App {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := gorm.Open(postgres.Open(url), &gorm.Config{TranslateError: true})
	require.NoError(t, err)
	require.Nil(t, jobstore.Migrate(db))
	t.Cleanup(func() {
		db.Exec("DELETE FROM job_run_logs WHERE run_id IN (SELECT id FROM job_runs WHERE job_name = ?)", jobName)
		db.Exec("DELETE FROM job_runs WHERE job_name = ?", jobName)
		if sqlDB, cerr := db.DB(); cerr == nil {
			_ = sqlDB.Close()
		}
	})
	return newApp(t, db)
}

// The runner is deliberately never started: the question is what Trigger left
// in the table, not whether a worker ran it.
func txRunner(t *testing.T, app *core.App, jobName string) *core.JobRunner {
	t.Helper()
	reg := core.NewJobRegistry()
	require.NoError(t, reg.Register(core.JobDef{Name: jobName},
		func(c core.ICronjobContext) error { return nil }))
	return core.NewJobRunner(app, reg,
		core.WithJobStore(jobstore.New(app)),
		core.WithJobQueue(jobstore.NewQueue(app, jobstore.WithPollInterval(20*time.Millisecond))),
	)
}

func TestRepoStore_triggerInRolledBackTxLeavesNoRun(t *testing.T) {
	const name = "ctxtx-rolled-back"
	app := postgresApp(t, name)
	r := txRunner(t, app, name)
	ctx := app.NewContext(ctxT(t))

	err := core.DBTransaction(ctx, func(txCtx core.IContext) core.IError {
		_, terr := r.Trigger(txCtx, name, nil)
		require.Nil(t, terr)
		return core.New(400, "BUSINESS_RULE", "rejected")
	})
	require.NotNil(t, err)

	page, lerr := r.Store().List(ctx, core.JobRunFilter{JobName: name})
	require.Nil(t, lerr)
	assert.Empty(t, page.Items, "the run row was written in the transaction, so the rollback removed it")
}

func TestRepoStore_triggerInCommittedTxLeavesQueuedRun(t *testing.T) {
	const name = "ctxtx-committed"
	app := postgresApp(t, name)
	r := txRunner(t, app, name)
	ctx := app.NewContext(ctxT(t))

	var id string
	err := core.DBTransaction(ctx, func(txCtx core.IContext) core.IError {
		run, terr := r.Trigger(txCtx, name, nil)
		require.Nil(t, terr)
		id = run.ID
		return nil
	})
	require.Nil(t, err)

	run, gerr := r.Store().Get(ctx, id)
	require.Nil(t, gerr)
	assert.Equal(t, core.RunQueued, run.Status, "the commit made the run visible, still waiting for a worker")
}
