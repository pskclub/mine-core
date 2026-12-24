// Package emsgs declares the errors this service defines itself, one file per
// module. The code is what a client branches on, so it is written once, here.
package emsgs

import (
	"net/http"

	core "github.com/pskclub/mine-core/v2"
)

// Errors of the account module.
var (
	EmailTaken = core.New(http.StatusConflict, "EMAIL_TAKEN", "this email is already registered")
	// InvalidCredentials answers both an unknown email and a wrong password:
	// telling them apart lets anyone find out who has an account.
	InvalidCredentials = core.New(http.StatusUnauthorized, "INVALID_CREDENTIALS", "email or password is incorrect")
)
