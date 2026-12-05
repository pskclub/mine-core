//go:build integration

package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// MySQL is not in CI, yet it is where PrepareStmt breaks savepoints: it cannot
// prepare SAVEPOINT (error 1295), which sqlite and postgres both accept.
//
//	TEST_MYSQL_URL='root:pass@tcp(127.0.0.1:3306)/db?parseTime=true' go test --tags=integration -run MySQL .
func newMySQLTxApp(t *testing.T, prepareStmt bool) (*App, IContext) {
	t.Helper()
	dsn := os.Getenv("TEST_MYSQL_URL")
	if dsn == "" {
		t.Skip("TEST_MYSQL_URL not set")
	}
	cfg := &gorm.Config{TranslateError: true, SkipDefaultTransaction: true, Logger: gormlogger.Discard}

	// a database per test, as the postgres tests use a schema: leftovers from a
	// crashed run cannot be seen. The DSN is spliced by hand rather than parsed so
	// the test needs no direct go-sql-driver import (go.mod lists it indirect).
	slash := strings.LastIndex(dsn, "/")
	require.GreaterOrEqual(t, slash, 0, "TEST_MYSQL_URL must name a database: user:pass@tcp(host:port)/db")
	query := ""
	if q := strings.Index(dsn[slash:], "?"); q >= 0 {
		query = dsn[slash+q:]
	}
	name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	admin, err := gorm.Open(mysql.Open(dsn), cfg)
	require.NoError(t, err, "mysql must be reachable at TEST_MYSQL_URL")
	require.NoError(t, admin.Exec(fmt.Sprintf("CREATE DATABASE `%s`", name)).Error)
	cfg.PrepareStmt = prepareStmt
	db, err := gorm.Open(mysql.Open(dsn[:slash+1]+name+query), cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		admin.Exec(fmt.Sprintf("DROP DATABASE `%s`", name))
		for _, g := range []*gorm.DB{db, admin} {
			if s, err := g.DB(); err == nil {
				_ = s.Close()
			}
		}
	})
	require.NoError(t, db.AutoMigrate(&txRow{}))

	e := mustEnv(t, map[string]string{"ENV": "test"})
	app, ierr := NewApp(e, WithLogger(NewLoggerTo(io.Discard, e)), WithSQL("default", db))
	require.Nil(t, ierr)
	return app, app.NewContext(context.Background())
}

func TestDBSavepoint_mySQL(t *testing.T) {
	for _, prepare := range []bool{false, true} {
		t.Run(fmt.Sprintf("PrepareStmt=%v", prepare), func(t *testing.T) {
			app, ctx := newMySQLTxApp(t, prepare)
			var released, rolledBack IError

			err := DBTransaction(ctx, func(ctx IContext) IError {
				require.NoError(t, ctx.DB().Create(&txRow{Name: "A"}).Error)
				released = DBSavepoint(ctx, func(ctx IContext) IError {
					require.NoError(t, ctx.DB().Create(&txRow{Name: "B"}).Error)
					return nil
				})
				rolledBack = DBSavepoint(ctx, func(ctx IContext) IError {
					require.NoError(t, ctx.DB().Create(&txRow{Name: "C"}).Error)
					return New(409, "SP", "")
				})
				return nil
			})

			// a savepoint statement MySQL refused to prepare would come back here as
			// DATABASE_ERROR and doom the whole transaction
			assert.Nil(t, released, "SAVEPOINT and RELEASE must succeed on MySQL; cause: %v", causeOf(released))
			require.NotNil(t, rolledBack)
			assert.Equal(t, "SP", rolledBack.GetCode(), "the savepoint's own error must come back, not a failed ROLLBACK TO")
			assert.Nil(t, err, "a contained failure must not doom the outer transaction")
			assert.Equal(t, []string{"A", "B"}, txRowNames(t, app), "the released savepoint commits with the outer write; the rolled-back one is undone")
		})
	}
}

// causeOf is the driver error behind a DATABASE_ERROR, for a failure message
// that says which statement MySQL refused (1295 is "cannot prepare").
func causeOf(e IError) error {
	if isNilIError(e) {
		return nil
	}
	return errors.Unwrap(e)
}

func TestDBTransaction_mySQLNestedJoins(t *testing.T) {
	t.Run("commits together", func(t *testing.T) {
		app, ctx := newMySQLTxApp(t, false)

		err := DBTransaction(ctx, func(ctx IContext) IError {
			require.NoError(t, ctx.DB().Create(&txRow{Name: "outer"}).Error)
			return DBTransaction(ctx, func(ctx IContext) IError {
				require.NoError(t, ctx.DB().Create(&txRow{Name: "inner"}).Error)
				return nil
			})
		})

		require.Nil(t, err)
		assert.Equal(t, []string{"outer", "inner"}, txRowNames(t, app))
	})

	t.Run("inner failure rolls back all", func(t *testing.T) {
		app, ctx := newMySQLTxApp(t, false)

		err := DBTransaction(ctx, func(ctx IContext) IError {
			require.NoError(t, ctx.DB().Create(&txRow{Name: "outer"}).Error)
			_ = DBTransaction(ctx, func(ctx IContext) IError {
				require.NoError(t, ctx.DB().Create(&txRow{Name: "inner"}).Error)
				return New(400, "INNER", "")
			})
			return nil
		})

		require.NotNil(t, err)
		assert.Equal(t, "INNER", err.GetCode(), "a swallowed joined failure must still roll back the one transaction")
		assert.Empty(t, txRowNames(t, app), "joining means no savepoint: the outer write goes with the inner one")
	})
}
