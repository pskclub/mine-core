package cmd

import (
	"fmt"
	"strings"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/devtools"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/consts"
	"github.com/pskclub/mine-core/v2/jobstore"
)

// Service is everything a role picks from. The tests build it with the same
// function, so a module wired wrong fails there first.
type Service struct {
	App     *core.App
	Modules *core.ModuleSet
	Runner  *core.JobRunner
	HTTP    *core.Server
}

// #region build
func Build(app *core.App) (*Service, core.IError) {
	poll := time.Duration(app.ENV().Int("job_poll_ms")) * time.Millisecond
	if poll <= 0 {
		poll = jobstore.DefaultPollInterval
	}
	// runs live in the database: an api process queues a mail in the transaction
	// of its request, and a worker in another process picks it up
	runner := core.NewJobRunner(app, core.NewJobRegistry(),
		core.WithJobStore(jobstore.New(app)),
		core.WithJobQueue(jobstore.NewQueue(app, jobstore.WithPollInterval(poll))),
	)

	mods, err := Modules(runner)
	if err != nil {
		return nil, err
	}
	// RunModules would do this too, but only in a role that runs jobs, and an api
	// that does not know a job cannot trigger it
	if err := mods.MountJobs(runner.Registry()); err != nil {
		return nil, err
	}

	e, err := newHTTP(app, mods, runner)
	if err != nil {
		return nil, err
	}
	return &Service{App: app, Modules: mods, Runner: runner, HTTP: e}, nil
}

func newHTTP(app *core.App, mods *core.ModuleSet, runner *core.JobRunner) (*core.Server, core.IError) {
	e := core.NewHTTPServer(app, &core.HTTPOptions{AllowOrigins: origins(app.ENV())})
	e.Use(core.SecureHeaders())

	core.RegisterHealthRoutes(e, core.HealthOptions{Checks: mods.HealthChecks()})
	// before the modules: their routes ask the App for it by name
	app.RegisterAuth("default", core.NewJWTAuth(app.Config().JWTSecret))
	mods.MountHTTP(e)

	// the panel shows configuration and job parameters, so it exists in dev only
	if app.ENV().IsDev() {
		if err := devtools.Mount(e, devtools.Options{Modules: mods, Runner: runner, AllowWrite: true}); err != nil {
			return nil, err
		}
	}
	return e, nil
}

// #endregion build

// origins is the web app's own address outside dev, where "*" stops being handy.
func origins(env core.IENV) []string {
	if url := env.String("public_url"); url != "" && !env.IsDev() {
		return []string{url}
	}
	return []string{"*"}
}

// #region run
// Run starts what APP_ROLE asks for and blocks until the process is told to
// stop. The Runner owns the order of the shutdown.
func Run(app *core.App) error {
	svc, err := Build(app)
	if err != nil {
		return err
	}

	role := strings.ToLower(strings.TrimSpace(app.ENV().String("role")))
	if role == "" {
		role = consts.ProcessAPI // the one that is safe to run many of
	}

	opts := []core.RunnerOption{
		core.RunModules(svc.Modules),
		core.WithDrainTimeout(20 * time.Second), // below Kubernetes' 30s grace period
	}
	switch role {
	case consts.ProcessAPI, consts.ProcessWorker, consts.ProcessAll:
	default:
		return fmt.Errorf("APP_ROLE=%q is not one of api, worker, all", role)
	}
	if role != consts.ProcessWorker {
		opts = append(opts, core.RunHTTP(svc.HTTP))
	}
	if role != consts.ProcessAPI {
		sc, err := core.NewScheduler(app, svc.Runner)
		if err != nil {
			return err
		}
		opts = append(opts, core.RunScheduler(sc), core.RunJobs(svc.Runner))
	}
	return core.NewRunner(app, opts...).Run()
}

// #endregion run
