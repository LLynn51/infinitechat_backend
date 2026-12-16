package integration_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"backend/common/account"
	"backend/common/messaging"
	"backend/common/social"
	"backend/common/storage"
	"backend/internal/testkit"
	"backend/migrations"
	"golang.org/x/crypto/bcrypt"
)

type fixture struct {
	DB        *sql.DB
	Accounts  *account.Service
	Social    *social.Service
	Messages  *messaging.Service
	Users     []account.Login
	SessionID int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN required")
	}
	ctx := context.Background()
	db, err := storage.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var schema string
	if err := db.QueryRow("SELECT DATABASE()").Scan(&schema); err != nil || !strings.HasSuffix(schema, "_test") {
		t.Fatal("integration tests require a _test schema")
	}
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	names := []string{"chat-a@infinitechat.test", "chat-b@infinitechat.test", "chat-c@infinitechat.test"}
	cleanup := func() {
		for _, name := range names {
			var id int64
			if err := db.QueryRow("SELECT user_id FROM user WHERE email=?", name).Scan(&id); err == nil {
				for _, key := range []string{"message:" + strconv.FormatInt(id, 10), "ws-connect:" + strconv.FormatInt(id, 10), "group-create:" + strconv.FormatInt(id, 10), "packet-send:" + strconv.FormatInt(id, 10), "packet-claim:" + strconv.FormatInt(id, 10), "password:" + name, "otp:" + name} {
					sum := sha256.Sum256([]byte(key))
					db.Exec("DELETE FROM auth_rate_limit WHERE limit_key=LOWER(HEX(?))", sum[:])
				}
			}
		}
		if err := testkit.CleanUsers(ctx, db, names...); err != nil {
			t.Error(err)
		}
	}
	cleanup()
	t.Cleanup(cleanup)
	accounts, err := account.New(db, account.Config{OTPSecret: strings.Repeat("i", 32), BcryptCost: 4, AccessTTL: time.Hour, RefreshTTL: 24 * time.Hour}, nil)
	if err != nil {
		t.Fatal(err)
	}
	password, err := bcrypt.GenerateFromPassword([]byte("Integration-password-123"), 4)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{DB: db, Accounts: accounts, Social: &social.Service{DB: db}}
	f.Messages = &messaging.Service{DB: db, Social: f.Social}
	for _, name := range names {
		id, err := account.NewID()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO user(user_id,email,password,nickname,avatar) VALUES(?,?,?,?,'')", id, name, password, name); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO user_balance(user_id,balance) VALUES(?,0)", id); err != nil {
			t.Fatal(err)
		}
		login, err := accounts.PasswordLogin(ctx, name, "Integration-password-123")
		if err != nil {
			t.Fatal(err)
		}
		f.Users = append(f.Users, login)
	}
	if _, err := f.Social.Request(ctx, f.Users[0].ID, f.Users[1].ID, "integration"); err != nil {
		t.Fatal(err)
	}
	sessions, err := f.Social.Decide(ctx, f.Users[1].ID, []int64{f.Users[0].ID}, 1)
	if err != nil {
		t.Fatal(err)
	}
	f.SessionID, err = strconv.ParseInt(sessions[0].SessionID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return f
}
func (f *fixture) request(id, content string) messaging.Request {
	receiver := messaging.ID(f.Users[1].ID)
	return messaging.Request{SessionID: messaging.ID(f.SessionID), ReceiverID: &receiver, ClientMessageID: id, Body: messaging.Body{Content: content}}
}
