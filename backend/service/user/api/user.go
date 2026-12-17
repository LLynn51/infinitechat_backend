// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package main

import (
	"backend/common/authhttp"
	registry "backend/common/etcd"
	"backend/common/runtimeconfig"
	"context"
	"flag"
	"fmt"

	"backend/service/user/api/internal/config"
	"backend/service/user/api/internal/handler"
	"backend/service/user/api/internal/svc"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/rest"
)

var configFile = flag.String("f", "etc/user-api.yaml", "the config file")

func main() {
	runtimeconfig.MustLoadSecrets()
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c, conf.UseEnv())

	server := rest.MustNewServer(c.RestConf)
	defer server.Stop()

	ctx := svc.NewServiceContext(c)
	defer ctx.Close()
	registration, err := registry.Start(context.Background(), c.Registry, registry.Endpoint{Service: "user.api"})
	if err != nil {
		panic(err)
	}
	defer registration.Close()
	authhttp.InstallErrorHandler()
	server.Use(authhttp.Guard(ctx.Account))
	handler.RegisterHandlers(server, ctx)

	fmt.Printf("Starting server at %s:%d...\n", c.Host, c.Port)
	server.Start()
}
