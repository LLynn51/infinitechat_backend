package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"os"
	"time"

	"backend/common/storage"
	"backend/migrations"
)

func main() {
	status := flag.Bool("status", false, "show applied versions without changing schema")
	flag.Parse()
	dsn := os.Getenv("MYSQL_DSN")
	if dsn == "" {
		log.Fatal("MYSQL_DSN must be set; credentials are never read from command-line flags")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db, err := storage.Open(ctx, dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if !*status {
		if err := migrations.Apply(ctx, db); err != nil {
			log.Fatal(err)
		}
	}
	versions, err := migrations.Status(ctx, db)
	if err != nil {
		log.Fatal(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(versions); err != nil {
		log.Fatal(err)
	}
}
