package main

import (
	"backend/common/packet"
	"backend/common/storage"
	"context"
	"encoding/json"
	"log"
	"os"
	"time"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, err := storage.Open(ctx, os.Getenv("MYSQL_DSN"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	report, err := (&packet.Service{DB: db}).Reconcile(ctx)
	if err != nil {
		log.Fatal(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
		log.Fatal(err)
	}
	if len(report.Violations) > 0 {
		os.Exit(2)
	}
}
