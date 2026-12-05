package coretest_test

import (
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

// txServer mounts one route that writes two users in a DBTransaction opened on
// the request's IHTTPContext. ?mode= picks how fn ends: "" commits, "fail"
// returns a business error, "swallow" ignores a failed joined call.
func txServer(t *testing.T) (*coretest.Server, *atomic.Int32) {
	t.Helper()
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&user{}))
	var committed atomic.Int32
	srv.POST("/users", func(c core.IHTTPContext) error {
		mode := c.QueryParam("mode")
		if ierr := core.DBTransaction(c, func(ctx core.IContext) core.IError {
			if err := repository.New[user](ctx).Create(&user{Email: "a@b.co"}); err != nil {
				return err
			}
			core.AfterDBCommit(ctx, func(core.IContext) { committed.Add(1) })
			switch mode {
			case "fail":
				return core.New(http.StatusConflict, "EMAIL_TAKEN", "email taken")
			case "swallow":
				_ = core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
					if err := repository.New[user](ctx).Create(&user{Email: "half@b.co"}); err != nil {
						return err
					}
					return core.New(http.StatusUnprocessableEntity, "QUOTA_EXCEEDED", "quota exceeded")
				})
			}
			return repository.New[user](ctx).Create(&user{Email: "c@b.co"})
		}); ierr != nil {
			return ierr
		}
		return c.JSON(http.StatusCreated, map[string]string{"status": "ok"})
	})
	return srv, &committed
}

func countUsers(t *testing.T, srv *coretest.Server) int64 {
	t.Helper()
	n, err := repository.New[user](srv.Context()).Count()
	require.Nil(t, err)
	return n
}

func TestDBTransaction_overHTTP(t *testing.T) {
	t.Run("success commits", func(t *testing.T) {
		srv, committed := txServer(t)

		srv.Post("/users", nil).RequireStatus(http.StatusCreated)

		assert.EqualValues(t, 2, countUsers(t, srv), "both writes went through the request's transaction and must be committed")
		assert.EqualValues(t, 1, committed.Load(), "the after-commit callback must run once the request's transaction commits")
	})

	t.Run("business error reaches the client and rolls back", func(t *testing.T) {
		srv, committed := txServer(t)

		body := srv.Post("/users?mode=fail", nil).RequireStatus(http.StatusConflict).Error()

		assert.Equal(t, "EMAIL_TAKEN", body.Code, "the service's error must reach the client unchanged, not as a database error")
		assert.EqualValues(t, 0, countUsers(t, srv), "the write before the error must be rolled back")
		assert.Zero(t, committed.Load(), "a side effect must not happen for rows that were rolled back")
	})

	t.Run("swallowed joined error rolls back and reaches the client", func(t *testing.T) {
		srv, committed := txServer(t)

		body := srv.Post("/users?mode=swallow", nil).RequireStatus(http.StatusUnprocessableEntity).Error()

		assert.Equal(t, "QUOTA_EXCEEDED", body.Code, "fn returned nil, so the client can only learn why from the error the joined call failed with")
		assert.EqualValues(t, 0, countUsers(t, srv), "the joined call's half-written row must not commit behind a success fn never earned")
		assert.Zero(t, committed.Load(), "the transaction rolled back, so the callback must not run")
	})
}

func TestDBTransaction_inJob(t *testing.T) {
	always := core.LogAlways
	j := coretest.NewJob(t, coretest.WithAutoMigrate(&user{}))
	j.RegisterDef(core.JobDef{Name: "import", Logs: &always}, func(c core.ICronjobContext) error {
		var p struct{ Fail bool }
		if err := c.Params(&p); err != nil {
			return err
		}
		if ierr := core.DBTransaction(c, func(ctx core.IContext) core.IError {
			ctx.Log().Info("importing")
			if err := repository.New[user](ctx).Create(&user{Email: "job@b.co"}); err != nil {
				return err
			}
			if p.Fail {
				return core.New(http.StatusUnprocessableEntity, "BAD_ROW", "bad row")
			}
			return nil
		}); ierr != nil {
			return ierr
		}
		return nil
	})
	count := func() int64 {
		n, err := repository.New[user](j.Context()).Count()
		require.Nil(t, err)
		return n
	}

	failed := j.Run("import", map[string]bool{"Fail": true})
	require.Equal(t, core.RunFailed, failed.Status, "the business error must fail the run")
	assert.EqualValues(t, 0, count(), "a failed run's transaction must roll back its write")

	ok := j.Run("import", nil)
	require.Equal(t, core.RunSucceeded, ok.Status)
	assert.EqualValues(t, 1, count(), "a successful run's transaction must commit")

	logs, err := j.Runner().Logs(j.Context(), ok.ID, 0, 100)
	require.Nil(t, err)
	var line *core.JobLog
	for i := range logs {
		if logs[i].Message == "importing" {
			line = &logs[i]
		}
	}
	require.NotNil(t, line, "a line logged inside the transaction must still reach the run's captured log, or the job's own logger was lost")
	assert.NotEmpty(t, line.Attrs["tx_id"], "the captured line must name the transaction it was written in")
}
