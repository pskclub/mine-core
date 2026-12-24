# mine-core v2: rules for coding agents

You are working in a Go service built on **mine-core v2** (`github.com/pskclub/mine-core/v2`), a framework over
Echo v5, GORM, the MongoDB driver, go-redis and RabbitMQ. Your training data most likely does not know its API.
**Look up every signature you are not copying from this file. Do not guess one from Echo, Gin or mine-core v1.**

## Check first

1. `grep mine-core go.mod`. A path ending in `/v2` means this file applies. Without `/v2` the service is on v1, whose API
   is different: read `go doc github.com/pskclub/mine-core` instead, and never mix the two in one service.
   `Affected`, `Upsert`, `CreateIfNotExists`, `UniqueViolation`, `DefaultOrder`, `RegisterAuth`, `Provide` came in v2.5. On an older
   version ask before upgrading, or do it by hand: `.DB()` with `RowsAffected`, and `opts.OrderBy` when it is empty.
2. Read the service's own `AGENTS.md`, `CLAUDE.md` and one existing module. Where they differ from this file, they win.

## Look things up

| Need | Where |
|---|---|
| Everything common on one page | https://pskclub.github.io/mine-core/v2/cheatsheet.md |
| A complete, tested solution to a task like yours | https://pskclub.github.io/mine-core/v2/recipes/index.md |
| An exact signature, struct field or constant | https://pskclub.github.io/mine-core/v2/api/index.md |
| What an error code means and how to fix it | https://pskclub.github.io/mine-core/v2/error-codes.md |
| Every page of the site | https://pskclub.github.io/mine-core/llms.txt |

Every page of the site is also plain Markdown: put `.md` where the address ends in `.html` or in nothing.
Offline, and always the exact version in `go.mod`:

```sh
CORE=$(go list -m -f '{{.Dir}}' github.com/pskclub/mine-core/v2)
ls $CORE/docs $CORE/examples/recipes            # guides, and one directory per recipe with its tests
go doc github.com/pskclub/mine-core/v2.JobDef
go doc github.com/pskclub/mine-core/v2/repository.Repo
```

## Rules

1. **Capabilities come from the context.** `ctx.DB()`, `ctx.Cache()`, `ctx.Storage()`, `ctx.MQ()`, `ctx.Log()` and
   `core.Requester(ctx)`, `core.Mailer(ctx)`, `core.Pusher(ctx)`, `core.LLM(ctx)`. They are already bound to the request.
   Never keep a connection in a package variable and never build a client per call.
2. **Business code takes `core.IContext` and returns `core.IError`**, not an HTTP type and not a bare `error`.
3. **Handlers do four things:** bind, convert, call, render. `return err` for any `core.IError`: the server renders
   `{code, message, fields}` with its status. No `c.JSON(400, …)` for errors, no logging in handlers.
4. **Validation lives on the request type** in `Valid(ctx core.IContext) core.IError`, called by `c.BindWithValidate`.
   Struct tags like `validate:"required"` do nothing. Fields are pointers so "not sent" and "empty" stay different.
5. **Errors are sentinels** declared with `core.New(status, "CODE", "message")` in the service's `emsgs` package and
   compared with `errors.Is`. Framework ones (`NotFound`, `DuplicateKey`, `DBError`, …) are in `errmsgs`.
6. **An error that is returned is not also logged.** Use `ctx.NewError(cause, asThisError)` to change what the client sees
   and keep the cause for the log and Sentry.
7. **SQL goes through `repository.New[Model](ctx)`.** `.DB()` is the escape hatch to GORM.
8. **`order_by` from a client** only through `c.GetPageOptionsWithAllowed("col", …)`.
9. **"Not yours" answers 404**, and the owner is a condition of every statement, reads and writes.
10. **SQL must run on postgres and on sqlite**, which the tests use: `LOWER(x) LIKE`, not `ILIKE`.
11. **Long loops in a job check `c.IsStopping()`.** Work must be safe to run twice.
12. **Test with `coretest` and the memory implementations** (`core.NewMemoryMailer()`, `NewMemoryCache()`, `NewMemoryStorage()`,
    `NewMemoryMQ()`, `NewMemoryLLM()` …). There are no generated mocks. Assert codes and statuses, never messages.

## The shape of the code

Module layout: `modules/<name>/{<name>.module.go, handler/, service/, store/}`, models in `models/`, errors in `emsgs/`.
Modules do not import each other. The blocks below are quoted from tested code in `v2/examples/cheatsheet`.

### main.go
<!-- code: examples/cheatsheet/boot.go#main -->
```go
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
```

