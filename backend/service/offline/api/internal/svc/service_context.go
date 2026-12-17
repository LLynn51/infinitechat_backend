// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package svc

import (
	"backend/common/account"
	"backend/common/app"
	"backend/common/messaging"
	"backend/common/notifications"
	"backend/service/offline/api/internal/config"
	"backend/service/offline/api/internal/middleware"
	"context"
	"database/sql"
	"github.com/zeromicro/go-zero/rest"
	"time"
)

type ServiceContext struct {
	Config        config.Config
	Auth          rest.Middleware
	DB            *sql.DB
	Account       *account.Service
	Messages      *messaging.Service
	Notifications *notifications.Service
}

func NewServiceContext(c config.Config) *ServiceContext {
	result := &ServiceContext{Config: c}
	if c.DataSource != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		backend, err := app.Open(ctx, app.Config{ProxySecret: c.ProxySecret, DataSource: c.DataSource, OTPSecret: c.OTPSecret, AutoMigrate: c.AutoMigrate})
		if err != nil {
			panic(err)
		}
		result.DB = backend.DB
		result.Account = backend.Accounts
		result.Messages = backend.Messages
		result.Notifications = &notifications.Service{DB: backend.DB}
	}
	result.Auth = middleware.NewAuthMiddleware(result.Account).Handle
	return result
}

func (s *ServiceContext) Close() {
	if s.DB != nil {
		s.DB.Close()
	}
}
