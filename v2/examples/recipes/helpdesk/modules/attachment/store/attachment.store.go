package store

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/models"
	"github.com/pskclub/mine-core/v2/repository"
)

func Attachment(ctx core.IContext) *repository.Repo[models.Attachment] {
	return repository.New[models.Attachment](ctx)
}
