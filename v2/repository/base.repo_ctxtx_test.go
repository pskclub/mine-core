package repository_test

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
)

var errBusiness = core.New(http.StatusBadRequest, "BUSINESS_RULE", "rejected")

// A repository built from the DBTransaction closure ctx must write through the
// transaction: if it grabbed a pooled connection instead, the Create would
// commit on its own and survive the rollback.
func TestRepo_NewInsideDBTransactionJoins(t *testing.T) {
	ctx := newCtxWith(t, &Order{})

	err := core.DBTransaction(ctx, func(txCtx core.IContext) core.IError {
		require.Nil(t, repository.New[Order](txCtx).Create(&Order{UserID: 1, Total: 10}))
		return errBusiness
	})
	require.NotNil(t, err)

	n, cerr := repository.New[Order](ctx).Count()
	require.Nil(t, cerr)
	assert.Equal(t, int64(0), n, "the repository joined the transaction, so the rollback removed its write")
}

// Repo.Transaction inside DBTransaction must open a savepoint, not a second
// transaction: its failure undoes only its own work, and the outer write made
// before it still commits.
func TestRepo_TransactionInsideDBTransactionIsSavepoint(t *testing.T) {
	ctx := newCtxWith(t, &Order{})

	err := core.DBTransaction(ctx, func(txCtx core.IContext) core.IError {
		require.Nil(t, repository.New[Order](txCtx).Create(&Order{UserID: 1, Total: 10}))

		inner := repository.New[Order](txCtx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&Order{UserID: 2, Total: 20}).Error; err != nil {
				return err
			}
			return errBusiness
		})
		require.NotNil(t, inner, "the callback's error comes back from Transaction")
		return nil
	})
	require.Nil(t, err)

	orders, ferr := repository.New[Order](ctx).FindAll()
	require.Nil(t, ferr)
	require.Len(t, orders, 1, "only the write outside the savepoint survives")
	assert.Equal(t, uint(1), orders[0].UserID, "the savepoint rolled back the inner order, not the outer one")
}

// The case that tells a savepoint from a separate transaction: the inner work
// succeeds, then the outer one fails. A savepoint is released into the outer
// transaction and dies with it; a separate transaction would already have
// committed the inner order. File-backed on purpose — on ":memory:" a second
// pooled connection is a different empty database, which would fail the inner
// write for the wrong reason.
func TestRepo_TransactionInsideDBTransactionRollsBackWithOuter(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "tx.db")), &gorm.Config{TranslateError: true})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Order{}))
	t.Cleanup(func() {
		if sqlDB, cerr := db.DB(); cerr == nil {
			_ = sqlDB.Close() // release the file before TempDir removes it
		}
	})
	t.Setenv("APP_ENV", "test")
	t.Setenv("APP_SERVICE", "test")
	env, err := core.NewEnvPath(t.TempDir())
	require.NoError(t, err)
	app, err := core.NewApp(env, core.WithSQL("default", db))
	require.NoError(t, err)
	ctx := app.NewContext(context.Background())

	derr := core.DBTransaction(ctx, func(txCtx core.IContext) core.IError {
		inner := repository.New[Order](txCtx).Transaction(func(tx *gorm.DB) error {
			return tx.Create(&Order{UserID: 1, Total: 10}).Error
		})
		require.Nil(t, inner, "the inner write succeeded")
		return errBusiness
	})
	require.NotNil(t, derr)

	n, cerr := repository.New[Order](ctx).Count()
	require.Nil(t, cerr)
	assert.Equal(t, int64(0), n, "a savepoint is undone with the outer transaction; a separate one would have committed the order")
}
