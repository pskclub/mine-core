// Package moduledependencies is the composition root of a two-module service:
// booking needs seats from room, and neither package imports the other.
package moduledependencies

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/module-dependencies/booking"
	"github.com/pskclub/mine-core/v2/examples/recipes/module-dependencies/room"
)

// #region root
// Modules is the only place that knows both sides. Swapping room for a service
// behind HTTP one day changes this function and nothing in booking.
func Modules() (*core.ModuleSet, core.IError) {
	rooms := func(ctx core.IContext) booking.Rooms { return room.NewService(ctx) }

	return core.NewModules(
		room.New(),
		booking.New(rooms),
	)
}

// #endregion root
