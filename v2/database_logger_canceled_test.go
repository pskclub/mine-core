package core

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gormlogger "gorm.io/gorm/logger"
)

// The client closed the tab and the driver stopped the query, as it should.
// That is not a failing database.
func TestGormLogger_aCanceledQueryIsNotAFailure(t *testing.T) {
	statement := func() (string, int64) { return "SELECT * FROM users", 0 }
	canceled := fmt.Errorf("timeout: %w", context.Canceled)

	rec, _ := newCapture()
	NewGormLogger(rec, gormlogger.Warn, 0).Trace(context.Background(), time.Now(), statement, canceled)
	assert.Empty(t, rec.sql())

	rec, _ = newCapture()
	NewGormLogger(rec, gormlogger.Info, 0).Trace(context.Background(), time.Now(), statement, canceled)
	require.Len(t, rec.sql(), 1, "but it is visible to somebody who asked for every statement")
	assert.Equal(t, "debug", rec.sql()[0].level)
}
