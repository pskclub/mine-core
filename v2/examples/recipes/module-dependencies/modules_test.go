package moduledependencies_test

import (
	"go/parser"
	"go/token"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	moduledependencies "github.com/pskclub/mine-core/v2/examples/recipes/module-dependencies"
	"github.com/pskclub/mine-core/v2/examples/recipes/module-dependencies/booking"
	"github.com/pskclub/mine-core/v2/examples/recipes/module-dependencies/room"
	"github.com/pskclub/mine-core/v2/repository"
)

// #region fake
// fakeRooms stands in for the whole room module: one method, no table.
type fakeRooms struct {
	err   core.IError
	taken int64
}

func (f *fakeRooms) TakeSeats(_ string, seats int64) core.IError {
	if f.err != nil {
		return f.err
	}
	f.taken += seats
	return nil
}

func TestBooking_withoutTheRoomModule(t *testing.T) {
	t.Parallel()
	noSeats := core.New(http.StatusConflict, "NO_SEATS", "no seats")

	for name, tc := range map[string]struct {
		rooms  *fakeRooms
		status int
		rows   int64
	}{
		"seats taken": {&fakeRooms{}, http.StatusCreated, 1},
		"no seats":    {&fakeRooms{err: noSeats}, http.StatusConflict, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := coretest.NewServer(t, coretest.WithAutoMigrate(&booking.Booking{}))
			mods, err := core.NewModules(booking.New(func(core.IContext) booking.Rooms { return tc.rooms }))
			coretest.RequireNoError(t, err)

			srv.Mount(mods).Post("/bookings", map[string]any{"room_id": "r1", "email": "a@example.com", "seats": 2}).
				RequireStatus(tc.status)

			n, err := repository.New[booking.Booking](srv.Context()).Count()
			coretest.RequireNoError(t, err)
			assert.Equal(t, tc.rows, n)
		})
	}
}

// #endregion fake

// #region real
func TestModules_seatsComeBackWhenTheBookingFails(t *testing.T) {
	t.Parallel()
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&booking.Booking{}, &room.Room{}))
	mods, err := moduledependencies.Modules()
	coretest.RequireNoError(t, err)
	srv.Mount(mods)
	coretest.RequireNoError(t, repository.New[room.Room](srv.Context()).
		Create(&room.Room{ID: "r1", Name: "ห้องใหญ่", SeatsLeft: 5}))

	body := map[string]any{"room_id": "r1", "email": "a@example.com", "seats": 2}
	srv.Post("/bookings", body).RequireStatus(http.StatusCreated)
	// the same person again: room gives the seats, then the unique index refuses
	srv.Post("/bookings", body).RequireStatus(http.StatusConflict)

	left := srv.Get("/rooms/r1").RequireStatus(http.StatusOK).Map()["seats_left"]
	assert.EqualValues(t, 3, left, "the second pair of seats was rolled back with the booking")
}

// #endregion real

// #region arch
func TestModules_doNotImportEachOther(t *testing.T) {
	t.Parallel()
	for file, forbidden := range map[string]string{
		"booking/booking.go": "module-dependencies/room",
		"room/room.go":       "module-dependencies/booking",
	} {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
		require.NoError(t, err)
		for _, imported := range parsed.Imports {
			assert.NotContains(t, imported.Path.Value, forbidden, file)
		}
	}
}

// #endregion arch
