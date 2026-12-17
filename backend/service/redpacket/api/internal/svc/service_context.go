// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package svc

import (
	"backend/common/account"
	"backend/common/app"
	"backend/common/packet"
	"backend/service/redpacket/api/internal/config"
	"backend/service/redpacket/api/internal/middleware"
	"context"
	"github.com/zeromicro/go-zero/rest"
	"time"
)

type ServiceContext struct {
	Config  config.Config
	Auth    rest.Middleware
	Backend *app.Context
	Account *account.Service
	Packet  *packet.Service
}

func NewServiceContext(c config.Config) *ServiceContext {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	backend, err := app.Open(ctx, app.Config{ProxySecret: c.ProxySecret, DataSource: c.DataSource, OTPSecret: c.OTPSecret, AutoMigrate: c.AutoMigrate})
	if err != nil {
		panic(err)
	}
	if c.PacketTTLSeconds < 1 || c.PacketTTLSeconds > 86400 || c.ExpiryIntervalSeconds < 1 {
		backend.Close()
		panic("invalid packet TTL or expiry interval")
	}
	return &ServiceContext{
		Config:  c,
		Auth:    middleware.NewAuthMiddleware(backend.Accounts).Handle,
		Backend: backend, Account: backend.Accounts,
		Packet: &packet.Service{DB: backend.DB, Social: backend.Social, Messages: backend.Messages, TTL: time.Duration(c.PacketTTLSeconds) * time.Second},
	}
}

func (s *ServiceContext) Close() {
	if s.Backend != nil {
		s.Backend.Close()
	}
}
