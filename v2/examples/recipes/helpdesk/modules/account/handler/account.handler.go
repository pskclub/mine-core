package handler

import (
	"net/http"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/account/service"
	"github.com/pskclub/mine-core/v2/utils"
)

type AccountHandler struct{}

func (AccountHandler) Register(c core.IHTTPContext) error {
	input := &RegisterRequest{}
	if err := c.BindWithValidate(input); err != nil {
		return err
	}
	payload, _ := utils.Copy[service.RegisterPayload](input)

	account, err := service.NewAccountService(c).Register(&payload)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, account)
}

func (AccountHandler) Login(c core.IHTTPContext) error {
	input := &LoginRequest{}
	if err := c.BindWithValidate(input); err != nil {
		return err
	}
	session, err := service.NewAccountService(c).Login(*input.Email, *input.Password)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, session)
}

func (AccountHandler) Me(c core.IHTTPContext) error {
	account, err := service.NewAccountService(c).Find(c.GetUser().ID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, account)
}