### Request and validation
<!-- code: examples/cheatsheet/cheatsheet.go#request -->
```go
type CreateRequest struct {
	Slug   *string `json:"slug"` // pointers: nil means "not sent"
	Title  *string `json:"title"`
	Pinned *bool   `json:"pinned"`
}

func (r *CreateRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("slug", r.Slug).Trim().Lower().Required().Max(80).Unique("articles", "slug")
	v.Str("title", r.Title).Trim().Required().Length(3, 200)
	return v.Error()
}

type UpdateRequest struct {
	ID     *string `param:"id" json:"-"`
	Title  *string `json:"title"`
	Pinned *bool   `json:"pinned"`
}

func (r *UpdateRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("id", r.ID).Required().UUID()
	v.Str("title", r.Title).Trim().NotBlank().Length(3, 200) // NotBlank: "" is refused, absent is fine
	return v.Error()
}
```

### Routes and handlers
<!-- code: examples/cheatsheet/cheatsheet.go#handler -->
```go
// Routes is called once with the server; one middleware per line says who may call.
func Routes(e *core.Server, auth *core.Auth) {
	e.GET("/articles", list)
	e.POST("/articles", create, auth.Middleware())
	e.PATCH("/articles/:id", update, auth.Middleware())
	e.DELETE("/articles/:id", remove, auth.Middleware(), auth.RequireRole("editor"))
}

func create(c core.IHTTPContext) error {
	req := &CreateRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err // 400 {code, message, fields}
	}
	article, err := Create(c, c.GetUser().ID, req)
	if err != nil {
		return err // any core.IError renders itself
	}
	return c.JSON(http.StatusCreated, article)
}

// GET /articles?page=1&limit=20&q=go&order_by=title asc
func list(c core.IHTTPContext) error {
	opts := c.GetPageOptionsWithAllowed("created_at", "title") // never sort by an unlisted column
	// DefaultOrder and not .Order(), which would win over what the client asked for
	page, err := repository.New[Article](c).Pagination(opts.DefaultOrder("created_at desc", "id desc"))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, page) // {items, total, count, page, limit, …}
}
```

### Service and repository
<!-- code: examples/cheatsheet/cheatsheet.go#service -->
```go
// Business code takes core.IContext, so a request, a job and a test all call it.
func Create(ctx core.IContext, authorID string, req *CreateRequest) (*Article, core.IError) {
	article := &Article{
		ID: utils.NewUUID(), Slug: *req.Slug, Title: *req.Title,
		Pinned: utils.ToNonPointerOr(req.Pinned, false), AuthorID: authorID,
	}
	if err := repository.New[Article](ctx).Create(article); err != nil {
		return nil, ctx.NewError(err, err) // keeps its status, reports a 5xx once
	}
	return article, nil
}

func Find(ctx core.IContext, id string) (*Article, core.IError) {
	article, err := repository.New[Article](ctx).FindOne("id = ?", id)
	if errors.Is(err, errmsgs.NotFound) {
		return nil, ctx.NewError(err, ErrArticleNotFound)
	}
	if err != nil {
		return nil, ctx.NewError(err, err)
	}
	return article, nil
}

func Update(ctx core.IContext, req *UpdateRequest) (*Article, core.IError) {
	if _, err := Find(ctx, *req.ID); err != nil {
		return nil, err
	}
	fields := map[string]any{} // a map: Updates(struct) silently skips false, 0 and ""
	if req.Title != nil {
		fields["title"] = *req.Title
	}
	if req.Pinned != nil {
		fields["pinned"] = *req.Pinned
	}
	if len(fields) > 0 {
		if err := repository.New[Article](ctx).Where("id = ?", *req.ID).Updates(fields); err != nil {
			return nil, ctx.NewError(err, err)
		}
	}
	return Find(ctx, *req.ID)
}

func Delete(ctx core.IContext, id string) core.IError {
	// plain Delete does not say whether a row was there
	n, err := repository.New[Article](ctx).Where("id = ?", id).Affected().Delete()
	if err != nil {
		return ctx.NewError(err, err)
	}
	if n == 0 {
		return ErrArticleNotFound
	}
	return nil
}
```

### Transaction, and work after the commit
<!-- code: examples/cheatsheet/background.go#transaction -->
```go
// Everything called with the inner ctx is in the transaction, however deep.
func Transfer(ctx core.IContext, from, to string) core.IError {
	return core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		if err := repository.New[Article](ctx).Where("author_id = ?", from).
			Updates(map[string]any{"author_id": to}); err != nil {
			return ctx.NewError(err, err) // any error rolls everything back
		}
		// runs only if the outermost transaction really commits
		core.AfterDBCommit(ctx, func(ctx core.IContext) {
			if err := core.Mailer(ctx).Send(core.EmailMessage{
				To: []string{to + "@example.com"}, Subject: "Articles moved to you", Text: "…",
			}); err != nil {
				ctx.Log().Warn("transfer mail not sent", "to", to, "error", err)
			}
		})
		return nil
	})
}
```

