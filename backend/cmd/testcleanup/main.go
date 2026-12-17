// testcleanup only removes the three fixed acceptance identities in *_test DBs.
package main

import (
	"backend/common/runtimeconfig"
	"backend/common/storage"
	"backend/internal/testkit"
	"backend/migrations"
	"context"
	"flag"
	"log"
	"time"
)

func main() {
	runtimeconfig.MustLoadSecrets()
	apply := flag.Bool("apply", false, "clean the fixed acceptance test users")
	flag.Parse()
	if !*apply {
		log.Fatal("explicit -apply required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dsn, err := storage.EnvironmentDSN()
	if err != nil {
		log.Fatal(err)
	}
	db, err := storage.Open(ctx, dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	var schema string
	if err := db.QueryRow("SELECT DATABASE()").Scan(&schema); err != nil {
		log.Fatal(err)
	}
	if schema != "infinitechat_acceptance_test" {
		log.Fatal("acceptance cleanup requires its dedicated test database")
	}
	if err := migrations.Apply(ctx, db); err != nil {
		log.Fatal(err)
	}
	if err := testkit.CleanUsers(ctx, db, "chat-a@infinitechat.test", "chat-b@infinitechat.test", "chat-c@infinitechat.test"); err != nil {
		log.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM verification_code WHERE account IN ('chat-a@infinitechat.test','chat-b@infinitechat.test','chat-c@infinitechat.test')"); err != nil {
		log.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM auth_rate_limit"); err != nil {
		log.Fatal(err)
	}
	log.Print("fixed acceptance identities cleaned")
}
