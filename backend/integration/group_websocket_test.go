package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"backend/common/messaging"
	"backend/common/realtime"
	ws "github.com/gorilla/websocket"
)

func TestIntegrationGroupWebSocketMembershipChanges(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a, b, c := f.Users[0], f.Users[1], f.Users[2]
	group, err := f.Social.CreateGroup(ctx, a.ID, []int64{b.ID}, "WS group", "ws-group")
	if err != nil {
		t.Fatal(err)
	}
	sid, err := strconv.ParseInt(group.SessionID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	hub := realtime.New(f.Accounts, f.Messages, realtime.Config{AuthInterval: 50 * time.Millisecond})
	defer hub.Close()
	server := httptest.NewServer(http.HandlerFunc(hub.Handle))
	defer server.Close()
	address := "ws" + strings.TrimPrefix(server.URL, "http")
	connections := []*ws.Conn{}
	for _, login := range f.Users {
		conn, _, err := ws.DefaultDialer.Dial(address, http.Header{"Authorization": []string{"Bearer " + login.Token}})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		readFrame(t, conn, "ready")
		connections = append(connections, conn)
	}
	send := func(key string) realtime.Frame {
		t.Helper()
		if err := connections[0].WriteJSON(groupRequest(sid, key)); err != nil {
			t.Fatal(err)
		}
		ack := readFrame(t, connections[0], "ack")
		readFrame(t, connections[0], "message")
		readFrame(t, connections[1], "message")
		return ack
	}
	barrier := func(conn *ws.Conn) {
		t.Helper()
		if err := conn.WriteMessage(ws.TextMessage, []byte("ping")); err != nil {
			t.Fatal(err)
		}
		conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		var frame realtime.Frame
		if err := conn.ReadJSON(&frame); err != nil {
			t.Fatal(err)
		}
		if frame.Event != "pong" {
			t.Fatal("unexpected frame crossed membership visibility boundary", frame.Event)
		}
	}
	first := send("group-ws-before-join")
	barrier(connections[0])
	barrier(connections[2])
	befriend(t, f, a.ID, c.ID)
	if _, err := f.Social.InviteGroup(ctx, a.ID, sid, []int64{c.ID}); err != nil {
		t.Fatal(err)
	}
	second := send("group-ws-after-join")
	frame := readFrame(t, connections[2], "message")
	if frame.Message.Seq != second.Ack.Seq || frame.Message.Role == nil || *frame.Message.Role != 0 {
		t.Fatal("group push role/sequence incorrect")
	}
	if _, err := f.Social.KickGroup(ctx, a.ID, sid, []int64{c.ID}); err != nil {
		t.Fatal(err)
	}
	send("group-ws-after-kick")
	barrier(connections[0])
	barrier(connections[2])
	if _, err := f.Social.InviteGroup(ctx, a.ID, sid, []int64{c.ID}); err != nil {
		t.Fatal(err)
	}
	// Simulate a delayed pre-join delivery from a retrying cross-node event.
	page, err := f.Messages.History(ctx, a.ID, sid, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var old messaging.Message
	for _, m := range page.List {
		if m.MessageID == first.Ack.MessageID {
			old = m
		}
	}
	if old.MessageID == 0 {
		t.Fatal("missing earlier durable message")
	}
	hub.Publish(old, []messaging.ID{messaging.ID(c.ID)})
	barrier(connections[2])
	last := send("group-ws-after-rejoin")
	frame = readFrame(t, connections[2], "message")
	if frame.Message.Seq != last.Ack.Seq {
		t.Fatal("rejoined user missed current group message")
	}
}