### Calling another API, with a cache
<!-- code: examples/cheatsheet/background.go#requester -->
```go
type Rate struct {
	Code  string  `json:"code"`
	Value float64 `json:"value"`
}

var (
	ErrRateNotFound    = core.New(http.StatusNotFound, "RATE_NOT_FOUND", "no rate for this currency")
	ErrRateUnavailable = core.New(http.StatusBadGateway, "RATE_UNAVAILABLE", "the rate service is unavailable")
)

// GetRate calls another API and maps its failures to ours.
func GetRate(ctx core.IContext, baseURL, code string) (Rate, core.IError) {
	rate, hit := core.GetJSON[Rate](ctx.Cache(), "rate:"+code)
	if hit == nil {
		return rate, nil
	}
	client := core.Requester(ctx) // bound to ctx: its deadline and request id travel along
	_, err := client.Send(client.R().SetPathParam("code", code).SetResult(&rate), http.MethodGet, baseURL+"/rates/{code}")
	switch {
	case err != nil && err.GetStatus() == http.StatusNotFound:
		return Rate{}, ErrRateNotFound
	case err != nil:
		return Rate{}, ctx.NewError(err, ErrRateUnavailable) // the cause goes to the log and Sentry
	}
	if err := core.SetJSON(ctx.Cache(), "rate:"+code, rate, 10*time.Minute); err != nil {
		ctx.Log().Warn("rate not cached", "error", err)
	}
	return rate, nil
}
```

### A job on a schedule
<!-- code: examples/cheatsheet/background.go#job -->
```go
var bangkok = time.FixedZone("ICT", 7*60*60)

type PurgeParams struct {
	Before *string `json:"before"` // empty on a scheduled run: never Required()
}

func (p *PurgeParams) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("before", p.Before).Date()
	return v.Error()
}

func RegisterJobs(reg *core.JobRegistry) core.IError {
	return core.RegisterJob(reg, core.JobDef{
		Name:          "article.purge-drafts",
		Schedule:      core.CronIn(bangkok, "0 2 * * *"), // core.Cron uses the process zone, UTC in a container
		Timeout:       10 * time.Minute,
		MaxAttempts:   3, // total tries, not extra ones
		MaxConcurrent: 1,
		Concurrency:   core.ConcurrencySkip,
	}, purgeDrafts)
}

func purgeDrafts(c core.ICronjobContext, p PurgeParams) error {
	before := time.Now().In(bangkok).AddDate(0, -1, 0)
	if p.Before != nil {
		before, _ = time.ParseInLocation(time.DateOnly, *p.Before, bangkok)
	}
	removed := 0
	for !c.IsStopping() { // Go cannot kill a goroutine: every loop checks
		rows, err := repository.New[Article](c).Where("created_at < ?", before.UTC()).Limit(500).FindAll()
		if err != nil {
			return err // returned, not logged: the runner logs it and retries
		}
		if len(rows) == 0 {
			c.Log().Info("drafts purged", "count", removed)
			return nil
		}
		ids := make([]string, len(rows))
		for i, row := range rows {
			ids[i] = row.ID
		}
		if err := repository.New[Article](c).Where("id IN ?", ids).Delete(); err != nil {
			return err
		}
		removed += len(rows)
	}
	return errors.Join(c.Err(), errors.New("stopped before the end"))
}
```

### Tests
<!-- code: examples/cheatsheet/cheatsheet_test.go#test-http -->
```go
func newAPI(t *testing.T) (*coretest.Server, map[string]string) {
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&Article{})) // its own database per test
	auth := core.NewJWTAuth(secret)
	Routes(srv.Server, auth)
	token, err := auth.SignToken(jwt.MapClaims{"sub": "u1"}, time.Hour)
	require.Nil(t, err)
	return srv, map[string]string{"Authorization": "Bearer " + token}
}

func TestCreateArticle(t *testing.T) {
	api, user := newAPI(t)
	body := `{"slug":"hello-go","title":"Hello Go"}`

	api.Post("/articles", body).RequireStatus(http.StatusUnauthorized)

	var got Article
	api.Post("/articles", body, user).RequireStatus(http.StatusCreated).JSON(&got)
	assert.Equal(t, "u1", got.AuthorID, "the author is the caller, never a field of the body")

	// codes are the contract, messages are wording
	codes := api.Post("/articles", body, user).RequireStatus(http.StatusBadRequest).FieldCodes()
	assert.Equal(t, "UNIQUE", codes["slug"])
}
```

