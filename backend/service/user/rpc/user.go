package main

import (
	"backend/common/runtimeconfig"
	rpcserver "backend/service/user/rpc/server"
	"flag"
	"fmt"
	"log"

	"backend/service/user/rpc/internal/config"
	"backend/service/user/rpc/internal/server"
	"backend/service/user/rpc/internal/svc"
	"backend/service/user/rpc/user"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

var configFile = flag.String("f", "etc/user.yaml", "the config file")

func main() {
	runtimeconfig.MustLoadSecrets()
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c, conf.UseEnv())
	ctx := svc.NewServiceContext(c)
	defer ctx.Close()
	if len(c.RPCSecret) < 32 {
		log.Fatal("RPCSecret must contain at least 32 bytes")
	}

	s := zrpc.MustNewServer(c.RpcServerConf, func(grpcServer *grpc.Server) {
		user.RegisterUserRpcServer(grpcServer, server.NewUserRpcServer(ctx))

		if c.Mode == service.DevMode || c.Mode == service.TestMode {
			reflection.Register(grpcServer)
		}
	})
	defer s.Stop()
	s.AddUnaryInterceptors(rpcserver.Authorize(c.RPCSecret))

	fmt.Printf("Starting rpc server at %s...\n", c.ListenOn)
	s.Start()
}
