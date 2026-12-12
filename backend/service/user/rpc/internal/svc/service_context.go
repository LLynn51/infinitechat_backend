package svc

import (
	"backend/common/social"
	"backend/common/storage"
	"backend/migrations"
	"backend/service/user/rpc/internal/config"
	"context"
	"database/sql"
	"time"
)

type ServiceContext struct {
	Config config.Config
	DB     *sql.DB
	Social *social.Service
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
		if c.AutoMigrate {
			if err := migrations.Apply(ctx, db); err != nil {
				db.Close()
				panic(err)
			}
		}
		result.DB = db
		result.Social = &social.Service{DB: db}
	}
	return result
}

func (s *ServiceContext) Close() {
	if s.DB != nil {
		s.DB.Close()
	}
}
