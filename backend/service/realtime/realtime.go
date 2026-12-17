package main

import (
	"backend/common/runtimeconfig"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"backend/common/app"
	registry "backend/common/etcd"
	"backend/common/kafka"
	"backend/common/observability"
	"backend/common/realtime"
	"backend/service/realtime/internal/config"
	"github.com/zeromicro/go-zero/core/conf"
)

func main() {
	runtimeconfig.MustLoadSecrets()
	file := flag.String("f", "etc/realtime.yaml", "configuration file")
	flag.Parse()
	var c config.Config
	conf.MustLoad(*file, &c, conf.UseEnv())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 30*time.Second)
	backend, err := app.Open(startup, app.Config{ProxySecret: c.ProxySecret, DataSource: c.DataSource, OTPSecret: c.OTPSecret, AutoMigrate: c.AutoMigrate})
	cancel()
	if err != nil {
		log.Fatal(err)
	}
	defer backend.Close()
	hub := realtime.New(backend.Accounts, backend.Messages, realtime.Config{AllowedOrigins: c.AllowedOrigins, Distributed: len(c.Bus.Brokers) > 0})
	defer hub.Close()
	if len(c.Bus.Brokers) > 0 {
		startup, cancel := context.WithTimeout(ctx, 30*time.Second)
		bus, err := kafka.New(startup, backend.DB, c.Bus)
		cancel()
		if err != nil {
			log.Fatal(err)
		}
		defer bus.Close()
		node := c.Registry.NodeID
		if node == "" {
			node, _ = os.Hostname()
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			if err := bus.Consume(ctx, node, hub.AcceptEvent); err != nil && ctx.Err() == nil {
				log.Printf("event consumer stopped: %v", err)
				stop()
			}
		}()
		defer func() { stop(); <-done }()
	}
	registration, err := registry.Start(ctx, c.Registry, registry.Endpoint{Service: "realtime", WSURL: c.AdvertiseWSURL})
	if err != nil {
		log.Fatal(err)
	}
	defer registration.Close()
	health := http.NewServeMux()
	health.HandleFunc("GET /metrics", observability.Metrics(backend.DB, hub.Online))
	health.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"service": c.Name, "status": "ok", "online": hub.Online()})
	})
	health.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		check, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if err := backend.DB.PingContext(check); err != nil {
			http.Error(w, "database unavailable", 503)
			return
		}
		w.WriteHeader(200)
	})
	wsMux := http.NewServeMux()
	wsMux.HandleFunc("/ws/chat", hub.Handle)
	servers := []*http.Server{{Addr: fmt.Sprintf("%s:%d", c.Host, c.Port), Handler: health, ReadHeaderTimeout: 5 * time.Second}, {Addr: fmt.Sprintf("%s:%d", c.Host, c.WebSocketPort), Handler: wsMux, ReadHeaderTimeout: 5 * time.Second}}
	failures := make(chan error, 2)
	for _, server := range servers {
		go func(s *http.Server) { failures <- s.ListenAndServe() }(server)
	}
	log.Printf("realtime listening on %s:%d; websocket on %s:%d", c.Host, c.Port, c.Host, c.WebSocketPort)
	select {
	case <-ctx.Done():
	case err := <-failures:
		if err != http.ErrServerClosed {
			log.Printf("server stopped: %v", err)
		}
	}
	hub.Close()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, server := range servers {
		server.Shutdown(shutdown)
	}
}
