package listsearchfilter

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

func newServer(t *testing.T, rows ...Invoice) *coretest.Server {
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&Invoice{}))
	Routes(srv.Server)
	for i := range rows {
		rows[i].ID = fmt.Sprintf("id-%02d", i)
		rows[i].Number = fmt.Sprintf("INV-%02d", i)
		rows[i].InternalNote = "do not leak"
		coretest.RequireNoError(t, repository.New[Invoice](srv.Context()).Create(&rows[i]))
	}
	return srv
}

func names(srv *coretest.Server, query url.Values) []string {
	var page core.Page[InvoiceItem]
	srv.Get("/invoices?" + query.Encode()).RequireStatus(http.StatusOK).JSON(&page)
	out := []string{}
	for _, item := range page.Items {
		out = append(out, item.CustomerName)
	}
	return out
}

// #region search
func TestSearchTakesWildcardsLiterally(t *testing.T) {
	t.Parallel()
	srv := newServer(t,
		Invoice{CustomerName: "Cotton 100%"}, Invoice{CustomerName: "Bolts 1000"},
		Invoice{CustomerName: "A_B Shop"}, Invoice{CustomerName: "AxB Shop"},
		Invoice{CustomerName: "ร้านกาแฟ!"})

	for q, want := range map[string][]string{
		"100%":   {"Cotton 100%"}, // unescaped, this is "anything with 100 in it"
		"a_b":    {"A_B Shop"},    // unescaped, _ would match the x too
		"กาแฟ!":  {"ร้านกาแฟ!"},
		"inv-01": {"Bolts 1000"},
	} {
		assert.Equal(t, want, names(srv, url.Values{"q": {q}}), q)
	}
}

// #endregion search

func TestFilters(t *testing.T) {
	t.Parallel()
	at := func(s string) time.Time { v, _ := time.ParseInLocation(time.DateTime, s, bangkok); return v.UTC() }
	srv := newServer(t,
		Invoice{CustomerName: "feb", Status: "sent", IssuedAt: at("2026-02-28 23:59:59")},
		Invoice{CustomerName: "first minute", Status: "sent", IssuedAt: at("2026-03-01 00:00:00")},
		Invoice{CustomerName: "last minute", Status: "overdue", IssuedAt: at("2026-03-31 23:59:59")},
		Invoice{CustomerName: "paid", Status: "paid", IssuedAt: at("2026-03-15 12:00:00")},
		Invoice{CustomerName: "april", Status: "sent", IssuedAt: at("2026-04-01 00:00:00")})

	march := url.Values{"issued_from": {"2026-03-01"}, "issued_to": {"2026-03-31"}}
	assert.Equal(t, []string{"last minute", "paid", "first minute"}, names(srv, march))
	march["status"] = []string{"sent", "overdue"}
	assert.Equal(t, []string{"last minute", "first minute"}, names(srv, march))

	for query, field := range map[string]string{
		"status=void":            "status",
		"issued_from=31/03/2026": "issued_from",
		"issued_from=2026-03-02&issued_to=2026-03-01": "issued_to",
	} {
		body := srv.Get("/invoices?" + query).RequireStatus(http.StatusBadRequest).Error()
		assert.Contains(t, body.Fields, field, query)
	}
}

// #region order
func TestPagesNeverRepeatOrSkipARow(t *testing.T) {
	t.Parallel()
	sameTime := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	rows := make([]Invoice, 7)
	for i := range rows {
		rows[i] = Invoice{CustomerName: fmt.Sprint(i), IssuedAt: sameTime, TotalSatang: int64(i % 2)}
	}
	srv := newServer(t, rows...)

	var seen []string
	for page := 1; page <= 4; page++ {
		seen = append(seen, names(srv, url.Values{"limit": {"2"}, "page": {fmt.Sprint(page)}})...)
	}
	assert.Equal(t, []string{"6", "5", "4", "3", "2", "1", "0"}, seen)

	// the client's order replaces the default; the id still breaks its ties
	assert.Equal(t, []string{"6", "4", "2", "0", "5", "3", "1"}, names(srv, url.Values{"order_by": {"total_satang asc"}}))
	// a column off the allowlist is ignored, not an error
	assert.Equal(t, seen, names(srv, url.Values{"order_by": {"internal_note asc"}}))
}

// #endregion order

func TestResponseIsTheDTO(t *testing.T) {
	t.Parallel()
	srv := newServer(t, Invoice{CustomerName: "A"})

	res := srv.Get("/invoices?limit=5000").RequireStatus(http.StatusOK)
	assert.NotContains(t, res.String(), "do not leak")
	assert.EqualValues(t, maxPageSize, res.Map()["limit"])
}
