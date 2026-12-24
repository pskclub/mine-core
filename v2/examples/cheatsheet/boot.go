package cheatsheet

import (
	core "github.com/pskclub/mine-core/v2"
)

// #region main
// Serve is all that main() does: read the config, connect, wire, run.
func Serve() error {
	env, err := core.NewEnv() // .env (DB_HOST), overridden by the environment (APP_DB_HOST)
	if err != nil {
		return err
	}
	db, err := core.NewDatabase(env)
	if err != nil {
		return err
	}
	cache, err := core.NewCache(env)
	if err != nil {
		return err
	}
	app, err := core.NewApp(env, core.WithSQL("default", db), core.WithCache("default", cache))
	if err != nil {
		return err
	}

	e := core.NewHTTPServer(app, &core.HTTPOptions{AllowOrigins: []string{"https://app.example.com"}})
	core.RegisterHealthRoutes(e) // /healthz and /readyz
	auth := core.NewJWTAuth(env.Config().JWTSecret)
	Routes(e, auth)

	jobs := core.NewJobRunner(app, core.NewJobRegistry()) // in memory; package jobstore keeps runs in SQL
	if err := RegisterJobs(jobs.Registry()); err != nil {
		return err
	}
	schedule, err := core.NewScheduler(app, jobs)
	if err != nil {
		return err
	}
	// Run blocks until SIGTERM, then drains HTTP and jobs before it closes the pools
	return core.NewRunner(app, core.RunHTTP(e), core.RunJobs(jobs), core.RunScheduler(schedule)).Run()
}

// #endregion main
