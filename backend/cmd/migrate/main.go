package main

import (
	"backend/common/runtimeconfig"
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
	runtimeconfig.MustLoadSecrets()
	status := flag.Bool("status", false, "show applied versions without changing schema")
	flag.Parse()
	dsn, err := storage.EnvironmentDSN()
	if err != nil {
		log.Fatal(err)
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
