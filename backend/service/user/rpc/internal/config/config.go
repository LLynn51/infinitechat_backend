package config

import (
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/zrpc"
)

type Config struct {
	zrpc.RpcServerConf
	DataSource  string
	RPCSecret   string `json:",optional"`
	AutoMigrate bool   `json:",default=false"`
	UserRedis   redis.RedisConf
	Cache       cache.CacheConf `json:",optional"`
}
