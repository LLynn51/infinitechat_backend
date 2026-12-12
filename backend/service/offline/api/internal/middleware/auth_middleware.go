// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package middleware

import (
	"backend/common/account"
	"backend/common/authhttp"
	"net/http"
)

type AuthMiddleware struct {
	service *account.Service
}

func NewAuthMiddleware(service *account.Service) *AuthMiddleware {
	return &AuthMiddleware{service: service}
}

func (m *AuthMiddleware) Handle(next http.HandlerFunc) http.HandlerFunc {
	return authhttp.Authenticate(m.service)(next)
}
