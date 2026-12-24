package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Everything a service gets from the repository is already wrapped, and the
// wrapper prints "repository: code: DATABASE_ERROR ...", the same for a missing
// column and a full disk. The log has to carry what the driver said.
func TestContext_NewError_logsWhatTheDriverSaid(t *testing.T) {
	env := mustEnv(t, map[string]string{"ENV": "test", "SERVICE": "svc"})
	var buf bytes.Buffer
	app, err := NewApp(env, WithLogger(NewLoggerTo(&buf, env)))
	require.NoError(t, err)
	ctx := app.NewContext(context.Background())

	dbErr := New(500, "DATABASE_ERROR", "database internal error")
	wrapped := WrapAs(errors.New(`column "laser" does not exist`), dbErr, "repository")
	ctx.NewError(wrapped, wrapped)

	var rec map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &rec))
	assert.Equal(t, `column "laser" does not exist`, rec["cause"])
}
