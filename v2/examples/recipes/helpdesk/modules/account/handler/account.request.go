package handler

import (
	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/valid"
)

// bcrypt reads 72 bytes, not 72 characters: a Thai password is three bytes each.
const maxPasswordBytes = 72

type RegisterRequest struct {
	Email    *string `json:"email"`
	FullName *string `json:"full_name"`
	Password *string `json:"password"`
}

func (r *RegisterRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("email", r.Email).Trim().Lower().Required().Email().Max(255)
	v.Str("full_name", r.FullName).Trim().Required().Max(120)
	v.Str("password", r.Password).Required().Min(8).
		Custom("PASSWORD_TOO_LONG", r.Password != nil && len(*r.Password) <= maxPasswordBytes).
		Message("The password field must not exceed 72 bytes")

	return v.Error()
}

type LoginRequest struct {
	Email    *string `json:"email"`
	Password *string `json:"password"`
}

func (r *LoginRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("email", r.Email).Trim().Lower().Required()
	v.Str("password", r.Password).Required()

	return v.Error()
}
