package account

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"backend/common/storage"
	"backend/migrations"
)

type captureSender struct {
	mu    sync.Mutex
	codes map[string]string
	fail  bool
}

func (s *captureSender) Send(_ context.Context, recipient, purpose, code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("delivery failure")
	}
	s.codes[recipient+":"+purpose] = code
	return nil
}
func (s *captureSender) code(recipient, purpose string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.codes[recipient+":"+purpose]
}
func accountFixture(t *testing.T) (*Service, *captureSender) {
	t.Helper()
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN not set")
	}
	ctx := context.Background()
	db, err := storage.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var name string
	if err := db.QueryRow("SELECT DATABASE()").Scan(&name); err != nil || !strings.HasSuffix(name, "_test") {
		t.Fatal("test database must end in _test")
	}
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	accounts := []string{"alice@infinitechat.test", "bob@infinitechat.test"}
	cleanup := func() {
		for _, value := range accounts {
			db.Exec("DELETE h FROM auth_spent_refresh h JOIN auth_session a ON a.session_id=h.session_id JOIN user u ON u.user_id=a.user_id WHERE u.email=?", value)
			db.Exec("DELETE a FROM auth_session a JOIN user u ON u.user_id=a.user_id WHERE u.email=?", value)
			db.Exec("DELETE b FROM user_balance b JOIN user u ON u.user_id=b.user_id WHERE u.email=?", value)
			db.Exec("DELETE FROM user WHERE email=?", value)
			db.Exec("DELETE FROM verification_code WHERE account=?", value)
			for _, key := range []string{"otp:", "password:"} {
				db.Exec("DELETE FROM auth_rate_limit WHERE limit_key=?", digest(key+value))
			}
		}
	}
	cleanup()
	t.Cleanup(cleanup)
	sender := &captureSender{codes: map[string]string{}}
	service, err := New(db, Config{OTPSecret: strings.Repeat("s", 32), BcryptCost: 4, ResendInterval: time.Millisecond, AccessTTL: time.Minute, RefreshTTL: time.Hour}, sender)
	if err != nil {
		t.Fatal(err)
	}
	return service, sender
}
func requireError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
}
func issueCode(t *testing.T, s *Service, sender *captureSender, value, purpose string) string {
	t.Helper()
	if err := s.SendCode(context.Background(), value, purpose); err != nil {
		t.Fatal(err)
	}
	return sender.code(value, purpose)
}

