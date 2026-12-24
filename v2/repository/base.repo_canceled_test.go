package repository_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pskclub/mine-core/v2/repository"
)

// A user who closes the page cancels the request, and with it the query. As a
// 500 every closed tab was a database incident in Sentry; 499 is what the
// requester already answers for the same thing.
func TestRepo_aCanceledRequestIsNotADatabaseError(t *testing.T) {
	ctx := newCtx(t)
	gone, cancel := context.WithCancel(ctx)
	cancel()
	repo := repository.New[User](ctx.WithContext(gone))

	_, err := repo.FindAll()
	require.NotNil(t, err)
	assert.Equal(t, 499, err.GetStatus())
	assert.Equal(t, "REQUEST_CANCELED", err.GetCode())
	assert.ErrorIs(t, err, context.Canceled, "the job runner tells a stopped run from a failed one by this")

	_, err = repo.FindOne("id = ?", 1)
	require.NotNil(t, err)
	assert.Equal(t, 499, err.GetStatus(), "not a 404 either")
}
