package service

import (
	"time"

	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/models"
)

type RegisterPayload struct {
	Email    string
	FullName string
	Password string
}

type Session struct {
	Token     string          `json:"token"`
	ExpiresAt time.Time       `json:"expires_at"`
	Account   *models.Account `json:"account"`
}
