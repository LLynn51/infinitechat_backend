// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package config

import (
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/rest"
)

type Config struct {
	rest.RestConf
	DataSource string
	Redis      redis.RedisConf
	Cache      cache.CacheConf `json:",optional"`
	Etcd       struct {
		Endpoints   []string
		Prefix      string
		RegisterKey string `json:",optional"`
		PublicIP    string `json:",optional"`
	}
	Kafka struct {
		Brokers []string
	}
	Minio struct {
		Endpoint  string
		AccessKey string
		SecretKey string
		Bucket    string
	}
}
