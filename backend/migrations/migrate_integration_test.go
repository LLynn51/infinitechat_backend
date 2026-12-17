package migrations_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"backend/common/storage"
	"backend/migrations"
)

func testDatabase(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("MYSQL_MIGRATIONS_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_MIGRATIONS_TEST_DSN not set; run deploy/local/verify.ps1 -Integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := storage.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var name string
	if err := db.QueryRow("SELECT DATABASE()").Scan(&name); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(name, "_test") {
		t.Fatal("integration database name must end in _test")
	}
	return db
}

func TestIntegrationMigrationsAndTransactions(t *testing.T) {
	db := testDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var sessionZone string
	if err := db.QueryRowContext(ctx, "SELECT @@session.time_zone").Scan(&sessionZone); err != nil || sessionZone != "+00:00" {
		t.Fatalf("database session not in UTC: %q %v", sessionZone, err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 3)
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- migrations.Apply(ctx, db) }()
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	versions, err := migrations.Status(ctx, db)
	if err != nil || len(versions) == 0 || versions[0].Dirty {
		t.Fatalf("invalid migration status: %+v %v", versions, err)
	}
	// Simulate a process crash after MySQL committed index DDL, before marking
	// the migration complete. The existing definition must resume unchanged.
	if _, err := db.Exec("UPDATE schema_migrations SET dirty=TRUE WHERE name='010_events.sql'"); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal("index migration could not resume", err)
	}
	var indexColumns string
	if err := db.QueryRow("SELECT GROUP_CONCAT(column_name ORDER BY seq_in_index) FROM information_schema.statistics WHERE table_schema=DATABASE() AND table_name='event_outbox' AND index_name='idx_outbox_stream'").Scan(&indexColumns); err != nil || indexColumns != "topic,aggregate_key,published_at,created_at,event_id" {
		t.Fatal("incorrect outbox stream index", indexColumns, err)
	}
	for _, table := range []string{"user", "friend", "apply_friend", "session", "user_session", "user_balance", "balance_log", "message", "system_notification", "red_packet", "red_packet_receive"} {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name=?", table).Scan(&count); err != nil || count != 1 {
			t.Fatalf("table %s: %d %v", table, count, err)
		}
	}
	const fixtureID = -900000001
	t.Cleanup(func() { db.Exec("DELETE FROM user_balance WHERE user_id=?", fixtureID) })
	wantErr := errors.New("rollback fixture")
	err = storage.WithinTx(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO user_balance(user_id,balance) VALUES(?,100)", fixtureID); err != nil {
			return err
		}
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM user_balance WHERE user_id=?", fixtureID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rollback failed: %d %v", count, err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("expected callback panic")
			}
		}()
		_ = storage.WithinTx(ctx, db, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, "INSERT INTO user_balance(user_id,balance) VALUES(?,100)", fixtureID); err != nil {
				t.Fatal(err)
			}
			panic("rollback panic")
		})
	}()
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM user_balance WHERE user_id=?", fixtureID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("panic rollback failed: %d %v", count, err)
	}
	if err := storage.WithinTx(ctx, db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO user_balance(user_id,balance) VALUES(?,100)", fixtureID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO user_balance(user_id,balance) VALUES(?,100)", fixtureID); err == nil {
		t.Fatal("duplicate balance account was accepted")
	}
	// Concurrent starts must reject changed history rather than silently
	// accepting a modified schema definition.
	original := versions[0].Checksum
	if _, err := db.ExecContext(ctx, "UPDATE schema_migrations SET checksum=? WHERE name=?", strings.Repeat("0", 64), versions[0].Name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("UPDATE schema_migrations SET checksum=? WHERE name=?", original, versions[0].Name) })
	if err := migrations.Apply(ctx, db); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum protection, got %v", err)
	}
}
