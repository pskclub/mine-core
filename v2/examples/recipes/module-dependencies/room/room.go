// Package room owns the rooms table. It does not know who asks for seats.
package room

import (
	"net/http"

	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
)

var Full = core.New(http.StatusConflict, "ROOM_FULL", "the room does not have that many seats left")

type Room struct {
	ID        string `json:"id" gorm:"primaryKey;size:36"`
	Name      string `json:"name" gorm:"size:100;not null"`
	SeatsLeft int64  `json:"seats_left" gorm:"not null"`
}

func (Room) TableName() string { return "rooms" }

type Module struct{}

func New() *Module { return &Module{} }

func (*Module) Name() string { return "room" }

func (*Module) Routes(e *core.Server) {
	e.GET("/rooms/:id", func(c core.IHTTPContext) error {
		room, err := NewService(c).Find(c.Param("id"))
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, room)
	})
}

type Service struct{ ctx core.IContext }

func NewService(ctx core.IContext) *Service { return &Service{ctx: ctx} }

func (s *Service) Find(id string) (*Room, core.IError) {
	room, err := repository.New[Room](s.ctx).FindOne("id = ?", id)
	if err != nil {
		return nil, s.ctx.NewError(err, err)
	}
	return room, nil
}

// #region take
// TakeSeats satisfies the interface booking declared without importing it: Go
// matches the methods, and the composition root is where that is checked.
func (s *Service) TakeSeats(id string, seats int64) core.IError {
	n, err := repository.New[Room](s.ctx).Where("id = ? AND seats_left >= ?", id, seats).
		Affected().Update("seats_left", gorm.Expr("seats_left - ?", seats))
	if err != nil {
		return s.ctx.NewError(err, err)
	}
	if n == 0 {
		return Full
	}
	return nil
}

// #endregion take
