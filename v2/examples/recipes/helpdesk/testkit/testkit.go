// Package testkit builds the real service for a test: the same Build the binary
// calls, on a database of the test's own, with mail and files kept in memory.
package testkit

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/cmd"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/account"
)

const Password = "correct-horse"

type Kit struct {
	*cmd.Service
	Anon *coretest.Client
	Mail core.IMailer
	t    *testing.T
}

// #region kit
// New starts the whole service on a socket and runs its jobs.
func New(t *testing.T) *Kit {
	t.Helper()

	mail := core.NewMemoryMailer()
	app := coretest.NewApp(t,
		coretest.WithEnv(map[string]string{
			"jwt_secret":    "test-secret-test-secret-test-secret",
			"public_url":    "https://help.example.com",
			"support_email": "support@example.com",
			"job_poll_ms":   "10",
			"log_level":     "error",
		}),
		coretest.WithAppOptions(
			core.WithMailer(mail),
			core.WithStorage(core.NewMemoryStorage()),
			core.WithCache("default", core.NewMemoryCache()),
		),
	)
	db := app.NewContext(t.Context(), core.ModeTest).DB()
	if !coretest.IsPostgres() {
		cmd.OneConnection(db)
	}
	coretest.RequireNoError(t, cmd.Migrate(db))

	svc, err := cmd.Build(app)
	coretest.RequireNoError(t, err)

	svc.Runner.Start()
	t.Cleanup(func() {
		// not t.Context(): that one is already cancelled when a cleanup runs
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = svc.Runner.Stop(ctx)
	})

	return &Kit{Service: svc, Anon: coretest.Serve(t, svc.HTTP), Mail: mail, t: t}
}

// SignUp registers a customer through the API and returns a client that sends
// the token.
func (k *Kit) SignUp(email string) *coretest.Client {
	k.t.Helper()

	k.Anon.Post("/auth/register", map[string]string{
		"email": email, "full_name": "Customer", "password": Password,
	}).RequireStatus(http.StatusCreated)
	return k.signIn(email)
}

// SignInStaff goes around the API for the account only: no route creates staff.
func (k *Kit) SignInStaff() *coretest.Client {
	k.t.Helper()

	const email = "staff@example.com"
	coretest.RequireNoError(k.t, account.NewAccountService(k.Context()).
		EnsureStaff(&account.StaffPayload{Email: email, FullName: "Staff", Password: Password}))
	return k.signIn(email)
}

func (k *Kit) signIn(email string) *coretest.Client {
	k.t.Helper()

	token := k.Anon.Post("/auth/login", map[string]string{"email": email, "password": Password}).
		RequireStatus(http.StatusOK).Map()["token"].(string)
	return coretest.NewClient(k.t, k.Anon.BaseURL(), coretest.WithHeader("Authorization", "Bearer "+token))
}

// #endregion kit

// Context is a context on the service's own pools, for seeding and asserting.
func (k *Kit) Context() core.IContext { return k.App.NewContext(k.t.Context(), core.ModeTest) }

// FinishJobs waits for every queued run of a job and returns them oldest first.
// It waits on the run itself, so no test sleeps and hopes.
func (k *Kit) FinishJobs(name string) []core.JobRun {
	k.t.Helper()

	page, err := k.Runner.Runs(k.t.Context(), core.JobRunFilter{
		JobName: name, Page: &core.PageOptions{OrderBy: []string{"created_at asc"}},
	})
	coretest.RequireNoError(k.t, err)

	runs := make([]core.JobRun, 0, len(page.Items))
	for _, queued := range page.Items {
		run, err := k.Runner.Wait(k.t.Context(), queued.ID)
		coretest.RequireNoError(k.t, err)
		runs = append(runs, *run)
	}
	return runs
}

// CreateTicket opens a ticket as the given client and returns its id.
func (k *Kit) CreateTicket(as *coretest.Client, subject string) string {
	k.t.Helper()

	id, _ := as.Post("/tickets", map[string]string{"subject": subject, "body": "รายละเอียด"}).
		RequireStatus(http.StatusCreated).Map()["id"].(string)
	require.NotEmpty(k.t, id)
	return id
}
