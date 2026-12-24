package liveupdatessse

import (
	"bufio"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
)

func newApp(t *testing.T, opts ...core.Option) (*core.App, core.IContext) {
	app := coretest.NewApp(t, coretest.WithAutoMigrate(&Order{}),
		coretest.WithEnv(map[string]string{"host": "127.0.0.1:0"}),
		coretest.WithAppOptions(append(opts, core.WithCache("default", core.NewMemoryCache()))...))
	ctx := app.NewContext(t.Context(), core.ModeTest)
	db, err := ctx.DB().DB()
	require.NoError(t, err)
	db.SetMaxOpenConns(1) // a second connection to sqlite's :memory: is an empty database
	for _, id := range []string{"o1", "o2"} {
		coretest.RequireNoError(t, repository.New[Order](ctx).Create(&Order{ID: id, Status: "paid"}))
	}
	return app, ctx
}

// serve runs the stream on a real socket: a recorder cannot be disconnected.
func serve(t *testing.T, app *core.App, ping time.Duration, opts *core.HTTPOptions) (*Feed, string) {
	closing, shutdown := context.WithCancel(context.Background())
	feed := NewFeed(closing, ping)
	sub := app.NewSubscriber().On(orderChanged, feed.onChanged)
	coretest.RequireNoError(t, sub.Start())
	e := core.NewHTTPServer(app, opts)
	e.GET("/orders/:id/events", feed.Stream)
	client := coretest.Serve(t, e)
	t.Cleanup(shutdown) // runs before Serve's own cleanup, which waits for open streams
	t.Cleanup(func() { _ = sub.Stop(context.Background()) })
	return feed, client.BaseURL()
}

type eventStream struct {
	*http.Response
	t     *testing.T
	lines *bufio.Scanner
	close context.CancelFunc
}

func open(t *testing.T, url string) *eventStream {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second) // a missing event fails, never hangs
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	require.NoError(t, err)
	res, err := (&http.Transport{DisableKeepAlives: true}).RoundTrip(req) // one connection, like one tab
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Body.Close() })
	return &eventStream{Response: res, t: t, lines: bufio.NewScanner(res.Body), close: cancel}
}

// next returns the next line that starts with prefix.
func (s *eventStream) next(prefix string) string {
	s.t.Helper()
	for s.lines.Scan() {
		if strings.HasPrefix(s.lines.Text(), prefix) {
			return s.lines.Text()
		}
	}
	s.t.Fatalf("stream ended waiting for %q: %v", prefix, s.lines.Err())
	return ""
}

// #region fanout
func TestEveryStreamOfTheOrderSeesTheChange(t *testing.T) {
	t.Parallel()
	app, ctx := newApp(t)
	_, base := serve(t, app, time.Minute, nil)

	a, b := open(t, base+"/orders/o1/events"), open(t, base+"/orders/o1/events")
	other := open(t, base+"/orders/o2/events")
	assert.Equal(t, "text/event-stream", a.Header.Get("Content-Type"))
	for _, s := range []*eventStream{a, b} {
		assert.Equal(t, `data: {"id":"o1","status":"paid"}`, s.next("data:"), "the current state comes first")
	}
	assert.Contains(t, other.next("data:"), "o2")

	coretest.RequireNoError(t, SetStatus(ctx, "o1", "shipped"))
	assert.Equal(t, `data: {"id":"o1","status":"shipped"}`, a.next("data:"))
	assert.Equal(t, `data: {"id":"o1","status":"shipped"}`, b.next("data:"))

	coretest.RequireNoError(t, SetStatus(ctx, "o2", "packed"))
	assert.Contains(t, other.next("data:"), "packed", "o1's change never reached this stream")
}

// #endregion fanout

func TestUnknownOrderIsAnOrdinary404(t *testing.T) {
	t.Parallel()
	app, _ := newApp(t)
	feed, base := serve(t, app, time.Minute, nil)

	s := open(t, base+"/orders/nope/events")
	assert.Equal(t, http.StatusNotFound, s.StatusCode)
	assert.Contains(t, s.Header.Get("Content-Type"), "application/json")
	assert.Contains(t, s.next("{"), "ORDER_NOT_FOUND")
	requireNoWatchers(t, feed)
}

func TestPingOutlivesTheServersWriteTimeout(t *testing.T) {
	t.Parallel()
	app, _ := newApp(t)
	const serverTimeout = 50 * time.Millisecond
	feed, base := serve(t, app, 10*time.Millisecond, &core.HTTPOptions{WriteTimeout: serverTimeout})

	started := time.Now()
	s := open(t, base+"/orders/o1/events")
	for time.Since(started) < 3*serverTimeout {
		s.next(": ping")
	}

	s.close() // the tab is closed: the server must let go of the stream
	requireNoWatchers(t, feed)
}

func requireNoWatchers(t *testing.T, feed *Feed) {
	t.Helper()
	require.Eventually(t, func() bool {
		feed.mu.Lock()
		defer feed.mu.Unlock()
		return len(feed.watchers) == 0
	}, 2*time.Second, 5*time.Millisecond)
}

// #region shutdown
func TestShutdownEndsOpenStreams(t *testing.T) {
	t.Parallel()
	addr := make(chan string, 1)
	app, _ := newApp(t, core.WithLogTap(func(_ context.Context, e core.LogEntry) {
		if e.Message == "http server started" {
			addr <- e.Attrs["addr"].(string)
		}
	}))
	ctx, sigterm := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, app) }()

	s := open(t, "http://"+<-addr+"/orders/o1/events")
	s.next("data:")
	sigterm()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(core.DefaultGracefulTimeout / 2):
		t.Fatal("the open stream held the shutdown up")
	}
	for s.lines.Scan() {
	}
	assert.NoError(t, s.lines.Err(), "the browser sees a clean end, not a cut connection")
}

// #endregion shutdown
