// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package svc

import (
	"context"
	"database/sql"
	"time"

	"backend/common/account"
	"backend/common/social"
	"backend/common/storage"
	"backend/migrations"
	"backend/service/user/api/internal/config"
	"backend/service/user/api/internal/middleware"
	"github.com/zeromicro/go-zero/rest"
)

type ServiceContext struct {
	Config  config.Config
	DB      *sql.DB
	Account *account.Service
	Social  *social.Service
	Auth    rest.Middleware
}

func NewServiceContext(c config.Config) *ServiceContext {
	result := &ServiceContext{Config: c}
	if c.DataSource != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		db, err := storage.Open(ctx, c.DataSource)
		if err != nil {
			panic(err)
		}
		if c.Account.AutoMigrate {
			if err := migrations.Apply(ctx, db); err != nil {
				db.Close()
				panic(err)
			}
		}
		a := c.Account
		service, err := account.New(db, account.Config{OTPSecret: a.OTPSecret, AccessTTL: time.Duration(a.AccessMinutes) * time.Minute, RefreshTTL: time.Duration(a.RefreshDays) * 24 * time.Hour, BcryptCost: a.BcryptCost, WSURL: a.WSURL}, &account.Delivery{Config: account.DeliveryConfig{SMTPHost: a.SMTPHost, SMTPPort: a.SMTPPort, SMTPUser: a.SMTPUser, SMTPPassword: a.SMTPPassword, SMTPFrom: a.SMTPFrom, SMTPRequireTLS: a.SMTPRequireTLS, SMSURL: a.SMSURL, SMSKey: a.SMSKey}})
		if err != nil {
			db.Close()
			panic(err)
		}
		result.DB = db
		result.Account = service
		result.Social = &social.Service{DB: db}
	}
	result.Auth = middleware.NewAuthMiddleware(result.Account).Handle
	return result
}

func (s *ServiceContext) Close() {
	if s.DB != nil {
		s.DB.Close()
	}
}
