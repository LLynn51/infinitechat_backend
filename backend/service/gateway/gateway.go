package main

import (
	"backend/common/app"
	registry "backend/common/etcd"
	"backend/common/gateway"
	"backend/common/runtimeconfig"
	"backend/service/gateway/internal/config"
	"context"
	"flag"
	"fmt"
	"github.com/zeromicro/go-zero/core/conf"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	runtimeconfig.MustLoadSecrets()
	file := flag.String("f", "etc/gateway.yaml", "configuration file")
	flag.Parse()
	var c config.Config
	conf.MustLoad(*file, &c, conf.UseEnv())
	if len(c.ProxySecret) < 32 {
		log.Fatal("Gateway ProxySecret requires at least 32 bytes")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	backend, err := app.Open(startup, app.Config{DataSource: c.DataSource, OTPSecret: c.OTPSecret, ProxySecret: c.ProxySecret})
	if err != nil {
		log.Fatal(err)
	}
	defer backend.Close()
	client, err := registry.NewClient(c.Registry)
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()
	resolver, err := registry.NewResolver(ctx, client, c.Registry.Prefix)
	if err != nil {
		log.Fatal(err)
	}
	defer resolver.Close()
	handler := gateway.New(backend.Accounts, resolver, c.AllowedOrigins, c.ProxySecret)
	if err := handler.SetTrustedProxies(c.TrustedProxyCIDRs); err != nil {
		log.Fatal(err)
	}
	defer handler.Close()
	server := &http.Server{Addr: fmt.Sprintf("%s:%d", c.Host, c.Port), Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	log.Printf("gateway listening on %s", server.Addr)
	select {
	case <-ctx.Done():
	case err := <-done:
		if err != http.ErrServerClosed {
			log.Printf("gateway stopped: %v", err)
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	server.Shutdown(shutdown)
}
