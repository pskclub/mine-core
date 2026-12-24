package repository_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/pskclub/mine-core/v2/repository"
)

// CI has neither server, so this holds the statement each one is sent: "excluded"
// does not exist on MySQL, and VALUES() does not exist on postgres. That the
// servers accept them is what the suite in shared_writes_test.go shows.
func TestUpsert_statementPerDialect(t *testing.T) {
	rule := repository.OnConflict("scope", "key").
		Update("value").
		KeepIfNull("note").
		Set("hits", gorm.Expr("? + ?", repository.Stored("hits"), repository.Incoming("hits")))

	assert.Contains(t, upsertSQL(t, postgres.New(postgres.Config{Conn: noConn{}}), rule),
		`ON CONFLICT ("scope","key") DO UPDATE SET "value"="excluded"."value",`+
			`"note"=COALESCE("excluded"."note", "settings"."note"),`+
			`"hits"="settings"."hits" + "excluded"."hits",`+
			`"updated_at"="excluded"."updated_at"`)

	assert.Contains(t, upsertSQL(t, mysql.New(mysql.Config{Conn: noConn{}, SkipInitializeWithVersion: true}), rule),
		"ON DUPLICATE KEY UPDATE `value`=VALUES(`value`),"+
			"`note`=COALESCE(VALUES(`note`), `settings`.`note`),"+
			"`hits`=`settings`.`hits` + VALUES(`hits`),"+
			"`updated_at`=VALUES(`updated_at`)")
}

// A rule kept in a variable is used by several writers; one adding to it must
// not change it for the others.
func TestConflict_isCopyOnWrite(t *testing.T) {
	base := repository.OnConflict("scope", "key").Update("value")
	_ = base.Update("note")
	_ = base.Set("value", "x")

	got := upsertSQL(t, postgres.New(postgres.Config{Conn: noConn{}}), base)
	assert.Contains(t, got, `DO UPDATE SET "value"="excluded"."value","updated_at"="excluded"."updated_at"`)
}

func upsertSQL(t *testing.T, dial gorm.Dialector, rule repository.Conflict) string {
	t.Helper()
	db, err := gorm.Open(dial, &gorm.Config{DryRun: true, SkipDefaultTransaction: true, DisableAutomaticPing: true})
	require.NoError(t, err)
	var got string
	require.NoError(t, db.Callback().Create().After("gorm:create").Register("test:sql", func(tx *gorm.DB) {
		got = tx.Statement.SQL.String()
	}))
	ctx := newCtx(t)
	require.Nil(t, repository.NewWithDB[Setting](ctx, db).Upsert(&Setting{ID: "a", Scope: "app", Key: "theme"}, rule))
	return got
}

// noConn is a pool for a dry run, which never uses it.
type noConn struct{}

func (noConn) PrepareContext(context.Context, string) (*sql.Stmt, error) { return nil, sql.ErrConnDone }
func (noConn) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return nil, sql.ErrConnDone
}
func (noConn) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, sql.ErrConnDone
}
func (noConn) QueryRowContext(context.Context, string, ...any) *sql.Row { return nil }
