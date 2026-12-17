package config

import registry "backend/common/etcd"

type Config struct {
	Name              string
	Host              string
	Port              int
	DataSource        string
	OTPSecret         string
	ProxySecret       string
	Registry          registry.Config
	AllowedOrigins    []string
	TrustedProxyCIDRs []string `json:",optional"`
}
