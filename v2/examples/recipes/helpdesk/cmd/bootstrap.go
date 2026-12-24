// Package cmd assembles the service and starts it. It is the only package that
// imports every module.
package cmd

import (
	"context"
	"net/http"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/models"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/account"
	"github.com/pskclub/mine-core/v2/jobstore"
)

const minSecretLength = 32

// Bootstrap reads the configuration and opens what it names. A dev process may
// leave the outside world out and gets it in memory; anywhere else a missing
// piece stops the boot, because the alternative is losing data quietly.
func Bootstrap() (*core.App, core.IError) {
	env, err := core.NewEnv()
	if err != nil {
		return nil, err
	}
	cfg := env.Config()
	if len(cfg.JWTSecret) < minSecretLength {
		return nil, invalidConfig("JWT_SECRET must be at least 32 characters")
	}

	db, err := openDatabase(env)
	if err != nil {
		return nil, err
	}
	opts := []core.Option{core.WithSQL("default", db)}

	cache := core.NewMemoryCache() // enough for one replica; set CACHE_* for more
	if cfg.CacheHost != "" || cfg.CacheConnectionString != "" {
		if cache, err = core.NewCache(env); err != nil {
			return nil, err
		}
	}
	opts = append(opts, core.WithCache("default", cache))

	files, mailer := core.NewMemoryStorage(), core.NewMemoryMailer()
	if cfg.S3Bucket != "" || !env.IsDev() {
		if files, err = core.NewStorage(env); err != nil {
			return nil, err
		}
	}
	if cfg.EmailServer != "" || !env.IsDev() {
		if mailer, err = core.NewMailer(env); err != nil {
			return nil, err
		}
	}
	opts = append(opts, core.WithStorage(files), core.WithMailer(mailer))

	app, err := core.NewApp(env, opts...)
	if err != nil {
		return nil, err
	}
	return app, ensureStaff(app)
}

func openDatabase(env core.IENV) (*gorm.DB, core.IError) {
	cfg := env.Config()
	if cfg.DBConnectionString != "" || cfg.DBHost != "" {
		db, err := core.NewDatabase(env,
			core.WithMaxOpenConns(20),
			core.WithConnMaxLifetime(time.Hour),
			// a failed INSERT is logged with its values, and accounts holds emails
			// and password hashes
			core.WithDBLogValues(false),
		)
		if err != nil || !env.Bool("db_auto_migrate") {
			return db, err
		}
		return db, Migrate(db)
	}
	if !env.IsDev() {
		return nil, invalidConfig("DB_CONNECTION_STRING is required when ENV is not dev")
	}

	db, oErr := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger:         core.NewGormLogger(core.NewLogger(env), gormlogger.Warn, 0),
		TranslateError: true, // as core.NewDatabase does: a duplicate is a 409
	})
	if oErr != nil {
		return nil, core.Wrap(oErr, "open sqlite")
	}
	return db, Migrate(OneConnection(db))
}

// OneConnection is for sqlite in memory, where every connection is a database of
// its own: a second one in the pool would not find a single table.
func OneConnection(db *gorm.DB) *gorm.DB {
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	return db
}

// Migrate creates the tables from the models, which is right for a try-out and a
// test. A deployed database gets reviewed migrations instead.
func Migrate(db *gorm.DB) core.IError {
	if err := db.AutoMigrate(models.All()...); err != nil {
		return core.Wrap(err, "migrate")
	}
	return jobstore.Migrate(db)
}

// ensureStaff creates the first staff account. There is no route for it: an
// endpoint that hands out staff accounts is the first thing to be found.
func ensureStaff(app *core.App) core.IError {
	email, password := app.ENV().String("staff_email"), app.ENV().String("staff_password")
	if email == "" || password == "" {
		return nil
	}
	ctx := app.NewContext(context.Background())
	return account.NewAccountService(ctx).EnsureStaff(&account.StaffPayload{
		Email: email, FullName: "Staff", Password: password,
	})
}

func invalidConfig(message string) core.IError {
	return core.New(http.StatusInternalServerError, "INVALID_CONFIG", message)
}
