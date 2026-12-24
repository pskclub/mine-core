package core

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type (
	findOwner func(ctx context.Context, id string) (string, error)
	findStaff func(ctx context.Context, id string) (string, error)
	clock     interface{ Now() string }
	fixed     string
)

func (f fixed) Now() string { return string(f) }

func TestProvide_isPerApp(t *testing.T) {
	one, two := newHTTPTestApp(t), newHTTPTestApp(t)
	Provide[findOwner](one, func(context.Context, string) (string, error) { return "one", nil })
	Provide[findOwner](two, func(context.Context, string) (string, error) { return "two", nil })

	for app, want := range map[*App]string{one: "one", two: "two"} {
		find, ok := Resolve[findOwner](app)
		require.True(t, ok)
		got, _ := find(t.Context(), "")
		assert.Equal(t, want, got, "parallel tests each build an App, and must not read each other's")
	}
}

func TestResolve_tellsMissingApart(t *testing.T) {
	app := newHTTPTestApp(t)

	Provide[findOwner](app, func(context.Context, string) (string, error) { return "", nil })
	_, ok := Resolve[findStaff](app)
	assert.False(t, ok, "two function types of the same shape are two things")

	Provide[findStaff](app, nil)
	_, ok = Resolve[findStaff](app)
	assert.False(t, ok, "a nil function would panic in a request; it is reported now")

	_, ok = Resolve[clock](app)
	assert.False(t, ok)
	Provide[clock](app, nil)
	_, ok = Resolve[clock](app)
	assert.False(t, ok)
	Provide[clock](app, (*fixed)(nil))
	_, ok = Resolve[clock](app)
	assert.False(t, ok, "a nil pointer inside an interface is still nothing to call")
}

func TestProvide_keysByTheTypeAskedFor(t *testing.T) {
	app := newHTTPTestApp(t)
	Provide[clock](app, fixed("noon"))

	c, ok := Resolve[clock](app)
	require.True(t, ok)
	assert.Equal(t, "noon", c.Now())
	_, ok = Resolve[fixed](app)
	assert.False(t, ok, "provided as the interface, it is found as the interface")

	Provide[clock](app, fixed("midnight"))
	c, _ = Resolve[clock](app)
	assert.Equal(t, "midnight", c.Now(), "a test replaces what the service wired")

	Provide(app, 0)
	n, ok := Resolve[int](app)
	assert.True(t, ok, "a zero value that was provided was provided")
	assert.Zero(t, n)
}

func TestProvide_concurrent(t *testing.T) {
	app := newHTTPTestApp(t)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			Provide(app, i)
			_, _ = Resolve[int](app)
			app.RegisterAuth("default", NewAuth(nil))
			_ = app.Auth()
		})
	}
	wg.Wait()
}
