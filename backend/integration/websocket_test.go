package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"backend/common/authhttp"
	"backend/common/messaging"
	"backend/common/realtime"
	offline "backend/service/offline/api/server"
	ws "github.com/gorilla/websocket"
	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/rest"
)

func readFrame(t *testing.T, conn *ws.Conn, event string) realtime.Frame {
	t.Helper()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for i := 0; i < 20; i++ {
		var frame realtime.Frame
		if err := conn.ReadJSON(&frame); err != nil {
			t.Fatalf("reading %s: %v", event, err)
		}
		if frame.Event == event {
			return frame
		}
		if frame.Event == "error" {
			t.Fatalf("unexpected WS error code %d", frame.Error.Code)
		}
	}
	t.Fatalf("did not receive %s", event)
	return realtime.Frame{}
}
func rejectDial(t *testing.T, url string, header http.Header, status int) {
	t.Helper()
	conn, response, err := ws.DefaultDialer.Dial(url, header)
	if conn != nil {
		conn.Close()
	}
	if response != nil {
		defer response.Body.Close()
	}
	if err == nil || response == nil || response.StatusCode != status {
		t.Fatalf("handshake status: want %d, got response=%v err=%v", status, response != nil, err)
	}
}

func TestIntegrationWebSocketOfflineReplayAndRevocation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	authhttp.InstallErrorHandler()
	hub := realtime.New(f.Accounts, f.Messages, realtime.Config{AllowedOrigins: []string{"http://localhost:5173"}, AuthInterval: 50 * time.Millisecond, PingInterval: time.Second})
	server := httptest.NewServer(http.HandlerFunc(hub.Handle))
	defer server.Close()
	defer hub.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	rejectDial(t, wsURL, http.Header{"Userid": []string{strconv.FormatInt(f.Users[0].ID, 10)}}, 401)
	rejectDial(t, wsURL, http.Header{"Authorization": []string{"Bearer " + f.Users[0].RefreshToken}}, 401)
	rejectDial(t, wsURL+"?token="+url.QueryEscape(f.Users[0].Token), nil, 401)
	identity, err := f.Accounts.Authenticate(ctx, f.Users[0].Token)
	if err != nil {
		t.Fatal(err)
	}
	expired, err := f.Accounts.IssueTicket(ctx, identity)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.DB.Exec("UPDATE ws_ticket SET expires_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE user_id=?", identity.UserID); err != nil {
		t.Fatal(err)
	}
	rejectDial(t, wsURL+"?ticket="+url.QueryEscape(expired), nil, 401)
	ticket, err := f.Accounts.IssueTicket(ctx, identity)
	if err != nil {
		t.Fatal(err)
	}
	ticketURL := wsURL + "?ticket=" + url.QueryEscape(ticket)
	rejectDial(t, ticketURL, http.Header{"Origin": []string{"https://untrusted.example"}}, 403)
	sender, _, err := ws.DefaultDialer.Dial(ticketURL, http.Header{"Origin": []string{"http://localhost:5173"}})
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	readFrame(t, sender, "ready")
	rejectDial(t, ticketURL, nil, 401)
	receiver, _, err := ws.DefaultDialer.Dial(wsURL, http.Header{"Authorization": []string{"Bearer " + f.Users[1].Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close()
	readFrame(t, receiver, "ready")
	if err := sender.WriteMessage(ws.TextMessage, []byte("{invalid")); err != nil {
		t.Fatal(err)
	}
	failure := readFrame(t, sender, "error")
	if failure.Error.Code != 400 {
		t.Fatal("malformed message was not rejected")
	}
	spoof := f.request("wire-spoof", "no")
	spoof.SenderID = messaging.ID(f.Users[1].ID)
	if err := sender.WriteJSON(spoof); err != nil {
		t.Fatal(err)
	}
	failure = readFrame(t, sender, "error")
	if failure.Error.Code != 403 {
		t.Fatal("wire sender spoof accepted")
	}
	request := f.request("wire-one", "hello over WS")
	if err := sender.WriteJSON(request); err != nil {
		t.Fatal(err)
	}
	ack := readFrame(t, sender, "ack")
	if ack.Ack == nil || !ack.Ack.Durable || ack.Ack.Seq != 1 {
		t.Fatal("missing durable acknowledgement")
	}
	readFrame(t, sender, "message")
	delivered := readFrame(t, receiver, "message")
	if delivered.Message.MessageID != ack.Ack.MessageID || delivered.Message.SenderID != messaging.ID(f.Users[0].ID) || delivered.Message.Body.Content != "hello over WS" {
		t.Fatal("receiver got wrong message")
	}
	if err := sender.WriteJSON(request); err != nil {
		t.Fatal(err)
	}
	retry := readFrame(t, sender, "ack")
	if !retry.Ack.Duplicate || retry.Ack.MessageID != ack.Ack.MessageID {
		t.Fatal("wire retry was not deduplicated")
	}
	receiver.Close()
	second := f.request("wire-two", "sent while offline")
	second.Body.ReplyID = ack.Ack.MessageID
	if err := sender.WriteJSON(second); err != nil {
		t.Fatal(err)
	}
	if readFrame(t, sender, "ack").Ack.Seq != 2 {
		t.Fatal("offline message did not commit")
	}
	readFrame(t, sender, "message")
	// Real storage failure must return an error frame, never a successful ack.
	if _, err := f.DB.Exec(`ALTER TABLE event_outbox ADD CONSTRAINT integration_message_failure CHECK(topic<>'message-topic' OR JSON_UNQUOTE(JSON_EXTRACT(payload,'$.message.clientMessageId'))<>'force-rollback')`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.DB.Exec("ALTER TABLE event_outbox DROP CHECK integration_message_failure") })
	if err := sender.WriteJSON(f.request("force-rollback", "no acknowledgement")); err != nil {
		t.Fatal(err)
	}
	failure = readFrame(t, sender, "error")
	if failure.Error.Code != 500 || failure.Error.ClientMessageID != "force-rollback" {
		t.Fatal("failed write was acknowledged")
	}
	if _, err := f.DB.Exec("ALTER TABLE event_outbox DROP CHECK integration_message_failure"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := f.DB.QueryRow("SELECT COUNT(*) FROM message_index WHERE session_id=?", f.SessionID).Scan(&count); err != nil || count != 2 {
		t.Fatal("failed wire write persisted", count, err)
	}
	hub.Close()
	// The independently hosted offline API reads the same durable store after
	// all original realtime connections have gone away.
	var config rest.RestConf
	if err := conf.FillDefault(&config); err != nil {
		t.Fatal(err)
	}
	config.Name = "offline-integration"
	config.Host = "127.0.0.1"
	config.Port = 18101
	offlineHandler, err := offline.Handler(config, f.Accounts, &messaging.Service{DB: f.DB, Social: f.Social})
	if err != nil {
		t.Fatal(err)
	}
	offlineServer := httptest.NewServer(offlineHandler)
	defer offlineServer.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	call := func(path, token string, payload any, status int) []byte {
		t.Helper()
		method := http.MethodGet
		var body io.Reader
		if payload != nil {
			method = http.MethodPost
			data, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			body = bytes.NewReader(data)
		}
		req, err := http.NewRequest(method, offlineServer.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != status {
			t.Fatalf("%s: HTTP %d, want %d", path, response.StatusCode, status)
		}
		return data
	}
	sid := strconv.FormatInt(f.SessionID, 10)
	receiverToken := f.Users[1].Token
	call("/api/offline/data", "", nil, 401)
	call("/api/offline/data?userId="+strconv.FormatInt(f.Users[0].ID, 10), receiverToken, nil, 403)
	for i := 0; i < 2; i++ {
		var summaries struct{ List []messaging.Summary }
		if err := json.Unmarshal(call("/api/offline/data", receiverToken, nil, 200), &summaries); err != nil || len(summaries.List) != 1 || summaries.List[0].Count != 2 {
			t.Fatal("repeated summary lost unread messages", err)
		}
	}
	var page messaging.Page
	if err := json.Unmarshal(call("/api/offline/messages", receiverToken, map[string]any{"sessionId": sid, "limit": 1}, 200), &page); err != nil || len(page.List) != 1 || page.List[0].Seq != 1 || !page.HasMore {
		t.Fatal("initial offline page failed", err)
	}
	if err := json.Unmarshal(call("/api/offline/messages", receiverToken, map[string]any{"sessionId": sid, "afterSeq": "1", "limit": 1}, 200), &page); err != nil || len(page.List) != 1 || page.List[0].Seq != 2 || page.List[0].Body.ReplyID != ack.Ack.MessageID {
		t.Fatal("offline continuation failed", err)
	}
	call("/api/offline/historical/messages", f.Users[2].Token, map[string]string{"sessionId": sid}, 403)
	call("/api/offline/read", f.Users[2].Token, map[string]string{"sessionId": sid, "seq": "1"}, 403)
	call("/api/offline/historical/messages", receiverToken, map[string]any{"sessionId": sid, "limit": 101}, 400)
	call("/api/offline/read", receiverToken, map[string]string{"sessionId": sid, "seq": "1"}, 200)
	call("/api/offline/read", receiverToken, map[string]string{"sessionId": sid, "seq": "0"}, 200)
	call("/api/offline/read", receiverToken, map[string]string{"sessionId": sid, "seq": "999"}, 400)
	if err := json.Unmarshal(call("/api/offline/messages", receiverToken, map[string]string{"sessionId": sid}, 200), &page); err != nil || len(page.List) != 1 || page.List[0].Seq != 2 {
		t.Fatal("read cursor was not persisted", err)
	}
	if err := json.Unmarshal(call("/api/offline/historical/messages", receiverToken, map[string]string{"sessionId": sid}, 200), &page); err != nil || len(page.List) != 2 || page.List[0].Seq != 2 {
		t.Fatal("historical endpoint failed", err)
	}
	// Active WS connections are closed on refresh, logout and expiry, without
	// waiting for another business message from the client.
	hub2 := realtime.New(f.Accounts, f.Messages, realtime.Config{AuthInterval: 20 * time.Millisecond})
	defer hub2.Close()
	server2 := httptest.NewServer(http.HandlerFunc(hub2.Handle))
	defer server2.Close()
	url2 := "ws" + strings.TrimPrefix(server2.URL, "http")
	live, _, err := ws.DefaultDialer.Dial(url2, http.Header{"Authorization": []string{"Bearer " + receiverToken}})
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	readFrame(t, live, "ready")
	rotated, err := f.Accounts.Refresh(ctx, f.Users[1].RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	live.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := live.ReadMessage(); err == nil {
		t.Fatal("rotated credential left WS active")
	}
	live, _, err = ws.DefaultDialer.Dial(url2, http.Header{"Authorization": []string{"Bearer " + rotated.Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	readFrame(t, live, "ready")
	current, err := f.Accounts.Authenticate(ctx, rotated.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Accounts.Logout(ctx, current); err != nil {
		t.Fatal(err)
	}
	live.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := live.ReadMessage(); err == nil {
		t.Fatal("logout left WS active")
	}
	live, _, err = ws.DefaultDialer.Dial(url2, http.Header{"Authorization": []string{"Bearer " + f.Users[0].Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	readFrame(t, live, "ready")
	if _, err := f.DB.Exec("UPDATE auth_session SET access_expires=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE user_id=?", f.Users[0].ID); err != nil {
		t.Fatal(err)
	}
	live.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := live.ReadMessage(); err == nil {
		t.Fatal("expired access left WS active")
	}
}
