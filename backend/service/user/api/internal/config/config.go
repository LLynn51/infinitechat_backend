// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package config

import (
	registry "backend/common/etcd"
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/rest"
)

type Config struct {
	rest.RestConf
	DataSource  string
	ProxySecret string          `json:",optional"`
	Registry    registry.Config `json:",optional"`
	Account     AccountConfig   `json:",optional"`
	Redis       redis.RedisConf
	Cache       cache.CacheConf `json:",optional"`
	Etcd        struct {
		Endpoints   []string
		Prefix      string
		RegisterKey string `json:",optional"`
		PublicIP    string `json:",optional"`
	}
	Kafka struct {
		Brokers []string
	}
	Minio struct {
		PublicEndpoint string `json:",optional"`
		Region         string `json:",default=us-east-1"`
		Endpoint       string
		AccessKey      string
		SecretKey      string
		Bucket         string
		BaseURL        string `json:",default=http://127.0.0.1:8104"`
	}
}

type AccountConfig struct {
	OnboardingBotID   int64  `json:",default=0"`
	BotName           string `json:",optional"`
	BotGreeting       string `json:",optional"`
	BotHelp           string `json:",optional"`
	InitialBalanceFen int64  `json:",default=0"`
	OTPSecret         string `json:",optional"`
	AccessMinutes     int    `json:",default=15"`
	RefreshDays       int    `json:",default=7"`
	BcryptCost        int    `json:",default=12"`
	WSURL             string `json:",optional"`
	AutoMigrate       bool   `json:",default=false"`
	SMTPHost          string `json:",optional"`
	SMTPPort          int    `json:",default=587"`
	SMTPUser          string `json:",optional"`
	SMTPPassword      string `json:",optional"`
	SMTPFrom          string `json:",optional"`
	SMTPRequireTLS    bool   `json:",default=true"`
	SMTPInsecureLocal bool   `json:",optional"`
	SMSURL            string `json:",optional"`
	SMSKey            string `json:",optional"`
}
