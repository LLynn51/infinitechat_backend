// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package config

import (
	registry "backend/common/etcd"
	"github.com/zeromicro/go-zero/rest"
)

type Config struct {
	rest.RestConf
	ProxySecret           string          `json:",optional"`
	Registry              registry.Config `json:",optional"`
	DataSource            string
	OTPSecret             string
	AutoMigrate           bool `json:",default=false"`
	PacketTTLSeconds      int  `json:",default=86400"`
	ExpiryIntervalSeconds int  `json:",default=1"`
}
