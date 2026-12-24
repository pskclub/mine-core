package cmd_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/consts"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/models"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/notify"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/ticket"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/testkit"
	"github.com/pskclub/mine-core/v2/repository"
)

const replyMail = "notify.reply-mail"

// #region story
func TestHelpdesk_fromSignUpToMail(t *testing.T) {
	t.Parallel()
	k := testkit.New(t)
	customer, staff := k.SignUp("somchai@example.com"), k.SignInStaff()

	id := k.CreateTicket(customer, "พิมพ์ใบเสร็จไม่ได้")

	// staff answers: the ticket waits for the customer, who is mailed
	staff.Post("/tickets/"+id+"/replies", map[string]string{"body": "ลองใหม่อีกครั้งได้เลย"}).
		RequireStatus(http.StatusCreated)
	runs := k.FinishJobs(replyMail)
	require.Len(t, runs, 1)
	require.Equal(t, core.RunSucceeded, runs[0].Status)

	mail := core.SentMail(k.Mail)
	require.Len(t, mail, 1)
	assert.Equal(t, []string{"somchai@example.com"}, mail[0].To)
	assert.Contains(t, mail[0].Text, "https://help.example.com/tickets/"+id)
	assert.NotContains(t, mail[0].Text, "ลองใหม่", "the text of a reply stays in the ticket")
	assert.Equal(t, consts.TicketPending, customer.Get("/tickets/" + id).Map()["status"])

	// the customer answers: it waits for staff again, and support is mailed
	customer.Post("/tickets/"+id+"/replies", map[string]string{"body": "ได้แล้ว ขอบคุณ"}).
		RequireStatus(http.StatusCreated)
	k.FinishJobs(replyMail)

	mail = core.SentMail(k.Mail)
	require.Len(t, mail, 2)
	assert.Equal(t, []string{"support@example.com"}, mail[1].To)

	ticket := customer.Get("/tickets/" + id).RequireStatus(http.StatusOK).Map()
	assert.Equal(t, consts.TicketOpen, ticket["status"])
	assert.Len(t, ticket["replies"], 2)
}

// #endregion story

// #region isolation
func TestHelpdesk_customersDoNotSeeEachOther(t *testing.T) {
	t.Parallel()
	k := testkit.New(t)
	owner, other := k.SignUp("owner@example.com"), k.SignUp("other@example.com")
	id := k.CreateTicket(owner, "ของฉันคนเดียว")

	// 404 and not 403: a 403 confirms that the id exists
	other.Get("/tickets/" + id).RequireStatus(http.StatusNotFound)
	other.Post("/tickets/"+id+"/replies", map[string]string{"body": "x"}).RequireStatus(http.StatusNotFound)
	other.Post("/tickets/"+id+"/close", nil).RequireStatus(http.StatusNotFound)
	other.Get("/tickets/" + id + "/attachments").RequireStatus(http.StatusNotFound)

	assert.EqualValues(t, 0, other.Get("/tickets").RequireStatus(http.StatusOK).Map()["total"])
	assert.EqualValues(t, 1, owner.Get("/tickets").RequireStatus(http.StatusOK).Map()["total"])
}

// #endregion isolation

// #region auth
// The table is the router's own, so a route added tomorrow without its guard
// fails here without anyone remembering to list it.
func TestHelpdesk_everyRouteNeedsSignIn(t *testing.T) {
	t.Parallel()
	k := testkit.New(t)
	public := []string{"POST /auth/register", "POST /auth/login", "GET /healthz", "GET /readyz"}

	guarded := 0
	for _, r := range k.HTTP.Router().Routes() {
		if slices.Contains(public, r.Method+" "+r.Path) {
			continue
		}
		guarded++
		assert.Equal(t, http.StatusUnauthorized, k.Anon.Do(r.Method, r.Path, nil).Code, "%s %s", r.Method, r.Path)
	}
	assert.NotZero(t, guarded)

	k.SignUp("customer@example.com").
		Patch("/tickets/any/status", map[string]string{"status": consts.TicketResolved}).
		RequireStatus(http.StatusForbidden)
}

// #endregion auth

// #region closed
func TestHelpdesk_closedTicketTakesNothing(t *testing.T) {
	t.Parallel()
	k := testkit.New(t)
	customer, staff := k.SignUp("a@example.com"), k.SignInStaff()
	id := k.CreateTicket(customer, "ปิดแล้ว")
	customer.Post("/tickets/"+id+"/close", nil).RequireStatus(http.StatusOK)

	body := customer.Post("/tickets/"+id+"/replies", map[string]string{"body": "ขออีกเรื่อง"}).
		RequireStatus(http.StatusConflict).Error()
	assert.Equal(t, "TICKET_CLOSED", body.Code)
	assert.Empty(t, k.FinishJobs(replyMail))
	assert.Empty(t, customer.Get("/tickets/" + id).Map()["replies"])

	body = staff.Patch("/tickets/"+id+"/status", map[string]string{"status": consts.TicketOpen}).
		RequireStatus(http.StatusConflict).Error()
	assert.Equal(t, "INVALID_TRANSITION", body.Code)
}

// #endregion closed

// #region rollback
// brokenNotifier queues the mail like the real one and then fails.
type brokenNotifier struct{ real ticket.Notifier }

func (n brokenNotifier) ReplyAdded(ctx core.IContext, replyID string) core.IError {
	if err := n.real.ReplyAdded(ctx, replyID); err != nil {
		return err
	}
	return errmsgs.InternalServerError
}

