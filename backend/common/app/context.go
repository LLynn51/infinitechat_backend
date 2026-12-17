// Package app wires the shared authoritative stores for independent services.
package app

import (
	"backend/common/account"
	"backend/common/messaging"
	"backend/common/social"
	"backend/common/storage"
	"backend/migrations"
	"context"
	"database/sql"
)

type Config struct {
	ProxySecret string
	DataSource  string
	OTPSecret   string
	AutoMigrate bool
}
type Context struct {
	DB       *sql.DB
	Accounts *account.Service
	Social   *social.Service
	Messages *messaging.Service
}

func Open(ctx context.Context, c Config) (*Context, error) {
	db, err := storage.Open(ctx, c.DataSource)
	if err != nil {
		return nil, err
	}
	if c.AutoMigrate {
		if err := migrations.Apply(ctx, db); err != nil {
			db.Close()
			return nil, err
		}
	}
	accounts, err := account.New(db, account.Config{OTPSecret: c.OTPSecret, ProxySecret: c.ProxySecret}, nil)
	if err != nil {
		db.Close()
		return nil, err
	}
	socialService := &social.Service{DB: db}
	return &Context{DB: db, Accounts: accounts, Social: socialService, Messages: &messaging.Service{DB: db, Social: socialService}}, nil
}
func (c *Context) Close() error { return c.DB.Close() }
