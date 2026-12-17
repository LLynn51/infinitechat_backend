package main

import (
	"backend/common/events"
	"backend/common/kafka"
	"backend/common/observability"
	"backend/common/runtimeconfig"
	"backend/common/storage"
	"backend/migrations"
	"context"
	"encoding/json"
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

type config struct {
	Name, Host, DataSource string
	Port                   int
	AutoMigrate            bool
	Bus                    kafka.Config
}

func main() {
	runtimeconfig.MustLoadSecrets()
	file := flag.String("f", "etc/eventbus.yaml", "configuration file")
	flag.Parse()
	var c config
	conf.MustLoad(*file, &c, conf.UseEnv())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	db, err := storage.Open(startup, c.DataSource)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if c.AutoMigrate {
		if err := migrations.Apply(startup, db); err != nil {
			log.Fatal(err)
		}
	}
	bus, err := kafka.New(startup, db, c.Bus)
	if err != nil {
		log.Fatal(err)
	}
	defer bus.Close()
	worker := &events.Outbox{DB: db, Sink: bus}
	finished := make(chan struct{})
	go func() { defer close(finished); worker.Run(ctx, 100*time.Millisecond) }()
	defer func() { stop(); <-finished }()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", observability.Metrics(db, nil))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"service": "eventbus", "status": "ok"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		check, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if db.PingContext(check) != nil {
			http.Error(w, "database unavailable", 503)
			return
		}
		w.WriteHeader(200)
	})
	server := &http.Server{Addr: fmt.Sprintf("%s:%d", c.Host, c.Port), Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	fail := make(chan error, 1)
	go func() { fail <- server.ListenAndServe() }()
	log.Printf("eventbus listening on %s", server.Addr)
	select {
	case <-ctx.Done():
	case err := <-fail:
		if err != http.ErrServerClosed {
			log.Printf("eventbus stopped: %v", err)
		}
	}
	stop()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	server.Shutdown(shutdown)
}
