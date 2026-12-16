package integration_test

import (
	"backend/common/account"
	"backend/common/messaging"
	"backend/common/onboarding"
	"backend/common/realtime"
	"backend/common/storage"
	"backend/common/wallet"
	"backend/internal/testkit"
	"context"
	"database/sql"
	"errors"
	ws "github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

type registrationSender struct{ code string }

func (s *registrationSender) Send(_ context.Context, _, _, code string) error {
	s.code = code
	return nil
}

func TestIntegrationOnboardingRegistrationAndBotConversation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// Reuse chat-c rather than introducing an eleventh login account. In this
	// fixture chat-b represents the configured bot; production Ensure only seeds
	// a contactless system principal and rejects taking over a normal account.
	botID := f.Users[1].ID
	service := &onboarding.Service{DB: f.DB, Social: f.Social, Config: onboarding.Config{BotID: botID, InitialBalanceFen: 100000}}
	if err := service.Ensure(ctx); err == nil {
		t.Fatal("bot initialization accepted an existing normal account")
	}
	if _, err := f.DB.Exec("INSERT INTO system_bot(user_id,greeting,help_text,enabled) VALUES(?,?,?,1)", botID, onboarding.DefaultGreeting, onboarding.DefaultHelp); err != nil {
		t.Fatal(err)
	}
	name := "chat-c@infinitechat.test"
	if err := testkit.CleanUsers(ctx, f.DB, name); err != nil {
		t.Fatal(err)
	}
	sender := &registrationSender{}
	f.Accounts.Sender = sender
	f.Accounts.Config.ResendInterval = time.Nanosecond
	forced := errors.New("registration rollback")
	f.Accounts.AfterRegister = func(ctx context.Context, tx *sql.Tx, id int64) error {
		if err := service.AfterRegister(ctx, tx, id); err != nil {
			return err
		}
		return forced
	}
	if err := f.Accounts.SendCode(ctx, name, "register"); err != nil {
		t.Fatal(err)
	}
	_, err := f.Accounts.Register(ctx, name, "Integration-password-123", "Integration-password-123", sender.code, "Onboarding")
	assertError(t, err, forced)
	var count int
	if err := f.DB.QueryRow("SELECT COUNT(*) FROM user WHERE email=?", name).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial user escaped rollback", err)
	}
	if err := f.DB.QueryRow("SELECT COUNT(*) FROM message_index WHERE sender_id=?", botID).Scan(&count); err != nil || count != 0 {
		t.Fatal("welcome escaped rollback", err)
	}
	f.Accounts.AfterRegister = service.AfterRegister
	if err := f.Accounts.SendCode(ctx, name, "register"); err != nil {
		t.Fatal(err)
	}
	login, err := f.Accounts.Register(ctx, name, "Integration-password-123", "Integration-password-123", sender.code, "Onboarding")
	if err != nil {
		t.Fatal(err)
	}
	balance, err := (&wallet.Service{DB: f.DB}).Balance(ctx, login.ID)
	if err != nil || balance.BalanceFen != "100000" {
		t.Fatal("initial credit missing", err)
	}
	detail, err := f.Social.Detail(ctx, login.ID, botID)
	if err != nil || detail.Status != 0 || detail.SessionID == "" {
		t.Fatal("bot relationship missing", err)
	}
	sid, err := strconv.ParseInt(detail.SessionID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	history, err := f.Messages.History(ctx, login.ID, sid, 0, 20)
	if err != nil || len(history.List) != 1 || history.List[0].Body.Content != onboarding.DefaultGreeting {
		t.Fatal("durable welcome missing", err)
	}
	if err := storage.WithinTx(ctx, f.DB, func(tx *sql.Tx) error { return service.AfterRegister(ctx, tx, login.ID) }); err != nil {
		t.Fatal(err)
	}
	history, err = f.Messages.History(ctx, login.ID, sid, 0, 20)
	if err != nil || len(history.List) != 1 {
		t.Fatal("repeated onboarding duplicated welcome", err)
	}
	entries, err := (&wallet.Service{DB: f.DB}).Entries(ctx, login.ID, 1, 20)
	if err != nil || entries.Total != 1 {
		t.Fatal("repeated onboarding duplicated credit", err)
	}
	hub := realtime.New(f.Accounts, f.Messages, realtime.Config{})
	server := httptest.NewServer(http.HandlerFunc(hub.Handle))
	defer server.Close()
	defer hub.Close()
	conn, _, err := ws.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), http.Header{"Authorization": []string{"Bearer " + login.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	readFrame(t, conn, "ready")
	receiver := messaging.ID(botID)
	req := messaging.Request{SessionID: messaging.ID(sid), ReceiverID: &receiver, ClientMessageID: "help-once", Body: messaging.Body{Content: "帮助"}}
	if err := conn.WriteJSON(req); err != nil {
		t.Fatal(err)
	}
	ack := readFrame(t, conn, "ack")
	if !ack.Ack.Durable || ack.Ack.Seq != 2 {
		t.Fatal("bot message not durably confirmed")
	}
	primary := readFrame(t, conn, "message")
	reply := readFrame(t, conn, "message")
	if primary.Message.Seq != 2 || reply.Message.Seq != 3 || reply.Message.SenderID != messaging.ID(botID) || reply.Message.Body.ReplyID != primary.Message.MessageID || reply.Message.Body.Content != onboarding.DefaultHelp {
		t.Fatal("bot reply not delivered atomically")
	}
	if err := conn.WriteJSON(req); err != nil {
		t.Fatal(err)
	}
	retry := readFrame(t, conn, "ack")
	if !retry.Ack.Duplicate {
		t.Fatal("bot request replay not idempotent")
	}
	history, err = f.Messages.History(ctx, login.ID, sid, 0, 20)
	if err != nil || len(history.List) != 3 {
		t.Fatal("replay duplicated bot response", err)
	}
	if err := f.Social.SetRelation(ctx, login.ID, botID, 1); err != nil {
		t.Fatal(err)
	}
	req.ClientMessageID = "blocked-bot"
	_, err = f.Messages.Send(ctx, login.ID, req)
	assertError(t, err, account.Forbidden)
}