<!-- code: examples/cheatsheet/cheatsheet_test.go#test-service -->
```go
func TestTransfer_mailsOnlyAfterCommit(t *testing.T) {
	mails := core.NewMemoryMailer() // every capability has a memory version; nothing is mocked
	ctx := coretest.NewContext(t,
		coretest.WithAutoMigrate(&Article{}),
		coretest.WithAppOptions(core.WithMailer(mails)))
	coretest.RequireNoError(t, repository.New[Article](ctx).Create(&Article{ID: "1", Slug: "a", AuthorID: "u1"}))

	err := core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		coretest.RequireNoError(t, Transfer(ctx, "u1", "u2"))
		return core.New(http.StatusConflict, "CHANGED_MY_MIND", "roll back")
	})
	coretest.RequireCode(t, err, "CHANGED_MY_MIND")
	assert.Empty(t, core.SentMail(mails))

	coretest.RequireNoError(t, Transfer(ctx, "u1", "u2"))
	assert.Len(t, core.SentMail(mails), 1)
}
```

## Questions the signatures do not answer

- `BindWithValidate` reads `param:`, `query:`, `header:` and `json:` tags in one call, on every method. No body is fine. Pointers to
  numbers and bools work; `/x/abc` into a `*int64` answers 400 `INVALID_PARAMS`.
- `c.Param("name")` can still be percent-encoded (`a%2Fb`). Check its shape before it becomes a key or a path.
- `Repo.Create` fills in the auto-increment ID. `repository` maps a duplicate to `errmsgs.DuplicateKey` (409), a missing row to
  `errmsgs.NotFound` (404), a canceled request to 499; anything else is `errmsgs.DBError` (500).
- Repository writes that need more than an error: `.Affected().Updates(…)` returns the row count, `.Upsert(&row, repository.OnConflict("key").Update("value"))`
  and `.CreateIfNotExists(&row)` settle a race in one statement, `repository.UniqueViolation(err)` names the index that refused. (v2.5+)
- `runner.Trigger` does not validate params: a bad one makes a run that fails. Call `Valid` in the handler that triggers it.
  `runner.Run(ctx, id)` answers 404 `JOB_RUN_NOT_FOUND` for an unknown id.
- `core.IError` is an interface. Return a literal `nil`, and compare with `errors.Is`, not `==`.
- Handlers are `func(c core.IHTTPContext) error`: a function, a method or a closure. No wrapper.

## Mistakes agents make here

| Wrong | Why | Right |
|---|---|---|
| `Updates(Model{Active: false})` | GORM skips zero values: nothing is saved, no error | `Updates(map[string]any{"active": false})` |
| `.Order("created_at desc").Pagination(opts)` as a default | the client's order is appended to yours | `.Pagination(opts.DefaultOrder("created_at desc", "id desc"))` |
| `Repo.Delete()` then assuming the row existed | a missing row is not an error | `n, err := repo.Affected().Delete()` |
| `repository.New[M](ctx)` with the outer `ctx` inside `DBTransaction` | that statement commits on its own | use the `ctx` the closure receives |
| sending mail or publishing inside the transaction | it goes out even if the transaction rolls back | `core.AfterDBCommit` |
| `core.Cron("0 2 * * *")` for 2 a.m. in Thailand | it is the process time zone, UTC in a container | `core.CronIn(bangkok, …)` |
| `JobDef{MaxRetries: 3}` | no such field | `MaxAttempts`, which counts the first try |
| `Required()` on a scheduled job's params | a schedule sends none, so every run fails | validate the format, default in the handler |
| `v.Str("name", r.Name).Length(2, 50)` on a PATCH to refuse `""` | rules skip empty values | add `.NotBlank()` |
| `core.Remember` against a stampede | every waiting caller runs the loader | `core.RememberOnce` |
| `auth.RequireRole("admin")` alone | it reads a user nobody loaded: always 401 | `auth.Middleware(), auth.RequireRole("admin")` |
| `core.RateLimit` or a cache lock without Redis | a cache that is not configured lets everything through | check `ctx.Cache().Enabled()`, configure `CACHE_*` |
| `APP_DB_HOST=…` inside `.env` | the prefix is for real environment variables; in the file it is ignored | `DB_HOST=…` in `.env` |
| `echo.Map`, `c.Bind`, `c.Validate`, `echo.Context` | Echo v4 habits | `map[string]any`, `c.BindWithValidate`, `core.IHTTPContext` |

## Before you say it is done

```sh
gofmt -l . && go vet ./... && go test ./...
```

Then check: every new route names its middleware, every new error has a code, a test covers one refusal as well as the
happy path, and the schema change has its migration (mine-core never migrates your database).
