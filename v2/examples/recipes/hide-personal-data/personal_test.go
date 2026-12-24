package hidepersonaldata_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gormlogger "gorm.io/gorm/logger"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	hidepersonaldata "github.com/pskclub/mine-core/v2/examples/recipes/hide-personal-data"
	"github.com/pskclub/mine-core/v2/repository"
)

const (
	idCard = "1234567890123"
	phone  = "0812345678"
)

var person = map[string]string{"full_name": "สมหญิง", "id_card": idCard, "phone": phone}

// #region logs

// logBuffer is a log store a test can read.
type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestLogs_neverHoldTheNumbers(t *testing.T) {
	t.Parallel()
	partner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got map[string]string
		_ = json.NewDecoder(r.Body).Decode(&got)
		assert.Equal(t, idCard, got["id_card"], "the partner needs the real one")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer partner.Close()

	// everything on: every line, and the bodies of outgoing calls
	logs := &logBuffer{}
	env := envOf(t, map[string]string{"log_level": "debug", "http_log_body": "true"})
	srv := coretest.NewServer(t,
		coretest.WithAutoMigrate(&hidepersonaldata.Customer{}),
		coretest.WithEnv(map[string]string{"partner_url": partner.URL, "http_log_level": "debug", "http_log_body": "true"}),
		coretest.WithAppOptions(core.WithLogger(core.NewLoggerTo(logs, env))),
	)
	srv.POST("/customers", hidepersonaldata.Create)
	srv.POST("/customers/search", hidepersonaldata.Search)
	srv.POST("/customers/:id/verify", hidepersonaldata.Verify)

	created := srv.Post("/customers", person).RequireStatus(http.StatusCreated)
	srv.Post("/customers", person).RequireStatus(http.StatusConflict)
	srv.Post("/customers/search", map[string]string{"id_card": idCard}).RequireStatus(http.StatusOK)
	srv.Post("/customers/"+created.Map()["id"].(string)+"/verify", nil).RequireStatus(http.StatusBadGateway)

	out := logs.String()
	require.Contains(t, out, "customer created")
	require.Contains(t, out, "/verify", "the outgoing call was logged")
	assert.Contains(t, out, "••••••5678")
	assert.NotContains(t, out, idCard)
	assert.NotContains(t, out, phone)
	// the client gets the masked form too
	assert.Equal(t, "•••••••••0123", created.Map()["id_card"])
}

// #endregion logs

// #region sentry

func TestSentry_maskedByKey(t *testing.T) {
	t.Parallel()
	send := func(opts core.SentryOptions) string {
		opts.DSN = "https://public@sentry.invalid/1"
		tracker, events, err := core.NewRecordingSentry(envOf(t, nil), opts)
		coretest.RequireNoError(t, err)
		srv := coretest.NewServer(t, coretest.WithAppOptions(core.WithSentry(tracker)))
		srv.POST("/customers", func(c core.IHTTPContext) error {
			if err := c.BindOnly(&map[string]any{}); err != nil {
				return err
			}
			return core.New(http.StatusInternalServerError, "BOOM", "it broke")
		})

		srv.Post("/customers", person, map[string]string{"Authorization": "Bearer top-secret-token"}).
			RequireStatus(http.StatusInternalServerError)
		require.NotEmpty(t, events.Events())
		sent, jErr := json.Marshal(events.Events())
		require.NoError(t, jErr)
		return string(sent)
	}

	byDefault := send(core.SentryOptions{})
	assert.NotContains(t, byDefault, idCard)
	assert.NotContains(t, byDefault, "top-secret-token")
	assert.Contains(t, byDefault, phone, "phone is not on the framework's list")

	ours := send(hidepersonaldata.SentryOptions())
	assert.NotContains(t, ours, idCard)
	assert.NotContains(t, ours, phone)
	assert.NotContains(t, ours, "สมหญิง")
}

// #endregion sentry

func TestPersonal_isMaskedHoweverItIsPrinted(t *testing.T) {
	t.Parallel()
	c := hidepersonaldata.Customer{IDCard: idCard, Phone: phone}

	logs := &logBuffer{}
	log := core.NewLoggerTo(logs, envOf(t, nil))
	log.Info("attribute", "id_card", c.IDCard)
	log.Info("whole struct", "customer", c)
	log.Info("pointer", "customer", &c)
	log.Error("error", "err", fmt.Errorf("lookup %s failed", c.IDCard))

	printed := logs.String() + fmt.Sprintf("%v %+v %#v %s %q", c, c, c, c.IDCard, c.Phone)
	assert.NotContains(t, printed, idCard)
	assert.NotContains(t, printed, phone)
	assert.Equal(t, "••••", hidepersonaldata.Personal("1234").String(), "nothing of a short one")
}

func TestPersonal_isMaskedInLoggedSQL(t *testing.T) {
	t.Parallel()
	logs := &logBuffer{}
	db := coretest.NewDB(t, coretest.WithAutoMigrate(&hidepersonaldata.Customer{}))
	db.Logger = core.NewGormLogger(core.NewLoggerTo(logs, envOf(t, map[string]string{"log_level": "debug"})), gormlogger.Info, 0)

	require.NoError(t, db.Create(&hidepersonaldata.Customer{ID: "c1", FullName: "ก", IDCard: idCard, Phone: phone}).Error)
	assert.Contains(t, logs.String(), "INSERT INTO")
	assert.NotContains(t, logs.String(), idCard)
	assert.NotContains(t, logs.String(), phone)
}

func TestPersonal_isStoredWhole(t *testing.T) {
	t.Parallel()
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&hidepersonaldata.Customer{}))
	customers := repository.New[hidepersonaldata.Customer](ctx)
	coretest.RequireNoError(t, customers.Create(&hidepersonaldata.Customer{ID: "c1", FullName: "ก", IDCard: idCard, Phone: phone}))

	var raw string
	require.NoError(t, ctx.DB().Raw("SELECT id_card FROM customers").Row().Scan(&raw))
	assert.Equal(t, idCard, raw)

	found, err := customers.FindOne("id_card = ?", hidepersonaldata.Personal(idCard))
	coretest.RequireNoError(t, err)
	assert.Equal(t, idCard, found.IDCard.Reveal())
}

// #region sql

// core.NewDatabase opens no sqlite, so this one needs TEST_DATABASE_URL.
func TestSQL_valuesStayOutOfTheLog(t *testing.T) {
	t.Parallel()
	if !coretest.IsPostgres() {
		t.Skipf("set %s to run this", coretest.EnvDatabaseURL)
	}

	logged := func(hide string) string {
		logs := &logBuffer{}
		env := envOf(t, map[string]string{
			"db_connection_string": os.Getenv(coretest.EnvDatabaseURL), "db_log_hide_values": hide,
		})
		db, err := core.NewDatabase(env, core.WithDBLogger(core.NewLoggerTo(logs, env)))
		coretest.RequireNoError(t, err)
		if sqlDB, err := db.DB(); err == nil {
			defer func() { _ = sqlDB.Close() }()
		}
		// a failed statement is logged at the default level
		_ = db.Exec("SELECT * FROM no_such_table WHERE id_card = ?", idCard).Error
		return logs.String()
	}

	assert.Contains(t, logged("false"), idCard, "the default shows values")
	hidden := logged("true")
	assert.NotContains(t, hidden, idCard)
	assert.Contains(t, hidden, "id_card = $1", "the statement itself is still there")
}

// #endregion sql

func envOf(t *testing.T, values map[string]string) core.IENV {
	t.Helper()
	return coretest.NewApp(t, coretest.WithEnv(values)).ENV()
}
