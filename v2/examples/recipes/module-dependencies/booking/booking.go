// Package booking takes bookings. What it needs from the room module is written
// down here, in its own words.
package booking

import (
	"net/http"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

type Booking struct {
	ID     string `json:"id" gorm:"primaryKey;size:36"`
	RoomID string `json:"room_id" gorm:"size:36;not null;uniqueIndex:idx_bookings_room_email"`
	Email  string `json:"email" gorm:"size:255;not null;uniqueIndex:idx_bookings_room_email"`
	Seats  int64  `json:"seats" gorm:"not null"`
}

func (Booking) TableName() string { return "bookings" }

// #region needs
// Rooms is the one thing booking asks of rooms. The room service has more
// methods; naming one here is what lets the rest change without asking us.
type Rooms interface {
	TakeSeats(roomID string, seats int64) core.IError
}

// RoomsFor builds a Rooms for one context. A value would be bound to whichever
// request, or none, existed when it was made.
type RoomsFor func(ctx core.IContext) Rooms

type Module struct{ rooms RoomsFor }

func New(rooms RoomsFor) *Module { return &Module{rooms: rooms} }

func (*Module) Name() string { return "booking" }

// #endregion needs

func (m *Module) Routes(e *core.Server) {
	e.POST("/bookings", m.create)
}

type createRequest struct {
	RoomID *string `json:"room_id"`
	Email  *string `json:"email"`
	Seats  *int64  `json:"seats"`
}

func (r *createRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("room_id", r.RoomID).Required()
	v.Str("email", r.Email).Trim().Lower().Required().Email()
	v.Int("seats", r.Seats).Required().Between(1, 10)

	return v.Error()
}

func (m *Module) create(c core.IHTTPContext) error {
	input := &createRequest{}
	if err := c.BindWithValidate(input); err != nil {
		return err
	}
	booking := &Booking{ID: utils.NewUUID(), RoomID: *input.RoomID, Email: *input.Email, Seats: *input.Seats}
	if err := NewService(c, m.rooms).Create(booking); err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, booking)
}

type Service struct {
	ctx   core.IContext
	rooms RoomsFor
}

func NewService(ctx core.IContext, rooms RoomsFor) *Service { return &Service{ctx: ctx, rooms: rooms} }

// #region use
// Create passes the transaction's ctx to the factory, so the seats that room
// takes come back when the booking cannot be written.
func (s *Service) Create(booking *Booking) core.IError {
	return core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError {
		if err := s.rooms(ctx).TakeSeats(booking.RoomID, booking.Seats); err != nil {
			return err
		}
		if err := repository.New[Booking](ctx).Create(booking); err != nil {
			return ctx.NewError(err, err)
		}
		return nil
	})
}

// #endregion use