func TestHelpdesk_replyStatusAndMailAreOneTransaction(t *testing.T) {
	t.Parallel()
	k := testkit.New(t)
	customer := k.SignUp("a@example.com")
	id := k.CreateTicket(customer, "ทั้งหมดหรือไม่มีเลย")

	tickets := ticket.NewTicketService(k.Context(), brokenNotifier{real: notify.NewNotifier(k.Runner)})
	_, err := tickets.Reply(&core.ContextUser{ID: "staff", Segment: consts.RoleStaff}, id, "ตอบแล้ว")
	coretest.RequireStatus(t, err, http.StatusInternalServerError)

	after := customer.Get("/tickets/" + id).RequireStatus(http.StatusOK).Map()
	assert.Equal(t, consts.TicketOpen, after["status"])
	assert.Empty(t, after["replies"])
	assert.Empty(t, k.FinishJobs(replyMail), "the queued run was rolled back too")
}

// #endregion rollback

func TestHelpdesk_twoStaffChangingAtOnceOnlyOneWins(t *testing.T) {
	t.Parallel()
	k := testkit.New(t)
	staff := k.SignInStaff()
	id := k.CreateTicket(k.SignUp("a@example.com"), "แย่งกันกด")

	codes := make(chan int, 6)
	for range cap(codes) {
		go func() {
			codes <- staff.Patch("/tickets/"+id+"/status", map[string]string{"status": consts.TicketResolved}).Code
		}()
	}
	got := map[int]int{}
	for range cap(codes) {
		got[<-codes]++
	}
	assert.Equal(t, map[int]int{http.StatusOK: 1, http.StatusConflict: 5}, got)
}

func TestHelpdesk_nightlyRunClosesIdleTickets(t *testing.T) {
	t.Parallel()
	k := testkit.New(t)
	customer := k.SignUp("a@example.com")
	sc, err := core.NewScheduler(k.App, k.Runner)
	coretest.RequireNoError(t, err)
	coretest.RequireNoError(t, k.Modules.MountCron(sc)) // armed, never started: the test triggers it

	seed := func(status string, idle time.Duration) string {
		id := k.CreateTicket(customer, status)
		coretest.RequireNoError(t, repository.New[models.Ticket](k.Context()).Where("id = ?", id).
			Updates(map[string]any{"status": status, "last_activity_at": time.Now().UTC().Add(-idle)}))
		return id
	}
	const day = 24 * time.Hour
	forgotten := seed(consts.TicketPending, 16*day)
	fresh := seed(consts.TicketPending, 13*day)
	unanswered := seed(consts.TicketOpen, 60*day)

	run, err := k.Runner.TriggerAndWait(t.Context(), ticket.JobCloseIdle, nil)
	coretest.RequireNoError(t, err)
	require.Equal(t, core.RunSucceeded, run.Status)

	status := func(id string) any { return customer.Get("/tickets/" + id).Map()["status"] }
	assert.Equal(t, consts.TicketClosed, status(forgotten))
	assert.Equal(t, consts.TicketPending, status(fresh))
	assert.Equal(t, consts.TicketOpen, status(unanswered), "it waits for us, not for the customer")
}

func TestHelpdesk_attachments(t *testing.T) {
	t.Parallel()
	k := testkit.New(t)
	customer := k.SignUp("a@example.com")
	id := k.CreateTicket(customer, "แนบไฟล์")

	body, headers := multipartFile(t, "error.txt", "stack trace")
	file := customer.Do(http.MethodPost, "/tickets/"+id+"/attachments", body, headers).
		RequireStatus(http.StatusCreated).Map()
	link := customer.Get("/tickets/" + id + "/attachments/" + file["id"].(string) + "/link").
		RequireStatus(http.StatusOK).Map()
	assert.Contains(t, link["url"], "error.txt")

	// the same file id under another ticket is not there
	another := k.CreateTicket(customer, "อีกใบ")
	customer.Get("/tickets/" + another + "/attachments/" + file["id"].(string) + "/link").
		RequireStatus(http.StatusNotFound)

	// a web page dressed up as a picture
	body, headers = multipartFile(t, "cat.png", "<html><script>alert(1)</script></html>")
	customer.Do(http.MethodPost, "/tickets/"+id+"/attachments", body, headers).
		RequireStatus(http.StatusUnsupportedMediaType)

	body, headers = multipartFile(t, "big.txt", strings.Repeat("x", 10<<20))
	customer.Do(http.MethodPost, "/tickets/"+id+"/attachments", body, headers).
		RequireStatus(http.StatusRequestEntityTooLarge)
}

func TestHelpdesk_listFiltersAndPages(t *testing.T) {
	t.Parallel()
	k := testkit.New(t)
	customer := k.SignUp("a@example.com")
	for _, subject := range []string{"Printer 100%", "printer jam", "login"} {
		k.CreateTicket(customer, subject)
	}
	total := func(query string) any {
		return customer.Get("/tickets?" + query).RequireStatus(http.StatusOK).Map()["total"]
	}

	assert.EqualValues(t, 2, total("q=PRINTER"))
	assert.EqualValues(t, 1, total("q=100%25"), "% is a character to search for, not a wildcard")
	assert.EqualValues(t, 3, total("status=open"))
	customer.Get("/tickets?status=nope").RequireStatus(http.StatusBadRequest)

	page := customer.Get("/tickets?limit=2&page=2").RequireStatus(http.StatusOK).Map()
	assert.Len(t, page["items"], 1)
}

func multipartFile(t *testing.T, name, content string) ([]byte, map[string]string) {
	t.Helper()

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", name)
	require.NoError(t, err)
	_, err = part.Write([]byte(content))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return buf.Bytes(), map[string]string{"Content-Type": w.FormDataContentType()}
}