func TestIntegrationAccountLifecycle(t *testing.T) {
	s, sender := accountFixture(t)
	ctx := context.Background()
	const value = "alice@infinitechat.test"
	const password = "Long-password-123"
	code := issueCode(t, s, sender, value, "register")
	_, err := s.Register(ctx, value, "weak", "weak", code, "Alice")
	requireError(t, err, Invalid)
	registered, err := s.Register(ctx, value, password, password, code, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	if registered.ID <= 0 || registered.Token == "" || registered.RefreshToken == "" {
		t.Fatal("missing registration result")
	}
	var stored string
	var balance int64
	if err := s.DB.QueryRow("SELECT password FROM user WHERE user_id=?", registered.ID).Scan(&stored); err != nil || stored == password || !strings.HasPrefix(stored, "$2") {
		t.Fatal("password not securely hashed", err)
	}
	if err := s.DB.QueryRow("SELECT balance FROM user_balance WHERE user_id=?", registered.ID).Scan(&balance); err != nil || balance != 0 {
		t.Fatal("balance not initialized", err)
	}
	_, err = s.Authenticate(ctx, registered.RefreshToken)
	requireError(t, err, Unauthorized)
	_, err = s.Register(ctx, value, password, password, code, "Alice")
	requireError(t, err, InvalidCredentials)
	_, err = s.PasswordLogin(ctx, value, "wrong")
	requireError(t, err, InvalidCredentials)
	login, err := s.PasswordLogin(ctx, value, password)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Authenticate(ctx, registered.Token)
	requireError(t, err, Unauthorized)
	id, err := s.Authenticate(ctx, login.Token)
	if err != nil || id.UserID != registered.ID {
		t.Fatal("access rejected", err)
	}
	if _, err := RequireSelf(WithIdentity(ctx, id), registered.ID+1); !errors.Is(err, Forbidden) {
		t.Fatal("cross-user identity accepted")
	}
	profile, err := s.UpdateProfile(ctx, id.UserID, "Alice Updated", "hello", 0)
	if err != nil || profile.Nickname != "Alice Updated" {
		t.Fatal("profile update failed", err)
	}
	rotated, err := s.Refresh(ctx, login.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Authenticate(ctx, login.Token)
	requireError(t, err, Unauthorized)
	if _, err := s.Authenticate(ctx, rotated.Token); err != nil {
		t.Fatal(err)
	}
	_, err = s.Refresh(ctx, login.RefreshToken)
	requireError(t, err, Unauthorized)
	_, err = s.Authenticate(ctx, rotated.Token)
	requireError(t, err, Unauthorized)
	login, err = s.PasswordLogin(ctx, value, password)
	if err != nil {
		t.Fatal(err)
	}
	id, err = s.Authenticate(ctx, login.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Logout(ctx, id); err != nil {
		t.Fatal(err)
	}
	_, err = s.Authenticate(ctx, login.Token)
	requireError(t, err, Unauthorized)
	_, err = s.Refresh(ctx, login.RefreshToken)
	requireError(t, err, Unauthorized)
	loginCode := issueCode(t, s, sender, value, "login")
	err = s.ResetPassword(ctx, value, "New-password-456", "New-password-456", loginCode)
	requireError(t, err, InvalidCredentials)
	codeLogin, err := s.CodeLogin(ctx, value, loginCode)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.CodeLogin(ctx, value, loginCode)
	requireError(t, err, InvalidCredentials)
	resetCode := issueCode(t, s, sender, value, "reset")
	if err := s.ResetPassword(ctx, value, "New-password-456", "New-password-456", resetCode); err != nil {
		t.Fatal(err)
	}
	_, err = s.Authenticate(ctx, codeLogin.Token)
	requireError(t, err, Unauthorized)
	_, err = s.PasswordLogin(ctx, value, password)
	requireError(t, err, InvalidCredentials)
	newLogin, err := s.PasswordLogin(ctx, value, "New-password-456")
	if err != nil {
		t.Fatal(err)
	}
	// A reset that completed after password verification prevents the stale
	// verified user snapshot from issuing a new session with the old password.
	u, err := s.GetUser(ctx, newLogin.ID)
	if err != nil {
		t.Fatal(err)
	}
	u.Password = stored
	_, err = s.login(ctx, u)
	requireError(t, err, InvalidCredentials)
	if _, err := s.DB.Exec("UPDATE user SET state=1 WHERE user_id=?", newLogin.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.Authenticate(ctx, newLogin.Token)
	requireError(t, err, Unauthorized)
	_, err = s.PasswordLogin(ctx, value, "New-password-456")
	requireError(t, err, InvalidCredentials)
}

func TestIntegrationCodeFailuresAndConcurrentRefresh(t *testing.T) {
	s, sender := accountFixture(t)
	ctx := context.Background()
	const value = "bob@infinitechat.test"
	const password = "Long-password-123"
	code := issueCode(t, s, sender, value, "register")
	for i := 0; i < 5; i++ {
		wrong := "000000"
		if wrong == code {
			wrong = "111111"
		}
		requireError(t, s.ConsumeCode(ctx, value, "register", wrong), InvalidCredentials)
	}
	requireError(t, s.ConsumeCode(ctx, value, "register", code), InvalidCredentials)
	if _, err := s.DB.Exec("UPDATE verification_code SET resend_after=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE account=?", value); err != nil {
		t.Fatal(err)
	}
	code = issueCode(t, s, sender, value, "register")
	registered, err := s.Register(ctx, value, password, password, code, "Bob")
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	tokens := make(chan string, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			login, err := s.Refresh(ctx, registered.RefreshToken)
			results <- err
			if err == nil {
				tokens <- login.Token
			}
		}()
	}
	wg.Wait()
	close(results)
	close(tokens)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else if !errors.Is(err, Unauthorized) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatalf("expected one rotation, got %d", success)
	}
	for token := range tokens {
		_, err := s.Authenticate(ctx, token)
		requireError(t, err, Unauthorized)
	}
	// Failed delivery leaves no usable code and allows a new delivery attempt.
	sender.fail = true
	requireError(t, s.SendCode(ctx, value, "reset"), Unavailable)
	sender.fail = false
	if err := s.SendCode(ctx, value, "reset"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("UPDATE verification_code SET expires_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE account=? AND purpose='reset'", value); err != nil {
		t.Fatal(err)
	}
	requireError(t, s.ConsumeCode(ctx, value, "reset", sender.code(value, "reset")), InvalidCredentials)
	s.Config.ResendInterval = time.Minute
	if _, err := s.DB.Exec("UPDATE verification_code SET resend_after=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE account=?", value); err != nil {
		t.Fatal(err)
	}
	if err := s.SendCode(ctx, value, "login"); err != nil {
		t.Fatal(err)
	}
	requireError(t, s.SendCode(ctx, value, "login"), RateLimited)
	if err := s.Limit(ctx, "fixture:limit", 1, time.Hour); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DB.Exec("DELETE FROM auth_rate_limit WHERE limit_key=?", digest("fixture:limit")) })
	requireError(t, s.Limit(ctx, "fixture:limit", 1, time.Hour), RateLimited)
}
