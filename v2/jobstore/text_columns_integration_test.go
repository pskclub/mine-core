//go:build integration

package jobstore_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/jobstore"
)

// Each test gets a schema (postgres) or a database (mysql) of its own, because
// these alter the tables other tests in this package share.
//
//	TEST_DATABASE_URL='postgres://user:pass@127.0.0.1:5432/db?sslmode=disable' \
//	TEST_MYSQL_URL='root:pass@tcp(127.0.0.1:3306)/db?parseTime=true' \
//	go test --tags=integration ./jobstore
func scratchPostgres(t *testing.T, params ...string) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	admin := openGorm(t, postgres.Open(dsn))
	schema := scratchName()
	require.NoError(t, admin.Exec(fmt.Sprintf(`CREATE SCHEMA %q`, schema)).Error)
	t.Cleanup(func() { admin.Exec(fmt.Sprintf(`DROP SCHEMA %q CASCADE`, schema)) })

	u, err := url.Parse(dsn)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", schema)
	for i := 0; i+1 < len(params); i += 2 {
		q.Set(params[i], params[i+1])
	}
	u.RawQuery = q.Encode()
	return openGorm(t, postgres.Open(u.String()))
}

func scratchMySQL(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_MYSQL_URL")
	if dsn == "" {
		t.Skip("TEST_MYSQL_URL not set")
	}
	base, query, _ := strings.Cut(dsn, "?")
	slash := strings.LastIndex(base, "/")
	require.GreaterOrEqual(t, slash, 0, "TEST_MYSQL_URL must name a database: user:pass@tcp(host:port)/db")

	admin := openGorm(t, mysql.Open(dsn))
	name := scratchName()
	require.NoError(t, admin.Exec(fmt.Sprintf("CREATE DATABASE `%s`", name)).Error)
	t.Cleanup(func() { admin.Exec(fmt.Sprintf("DROP DATABASE `%s`", name)) })
	return openGorm(t, mysql.Open(base[:slash+1]+name+"?"+query))
}

func scratchName() string { return "test_" + strings.ReplaceAll(uuid.NewString(), "-", "") }

