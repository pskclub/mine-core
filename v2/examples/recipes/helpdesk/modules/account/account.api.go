package account

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/account/service"
)

// What the composition root may hand to other modules.
type IAccountService = service.IAccountService

func NewAccountService(ctx core.IContext) IAccountService { return service.NewAccountService(ctx) }

// StaffPayload is a staff account to create at boot.
type StaffPayload = service.RegisterPayload
