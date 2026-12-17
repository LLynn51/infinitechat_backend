// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package svc

import (
	"context"
	"database/sql"
	"time"

	"backend/common/account"
	"backend/common/media"
	"backend/common/messaging"
	"backend/common/onboarding"
	"backend/common/social"
	"backend/common/storage"
	"backend/common/wallet"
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
	Media   *media.Service
	Wallet  *wallet.Service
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
		service, err := account.New(db, account.Config{ProxySecret: c.ProxySecret, OTPSecret: a.OTPSecret, AccessTTL: time.Duration(a.AccessMinutes) * time.Minute, RefreshTTL: time.Duration(a.RefreshDays) * 24 * time.Hour, BcryptCost: a.BcryptCost, WSURL: a.WSURL}, &account.Delivery{Config: account.DeliveryConfig{SMTPHost: a.SMTPHost, SMTPPort: a.SMTPPort, SMTPUser: a.SMTPUser, SMTPPassword: a.SMTPPassword, SMTPFrom: a.SMTPFrom, SMTPRequireTLS: a.SMTPRequireTLS, SMTPInsecureLocal: a.SMTPInsecureLocal, SMSURL: a.SMSURL, SMSKey: a.SMSKey}})
		if err != nil {
			db.Close()
			panic(err)
		}
		result.DB = db
		result.Account = service
		result.Social = &social.Service{DB: db}
		result.Wallet = &wallet.Service{DB: db}
		onboard := &onboarding.Service{DB: db, Social: result.Social, Config: onboarding.Config{BotID: a.OnboardingBotID, Name: a.BotName, Greeting: a.BotGreeting, Help: a.BotHelp, InitialBalanceFen: a.InitialBalanceFen}}
		if err := onboard.Ensure(ctx); err != nil {
			db.Close()
			panic(err)
		}
		service.AfterRegister = onboard.AfterRegister
		if c.Minio.Endpoint != "" {
			m, err := media.New(ctx, db, media.Config{Endpoint: c.Minio.Endpoint, PublicEndpoint: c.Minio.PublicEndpoint, Region: c.Minio.Region, AccessKey: c.Minio.AccessKey, SecretKey: c.Minio.SecretKey, Bucket: c.Minio.Bucket, BaseURL: c.Minio.BaseURL})
			if err != nil {
				db.Close()
				panic(err)
			}
			messages := &messaging.Service{DB: db, Social: result.Social}
			m.Access = func(ctx context.Context, actor, sid int64) error {
				_, _, err := messages.CanRead(ctx, db, actor, sid)
				return err
			}
			result.Media = m
		}
	}
	result.Auth = middleware.NewAuthMiddleware(result.Account).Handle
	return result
}

func (s *ServiceContext) Close() {
	if s.DB != nil {
		s.DB.Close()
	}
}