func openGorm(t *testing.T, d gorm.Dialector) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(d, &gorm.Config{TranslateError: true})
	require.NoError(t, err)
	t.Cleanup(func() {
		if sqlDB, cerr := db.DB(); cerr == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

// columnType is the type of a job_runs column as the database reports it.
func columnType(t *testing.T, db *gorm.DB, table, column string) string {
	t.Helper()
	types, err := db.Migrator().ColumnTypes(table)
	require.NoError(t, err)
	for _, c := range types {
		if c.Name() == column {
			return strings.ToLower(c.DatabaseTypeName())
		}
	}
	t.Fatalf("%s.%s does not exist", table, column)
	return ""
}

var textColumnEngines = []struct {
	name  string
	open  func(t *testing.T) *gorm.DB
	alter func(column, typ string) string
	types []string // "text" is what Migrate creates, the rest are a service's own DDL
}{
	{
		name: "postgres", types: []string{"text", "json", "jsonb"},
		open: func(t *testing.T) *gorm.DB { return scratchPostgres(t) },
		alter: func(c, typ string) string {
			return fmt.Sprintf("ALTER TABLE job_runs ALTER COLUMN %s TYPE %s USING %s::%s", c, typ, c, typ)
		},
	},
	{
		// what a service behind pgbouncer runs with; a []byte is sent as bytea here
		name: "postgres simple protocol", types: []string{"text", "json", "jsonb"},
		open: func(t *testing.T) *gorm.DB {
			return scratchPostgres(t, "default_query_exec_mode", "simple_protocol")
		},
		alter: func(c, typ string) string {
			return fmt.Sprintf("ALTER TABLE job_runs ALTER COLUMN %s TYPE %s USING %s::%s", c, typ, c, typ)
		},
	},
	{
		name: "mysql", types: []string{"text", "longtext", "json"},
		open:  scratchMySQL,
		alter: func(c, typ string) string { return fmt.Sprintf("ALTER TABLE job_runs MODIFY COLUMN %s %s", c, typ) },
	},
}

// A run with params goes through a whole life, trigger to result, whatever type
// the service gave the columns, and Migrate at the next boot leaves them alone.
func TestDurable_textColumnTypes(t *testing.T) {
	for _, e := range textColumnEngines {
		for _, typ := range e.types {
			t.Run(e.name+"/"+typ, func(t *testing.T) {
				db := e.open(t)
				require.Nil(t, jobstore.Migrate(db))
				if typ != "text" {
					for _, c := range []string{"params", "result", "error"} {
						require.NoError(t, db.Exec(e.alter(c, typ)).Error)
					}
				}
				app := newApp(t, db)
				ctx := ctxT(t)

				type params struct {
					N int `json:"n"`
				}
				reg := core.NewJobRegistry()
				require.Nil(t, core.RegisterJob(reg, core.JobDef{Name: "sum"},
					func(c core.ICronjobContext, p params) error {
						if p.N == 0 {
							return core.New(400, "NO_N", "n is required")
						}
						c.SetResult(map[string]int{"double": p.N * 2})
						return nil
					}))
				runner := newDurableRunner(t, app, reg)

				// queued before any worker starts, so they are read by the poll
				bad, err := runner.Trigger(ctx, "sum", params{})
				require.Nil(t, err)
				good, err := runner.Trigger(ctx, "sum", params{N: 21})
				require.Nil(t, err)
				runner.Start()

				done := waitRun(t, runner, good.ID)
				assert.Equal(t, core.RunSucceeded, done.Status)
				assert.JSONEq(t, `{"n":21}`, string(done.Params))
				assert.JSONEq(t, `{"double":42}`, string(done.Result))

				failed := waitRun(t, runner, bad.ID)
				assert.Equal(t, core.RunFailed, failed.Status)
				require.NotNil(t, failed.Error)
				assert.Equal(t, "NO_N", failed.Error.Code)

				page, err := runner.Runs(ctx, core.JobRunFilter{JobName: "sum"})
				require.Nil(t, err)
				assert.Len(t, page.Items, 2)

				require.Nil(t, jobstore.Migrate(db))
				for _, c := range []string{"params", "result", "error"} {
					assert.Equal(t, typ, columnType(t, db, "job_runs", c),
						"the type belongs to the service's migrations, not to Migrate")
				}
				again, err := runner.Run(ctx, good.ID)
				require.Nil(t, err)
				assert.JSONEq(t, `{"double":42}`, string(again.Result))
			})
		}
	}
}

// Changing a column type makes postgres copy the table under an exclusive lock.
// relfilenode is the file the table lives in, so it changes when that happens.
func TestMigrate_neverRewritesAnExistingTable(t *testing.T) {
	for _, typ := range []string{"text", "jsonb"} {
		t.Run(typ, func(t *testing.T) {
			db := scratchPostgres(t)
			require.Nil(t, jobstore.Migrate(db))
			for _, c := range []string{"params", "result"} {
				require.NoError(t, db.Exec(textColumnEngines[0].alter(c, typ)).Error)
			}
			fileOf := func() (n int64) {
				require.NoError(t, db.Raw("SELECT pg_relation_filenode('job_runs')").Scan(&n).Error)
				return n
			}
			before := fileOf()

			require.Nil(t, jobstore.Migrate(db))
			assert.Equal(t, before, fileOf(), "a boot-time Migrate must not lock and copy job_runs")
		})
	}
}

// Keeping text columns must not cost Migrate its job: what an older table lacks
// is still added.
func TestMigrate_stillAddsWhatIsMissing(t *testing.T) {
	db := scratchPostgres(t)
	opts := jobstore.WithTables("ops_runs", "ops_logs")
	require.Nil(t, jobstore.Migrate(db, opts))
	require.NoError(t, db.Exec(`ALTER TABLE ops_runs DROP COLUMN result, DROP COLUMN replay_of,
		ALTER COLUMN params TYPE jsonb USING params::jsonb, ALTER COLUMN queue TYPE varchar(8)`).Error)
	require.NoError(t, db.Exec(`DROP INDEX idx_job_runs_status_sched`).Error)

	require.Nil(t, jobstore.Migrate(db, opts))

	assert.Equal(t, "text", columnType(t, db, "ops_runs", "result"))
	assert.Equal(t, "varchar", columnType(t, db, "ops_runs", "replay_of"))
	assert.Equal(t, "jsonb", columnType(t, db, "ops_runs", "params"))
	assert.True(t, db.Migrator().HasIndex("ops_runs", "idx_job_runs_status_sched"))
	var size int
	require.NoError(t, db.Raw(`SELECT character_maximum_length FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'ops_runs' AND column_name = 'queue'`).Scan(&size).Error)
	assert.Equal(t, 64, size, "other columns still follow the model")
}

// One row that is not JSON fails its own run. Before, it would have to be found
// and deleted by hand before any worker could claim anything again.
func TestDurable_badPayloadDoesNotStopTheQueue(t *testing.T) {
	db := scratchPostgres(t)
	require.Nil(t, jobstore.Migrate(db))
	app := newApp(t, db)
	ctx := ctxT(t)
	store := jobstore.New(app)
	queue := jobstore.NewQueue(app, jobstore.WithPollInterval(20*time.Millisecond))
	t.Cleanup(func() { _ = queue.Close() })

	broken := newRun("mixed", func(r *core.JobRun) {
		r.Params = json.RawMessage(`{"cut`)
		r.ScheduledAt = r.ScheduledAt.Add(-time.Minute)
	})
	fine := newRun("mixed", func(r *core.JobRun) { r.Params = json.RawMessage(`{"n":1}`) })
	require.Nil(t, store.Create(ctx, broken))
	require.Nil(t, store.Create(ctx, fine))

	for _, want := range []string{broken.ID, fine.ID} {
		got, _, err := queue.Reserve(ctx, nil)
		require.Nil(t, err)
		assert.Equal(t, want, got.ID)
	}
}
