package ownedbyme

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/utils"
)

const body = `{"label":"Home","line":"1 Main Road"}`

// as signs a request in: the fake verifier below takes the token as the user id.
func as(user string) map[string]string { return map[string]string{"Authorization": "Bearer " + user} }

func newServer(t *testing.T) *coretest.Server {
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&Address{}))
	auth := core.NewAuth(func(_ context.Context, token string) (*core.ContextUser, error) {
		return &core.ContextUser{ID: token}, nil
	})
	Routes(srv.Server, auth.Middleware())
	return srv
}

func createAs(srv *coretest.Server, user, body string) (a Address) {
	srv.Post("/me/addresses", body, as(user)).RequireStatus(http.StatusCreated).JSON(&a)
	return a
}

// #region isolation
func TestAnotherUsersRowDoesNotExist(t *testing.T) {
	t.Parallel()
	srv := newServer(t)
	// a user_id in the body is not a field of the request: the row is still ann's
	ann := createAs(srv, "ann", `{"label":"Home","line":"1 Main Road","user_id":"bob"}`)
	annPath := "/me/addresses/" + ann.ID
	srv.Put(annPath+"/default", nil, as("ann")).RequireStatus(http.StatusNoContent)

	for _, route := range []struct{ method, suffix, body string }{
		{"GET", "", ""}, {"PUT", "", body}, {"PUT", "/default", ""}, {"DELETE", "", ""},
	} {
		theirs := srv.Do(route.method, annPath+route.suffix, route.body, as("bob"))
		missing := srv.Do(route.method, "/me/addresses/"+utils.NewUUID()+route.suffix, route.body, as("bob"))
		theirs.RequireStatus(http.StatusNotFound)
		assert.Equal(t, missing.String(), theirs.String(), "bob must not learn that the id exists")
	}
	srv.Delete("/me/addresses/nope", as("bob")).RequireStatus(http.StatusNotFound)
	assert.EqualValues(t, 0, srv.Get("/me/addresses", as("bob")).Map()["total"])

	var after Address
	srv.Get(annPath, as("ann")).RequireStatus(http.StatusOK).JSON(&after)
	ann.IsDefault = true
	assert.Equal(t, ann, after, "nothing bob sent touched the row")
}

// #endregion isolation

func TestSetDefaultStaysInsideOneUser(t *testing.T) {
	t.Parallel()
	srv := newServer(t)
	ann, home, work := createAs(srv, "ann", body), createAs(srv, "bob", body), createAs(srv, "bob", body)

	for user, id := range map[string]string{"ann": ann.ID, "bob": home.ID} {
		srv.Put("/me/addresses/"+id+"/default", nil, as(user)).RequireStatus(http.StatusNoContent)
	}
	srv.Put("/me/addresses/"+work.ID+"/default", nil, as("bob")).RequireStatus(http.StatusNoContent)
	srv.Put("/me/addresses/"+ann.ID+"/default", nil, as("bob")).RequireStatus(http.StatusNotFound)

	isDefault := func(user, id string) any { return srv.Get("/me/addresses/"+id, as(user)).Map()["is_default"] }
	assert.Equal(t, true, isDefault("ann", ann.ID), "bob's change must not clear ann's default")
	assert.Equal(t, false, isDefault("bob", home.ID))
	assert.Equal(t, true, isDefault("bob", work.ID), "a refused request leaves bob's own default alone")
}

func TestNoUserMeansNoQuery(t *testing.T) {
	t.Parallel()
	srv := newServer(t)
	createAs(srv, "ann", body)
	srv.Get("/me/addresses").RequireStatus(http.StatusUnauthorized)

	ctx := srv.Context() // carries no user, like a route that forgot its middleware
	page, err := List(ctx, &core.PageOptions{})
	require.Nil(t, page)
	coretest.RequireIs(t, err, errmsgs.Unauthorized)
	coretest.RequireIs(t, SetDefault(ctx, "x"), errmsgs.Unauthorized)
	coretest.RequireIs(t, Delete(ctx, "x"), errmsgs.Unauthorized)
}
