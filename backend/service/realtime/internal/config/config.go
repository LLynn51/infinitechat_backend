package config

import (
	registry "backend/common/etcd"
	"backend/common/kafka"
)

type Config struct {
	ProxySecret    string          `json:",optional"`
	Registry       registry.Config `json:",optional"`
	Bus            kafka.Config    `json:",optional"`
	AdvertiseWSURL string          `json:",optional"`
	Name           string
	Host           string
	Port           int
	WebSocketPort  int
	DataSource     string
	OTPSecret      string
	AutoMigrate    bool
	AllowedOrigins []string
}
