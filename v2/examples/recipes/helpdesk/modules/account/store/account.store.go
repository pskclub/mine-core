package store

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/models"
	"github.com/pskclub/mine-core/v2/repository"
)

func Account(ctx core.IContext) *repository.Repo[models.Account] {
	return repository.New[models.Account](ctx)
}
