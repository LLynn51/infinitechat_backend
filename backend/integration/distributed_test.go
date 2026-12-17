package integration_test

import (
	"backend/common/account"
	"backend/common/authhttp"
	registry "backend/common/etcd"
	"backend/common/events"
	"backend/common/gateway"
	bus "backend/common/kafka"
	"backend/common/messaging"
	"backend/common/realtime"
	offline "backend/service/offline/api/server"
	packetapi "backend/service/redpacket/api/server"
	userapi "backend/service/user/api/server"
	"bytes"
	"context"
	"encoding/json"
	ws "github.com/gorilla/websocket"
	k "github.com/segmentio/kafka-go"
	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/rest"
	clientv3 "go.etcd.io/etcd/client/v3"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func eventually(t *testing.T, timeout time.Duration, description string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal(description)
}
func testRegistry(t *testing.T) (registry.Config, *clientv3.Client, *registry.Resolver) {
	t.Helper()
	endpoint := os.Getenv("ETCD_TEST_ENDPOINT")
	if endpoint == "" {
		t.Skip("ETCD_TEST_ENDPOINT required")
	}
	id, err := account.NewID()
	if err != nil {
		t.Fatal(err)
	}
	c := registry.Config{Endpoints: []string{endpoint}, Prefix: "/infinitechat/tests/" + strconv.FormatInt(id, 10), LeaseTTL: 3}
	client, err := registry.NewClient(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	resolver, err := registry.NewResolver(context.Background(), client, c.Prefix)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(resolver.Close)
	return c, client, resolver
}
func registerNode(t *testing.T, c registry.Config, e registry.Endpoint) *registry.Registration {
	t.Helper()
	registration, err := registry.Start(context.Background(), c, e)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(registration.Close)
	return registration
}
func testBus(t *testing.T, f *fixture) *bus.Bus {
	t.Helper()
	broker := os.Getenv("KAFKA_TEST_BROKER")
	if broker == "" {
		t.Skip("KAFKA_TEST_BROKER required")
	}
	id, err := account.NewID()
	if err != nil {
		t.Fatal(err)
	}
	topic := "ic-test-" + strconv.FormatInt(id, 10)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	b, err := bus.New(ctx, f.DB, bus.Config{Brokers: []string{broker}, Topic: topic, Partitions: 3, ReplicationFactor: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		b.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		conn, err := k.DialContext(ctx, "tcp", broker)
		if err == nil {
			controller, e := conn.Controller()
			conn.Close()
			if e == nil {
				admin, e := k.DialContext(ctx, "tcp", net.JoinHostPort(controller.Host, strconv.Itoa(controller.Port)))
				if e == nil {
					admin.SetDeadline(time.Now().Add(3 * time.Second))
					admin.DeleteTopics(topic)
					admin.Close()
				}
			}
		}
		if _, err := f.DB.Exec("DELETE FROM event_dead_letter WHERE topic=?", topic); err != nil {
			t.Error(err)
		}
	})
	return b
}
func readDistributed(t *testing.T, conn *ws.Conn, event string) realtime.Frame {
	t.Helper()
	conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	for i := 0; i < 1000; i++ {
		var frame realtime.Frame
		if err := conn.ReadJSON(&frame); err != nil {
			t.Fatalf("distributed %s: %v", event, err)
		}
		if frame.Event == "error" {
			t.Fatalf("distributed error: %+v", frame.Error)
		}
		if frame.Event == event {
			return frame
		}
	}
	t.Fatal("distributed frame not received", event)
	return realtime.Frame{}
}
func sourceEvent(t *testing.T, f *fixture, messageID string) events.Envelope {
	t.Helper()
	var e events.Envelope
	var id int64
	var payload []byte
	if err := f.DB.QueryRow("SELECT event_id,topic,aggregate_key,payload,created_at FROM event_outbox WHERE topic=? AND JSON_UNQUOTE(JSON_EXTRACT(payload,'$.message.messageId'))=?", events.MessageTopic, messageID).Scan(&id, &e.Topic, &e.Key, &payload, &e.CreatedAt); err != nil {
		t.Fatal(err)
	}
	e.EventID = strconv.FormatInt(id, 10)
	e.Payload = payload
	return e
}

type switchingSink struct {
	mu     sync.RWMutex
	active events.Sink
}

func (s *switchingSink) Publish(ctx context.Context, e events.Envelope) error {
	s.mu.RLock()
	active := s.active
	s.mu.RUnlock()
	return active.Publish(ctx, e)
}
func (s *switchingSink) set(active events.Sink) { s.mu.Lock(); s.active = active; s.mu.Unlock() }

func TestIntegrationRegistryLeaseRecoveryAndExpiry(t *testing.T) {
	c, client, resolver := testRegistry(t)
	ctx := context.Background()
	a := registerNode(t, c, registry.Endpoint{ID: "a", Service: "user.api", HTTPURL: "http://127.0.0.1:18104"})
	eventually(t, 3*time.Second, "registration missing", func() bool { return len(resolver.List("user.api")) == 1 })
	old, err := client.Get(ctx, a.Key)
	if err != nil || len(old.Kvs) != 1 {
		t.Fatal("missing leased registration", err)
	}
	leaseID := old.Kvs[0].Lease
	if _, err := client.Revoke(ctx, clientv3.LeaseID(leaseID)); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "registration did not recover lease loss", func() bool {
		current, err := client.Get(ctx, a.Key)
		return err == nil && len(current.Kvs) == 1 && current.Kvs[0].Lease != leaseID && len(resolver.List("user.api")) == 1
	})
	// A duplicate node cannot replace the live owner's lease.
	duplicate, stop := context.WithTimeout(ctx, 200*time.Millisecond)
	defer stop()
	if r, err := registry.Start(duplicate, c, registry.Endpoint{ID: "a", Service: "user.api", HTTPURL: "http://127.0.0.1:19999"}); err == nil {
		r.Close()
		t.Fatal("duplicate active node replaced registration")
	}
	lease, err := client.Grant(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	value, _ := json.Marshal(registry.Endpoint{ID: "expired", Service: "user.api", HTTPURL: "http://127.0.0.1:18105"})
	key := c.Prefix + "/user.api/expired"
	if _, err := client.Put(ctx, key, string(value), clientv3.WithLease(lease.ID)); err != nil {
		t.Fatal(err)
	}
	eventually(t, 2*time.Second, "leased node missing", func() bool { return len(resolver.List("user.api")) == 2 })
	eventually(t, 7*time.Second, "expired node retained", func() bool { return len(resolver.List("user.api")) == 1 })
	a.Close()
	eventually(t, 3*time.Second, "revoked node retained", func() bool { return len(resolver.List("user.api")) == 0 })
	client.Close()
	eventually(t, 4*time.Second, "unavailable discovery kept a ready stale cache", func() bool { return !resolver.Ready() && len(resolver.List("user.api")) == 0 })
}

func TestIntegrationGatewayKafkaTwoNodeDeliveryAndRecovery(t *testing.T) {
	f := newFixture(t)
	c, _, resolver := testRegistry(t)
	broker := testBus(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	authhttp.InstallErrorHandler()
	f.Accounts.Config.ProxySecret = strings.Repeat("g", 32)
	var restConfig rest.RestConf
	if err := conf.FillDefault(&restConfig); err != nil {
		t.Fatal(err)
	}
	restConfig.Host = "127.0.0.1"
	restConfig.Port = 18104
	restConfig.Name = "distributed-user"
	userHandler, err := userapi.Handler(restConfig, f.Accounts, f.Social)
	if err != nil {
		t.Fatal(err)
	}
	userServer := httptest.NewServer(userHandler)
	defer userServer.Close()
	registerNode(t, c, registry.Endpoint{ID: "user", Service: "user.api", HTTPURL: userServer.URL})
	restConfig.Name = "distributed-offline"
	restConfig.Port = 18101
	offlineHandler, err := offline.Handler(restConfig, f.Accounts, f.Messages)
	if err != nil {
		t.Fatal(err)
	}
	offlineServer := httptest.NewServer(offlineHandler)
	defer offlineServer.Close()
	registerNode(t, c, registry.Endpoint{ID: "offline", Service: "offline.api", HTTPURL: offlineServer.URL})
	restConfig.Name = "distributed-packet"
	restConfig.Port = 18103
	packetHandler, err := packetapi.Handler(restConfig, f.Accounts, packetService(f))
	if err != nil {
		t.Fatal(err)
	}
	packetServer := httptest.NewServer(packetHandler)
	defer packetServer.Close()
	registerNode(t, c, registry.Endpoint{ID: "packet", Service: "redpacket.api", HTTPURL: packetServer.URL})
	hubs := []*realtime.Hub{}
	registrations := []*registry.Registration{}
	var jobs sync.WaitGroup
	var seenMu sync.Mutex
	seen := map[string]int{}
	consumerStops := []context.CancelFunc{}
	consumerDone := []chan struct{}{}
	consume := func(life context.Context, node string, hub *realtime.Hub, done chan struct{}) {
		defer jobs.Done()
		defer close(done)
		err := broker.Consume(life, node, func(ctx context.Context, e events.Envelope) error {
			if err := hub.AcceptEvent(ctx, e); err != nil {
				return err
			}
			seenMu.Lock()
			seen[node+":"+e.EventID]++
			seenMu.Unlock()
			return nil
		})
		if err != nil && life.Err() == nil {
			t.Error(err)
		}
	}
	for i := 0; i < 2; i++ {
		hub := realtime.New(f.Accounts, f.Messages, realtime.Config{Distributed: true, AuthInterval: 100 * time.Millisecond})
		hubs = append(hubs, hub)
		defer hub.Close()
		server := httptest.NewServer(http.HandlerFunc(hub.Handle))
		defer server.Close()
		node := "realtime-" + strconv.Itoa(i)
		registrations = append(registrations, registerNode(t, c, registry.Endpoint{ID: node, Service: "realtime", HTTPURL: server.URL, WSURL: "ws" + strings.TrimPrefix(server.URL, "http") + "/ws/chat"}))
		life, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		consumerStops = append(consumerStops, stop)
		consumerDone = append(consumerDone, done)
		jobs.Add(1)
		go consume(life, node, hub, done)
	}
	sink := &switchingSink{active: broker}
	publisher := &events.Outbox{DB: f.DB, Sink: sink}
	jobs.Add(1)
	go func() { defer jobs.Done(); publisher.Run(ctx, 20*time.Millisecond) }()
	defer func() { cancel(); jobs.Wait() }()
	eventually(t, 3*time.Second, "service discovery incomplete", func() bool {
		return len(resolver.List("realtime")) == 2 && len(resolver.List("user.api")) == 1 && len(resolver.List("offline.api")) == 1 && len(resolver.List("redpacket.api")) == 1
	})
	gatewayHandler := gateway.New(f.Accounts, resolver, []string{"http://localhost:5173"}, f.Accounts.Config.ProxySecret)
	defer gatewayHandler.Close()
	edge := httptest.NewServer(gatewayHandler)
	defer edge.Close()
	client := &http.Client{Timeout: 10 * time.Second}
	call := func(method, path, token string, payload any, want int) []byte {
		t.Helper()
		var body io.Reader
		if payload != nil {
			data, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			body = bytes.NewReader(data)
		}
		request, err := http.NewRequest(method, edge.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-User-Id", f.Users[1].Account)
		request.Header.Set("X-Forwarded-For", "198.51.100.4")
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != want {
			t.Fatalf("gateway %s %s got %d want %d", method, path, response.StatusCode, want)
		}
		return data
	}
	call("GET", "/readyz", "", nil, 200)
	call("GET", "/api/user/getUserInfo", "", nil, 401)
	call("GET", "/api/user/getUserInfo", "invalid", nil, 401)
	var profile struct {
		ID string `json:"userId"`
	}
	json.Unmarshal(call("GET", "/api/user/getUserInfo", f.Users[0].Token, nil, 200), &profile)
	if profile.ID != strconv.FormatInt(f.Users[0].ID, 10) {
		t.Fatal("gateway trusted forged identity")
	}
	cors, _ := http.NewRequest("OPTIONS", edge.URL+"/api/user/getUserInfo", nil)
	cors.Header.Set("Origin", "http://localhost:5173")
	cors.Header.Set("Access-Control-Request-Method", "GET")
	cors.Header.Set("Access-Control-Request-Headers", "Authorization, Content-Type")
	response, err := client.Do(cors)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 204 || response.Header.Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Fatal("gateway CORS preflight failed")
	}
	cors.Header.Set("Origin", "https://evil.invalid")
	response, err = client.Do(cors)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 403 {
		t.Fatal("gateway allowed foreign origin")
	}
	address := "ws" + strings.TrimPrefix(edge.URL, "http") + "/ws/chat"
	connections := []*ws.Conn{}
	for _, login := range f.Users {
		conn, _, err := ws.DefaultDialer.Dial(address, http.Header{"Authorization": []string{"Bearer " + login.Token}})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		readDistributed(t, conn, "ready")
		connections = append(connections, conn)
	}
	eventually(t, 2*time.Second, "WS proxy did not distribute nodes", func() bool { return hubs[0].Online() == 2 && hubs[1].Online() == 1 })
	if err := connections[0].WriteJSON(f.request("cross-node-1", "across nodes")); err != nil {
		t.Fatal(err)
	}
	ack := readDistributed(t, connections[0], "ack")
	delivered := readDistributed(t, connections[1], "message")
	if !ack.Ack.Durable || delivered.Message.MessageID != ack.Ack.MessageID {
		t.Fatal("cross-node durable delivery failed")
	}
	source := sourceEvent(t, f, strconv.FormatInt(int64(ack.Ack.MessageID), 10))
	if err := broker.Publish(ctx, source); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "replayed event not consumed", func() bool { seenMu.Lock(); defer seenMu.Unlock(); return seen["realtime-1:"+source.EventID] >= 2 })
	barrier := func(conn *ws.Conn) {
		t.Helper()
		if err := conn.WriteMessage(ws.TextMessage, []byte("ping")); err != nil {
			t.Fatal(err)
		}
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		for {
			var frame realtime.Frame
			if err := conn.ReadJSON(&frame); err != nil {
				t.Fatal(err)
			}
			if frame.Message != nil {
				t.Fatal("duplicate or unauthorized message crossed delivery barrier", frame.Message.MessageID)
			}
			if frame.Event == "pong" {
				return
			}
		}
	}
	barrier(connections[1])
	// Poison records and forged metadata are durably quarantined, then valid
	// records in the same partition continue to the correct recipient.
	key := []byte(source.Topic + ":" + source.Key)
	if err := broker.Writer.WriteMessages(ctx, k.Message{Key: key, Value: []byte("{bad json")}); err != nil {
		t.Fatal(err)
	}
	forged := source
	var payload messaging.Event
	if err := json.Unmarshal(forged.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	payload.Recipients = []messaging.ID{messaging.ID(f.Users[2].ID)}
	forged.Payload, _ = json.Marshal(payload)
	data, _ := json.Marshal(forged)
	if err := broker.Writer.WriteMessages(ctx, k.Message{Key: key, Value: data}); err != nil {
		t.Fatal(err)
	}
	if err := connections[0].WriteJSON(f.request("cross-node-2", "after poison")); err != nil {
		t.Fatal(err)
	}
	readDistributed(t, connections[0], "ack")
	delivered = readDistributed(t, connections[1], "message")
	if delivered.Message.ClientMessageID != "cross-node-2" {
		t.Fatal("poison blocked stream")
	}
	eventually(t, 10*time.Second, "poison records not retained", func() bool {
		var n int
		return f.DB.QueryRow("SELECT COUNT(*) FROM event_dead_letter WHERE topic=?", broker.Config.Topic).Scan(&n) == nil && n == 2
	})
	second := sourceEvent(t, f, strconv.FormatInt(int64(delivered.Message.MessageID), 10))
	eventually(t, 10*time.Second, "second node did not consume poison barrier", func() bool { seenMu.Lock(); defer seenMu.Unlock(); return seen["realtime-0:"+second.EventID] >= 1 })
	barrier(connections[2])
	if _, err := f.Social.Request(ctx, f.Users[0].ID, f.Users[2].ID, "distributed notice"); err != nil {
		t.Fatal(err)
	}
	notice := readDistributed(t, connections[2], "notification")
	if notice.Notification.ReceiverID != f.Users[2].ID || notice.Notification.Type != 101 {
		t.Fatal("notification routed to wrong recipient")
	}
	// Red packets are created through HTTP and delivered through the same durable
	// event path; their funds still commit before either acknowledgement or push.
	fundPacketSender(t, f, 100000)
	body := map[string]any{"sessionId": strconv.FormatInt(f.SessionID, 10), "sessionType": 0, "receiverId": strconv.FormatInt(f.Users[1].ID, 10), "clientMessageId": "bus-packet", "body": map[string]any{"redPacketType": 0, "totalAmount": "0.01", "totalCount": 1}}
	var sent struct {
		ID string `json:"redPacketId"`
	}
	json.Unmarshal(call("POST", "/api/chat/redPacket/send", f.Users[0].Token, body, 200), &sent)
	delivered = readDistributed(t, connections[1], "message")
	if delivered.Message.Type != 3 || delivered.Message.Body.RedPacketID != sent.ID {
		t.Fatal("HTTP packet was not pushed across nodes")
	}
	call("POST", "/api/chat/redPacket/receive", f.Users[1].Token, map[string]string{"redPacketId": sent.ID}, 200)
	assertReconciles(t, packetService(f))
	registrations[0].Close()
	eventually(t, 3*time.Second, "retired realtime node still discovered", func() bool { return len(resolver.List("realtime")) == 1 })
	connections[0].Close()
	replacement, _, err := ws.DefaultDialer.Dial(address, http.Header{"Authorization": []string{"Bearer " + f.Users[0].Token}})
	if err != nil {
		t.Fatal(err)
	}
	defer replacement.Close()
	readDistributed(t, replacement, "ready")
	eventually(t, 2*time.Second, "WS reconnection did not fail over", func() bool { return hubs[1].Online() == 2 })
	if err := replacement.WriteJSON(f.request("after-failover", "reconnected")); err != nil {
		t.Fatal(err)
	}
	readDistributed(t, replacement, "ack")
	delivered = readDistributed(t, connections[1], "message")
	if delivered.Message.ClientMessageID != "after-failover" {
		t.Fatal("failover lost delivery")
	}
	// Use the real Kafka writer against an unavailable endpoint. Durable WS
	// acknowledgement must survive producer failure and later worker recovery.
	failed, err := bus.New(ctx, f.DB, bus.Config{Brokers: []string{"127.0.0.1:1"}, Topic: broker.Config.Topic, SkipCreate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer failed.Close()
	sink.set(failed)
	if err := replacement.WriteJSON(f.request("producer-offline", "durable during producer failure")); err != nil {
		t.Fatal(err)
	}
	offlineAck := readDistributed(t, replacement, "ack")
	if !offlineAck.Ack.Durable {
		t.Fatal("producer outage lost durable acknowledgement")
	}
	retained := sourceEvent(t, f, strconv.FormatInt(int64(offlineAck.Ack.MessageID), 10))
	eventually(t, 10*time.Second, "failed publication not retained", func() bool {
		var attempts int
		var published bool
		return f.DB.QueryRow("SELECT attempts,published_at IS NOT NULL FROM event_outbox WHERE event_id=?", retained.EventID).Scan(&attempts, &published) == nil && attempts > 0 && !published
	})
	sink.set(broker)
	if _, err := f.DB.Exec("UPDATE event_outbox SET next_attempt=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE event_id=?", retained.EventID); err != nil {
		t.Fatal(err)
	}
	delivered = readDistributed(t, connections[1], "message")
	if delivered.Message.ClientMessageID != "producer-offline" {
		t.Fatal("producer recovery lost message")
	}
	// Stop just node B's consumer while sockets stay connected, then reuse its
	// stable group and recover the event that arrived while it was offline.
	consumerStops[1]()
	<-consumerDone[1]
	if err := replacement.WriteJSON(f.request("consumer-restart", "pending consumer restart")); err != nil {
		t.Fatal(err)
	}
	restartAck := readDistributed(t, replacement, "ack")
	pending := sourceEvent(t, f, strconv.FormatInt(int64(restartAck.Ack.MessageID), 10))
	eventually(t, 5*time.Second, "restart event not published", func() bool {
		var published bool
		return f.DB.QueryRow("SELECT published_at IS NOT NULL FROM event_outbox WHERE event_id=?", pending.EventID).Scan(&published) == nil && published
	})
	done := make(chan struct{})
	jobs.Add(1)
	go consume(ctx, "realtime-1", hubs[1], done)
	delivered = readDistributed(t, connections[1], "message")
	if delivered.Message.ClientMessageID != "consumer-restart" {
		t.Fatal("stable consumer restart did not recover message")
	}
}
