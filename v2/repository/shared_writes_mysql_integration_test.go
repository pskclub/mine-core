//go:build integration

package repository_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
)

// The same suite on MySQL, which has its own upsert, its own idea of an affected
// row, and constraint names only in its messages. The connection comes from
// NewDatabase, since that is what keeps the driver's error.
//
//	TEST_MYSQL_URL='root:pass@tcp(127.0.0.1:3306)/db?parseTime=true' go test --tags=integration -run MySQL ./repository
func TestSharedWrites_MySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_URL")
	if dsn == "" {
		t.Skip("TEST_MYSQL_URL not set")
	}
	base, query, _ := strings.Cut(dsn, "?")
	slash := strings.LastIndex(base, "/")
	require.GreaterOrEqual(t, slash, 0, "TEST_MYSQL_URL must name a database: user:pass@tcp(host:port)/db")

	runSharedWrites(t, func(t *testing.T) core.IContext {
		admin := openMySQL(t, dsn)
		name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		require.NoError(t, admin.DB().Exec(fmt.Sprintf("CREATE DATABASE `%s`", name)).Error)
		t.Cleanup(func() { admin.DB().Exec(fmt.Sprintf("DROP DATABASE `%s`", name)) })

		ctx := openMySQL(t, base[:slash+1]+name+"?"+query)
		require.NoError(t, ctx.DB().AutoMigrate(sharedModels...))
		return ctx
	})
}

func openMySQL(t *testing.T, dsn string) core.IContext {
	t.Helper()
	t.Setenv("APP_ENV", "test")
	t.Setenv("APP_SERVICE", "test")
	t.Setenv("APP_DB_DRIVER", core.DriverMySQL)
	t.Setenv("APP_DB_CONNECTION_STRING", dsn)
	env, err := core.NewEnvPath(t.TempDir())
	require.NoError(t, err)
	db, ierr := core.NewDatabase(env)
	require.Nil(t, ierr)
	app, aerr := core.NewApp(env, core.WithSQL("default", db))
	require.Nil(t, aerr)
	return app.NewContext(t.Context(), core.ModeTest)
}
