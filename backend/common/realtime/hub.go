// Package realtime provides authenticated WebSocket connections and serial writes.
package realtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"backend/common/account"
	"backend/common/authhttp"
	"backend/common/events"
	"backend/common/messaging"
	ws "github.com/gorilla/websocket"
)

type Config struct {
	Distributed    bool
	AllowedOrigins []string
	AuthInterval   time.Duration
	PingInterval   time.Duration
	ReadTimeout    time.Duration
}
type Ack struct {
	MessageID       messaging.ID `json:"messageId"`
	SessionID       messaging.ID `json:"sessionId"`
	Seq             messaging.ID `json:"seq"`
	ClientMessageID string       `json:"clientMessageId"`
	Durable         bool         `json:"durable"`
	Duplicate       bool         `json:"duplicate"`
}
type Failure struct {
	Code            int    `json:"code"`
	Message         string `json:"message"`
	ClientMessageID string `json:"clientMessageId,omitempty"`
}
type Frame struct {
	Notification *events.Notification `json:"notification,omitempty"`
	Event        string               `json:"event"`
	Message      *messaging.Message   `json:"message,omitempty"`
	Ack          *Ack                 `json:"ack,omitempty"`
	Error        *Failure             `json:"error,omitempty"`
}
type Hub struct {
	Accounts *account.Service
	Messages *messaging.Service
	Config   Config
	mu       sync.RWMutex
	clients  map[int64]map[*client]struct{}
	streams  [256]sync.Mutex
}
type client struct {
	hub         *Hub
	conn        *ws.Conn
	identity    account.Identity
	send        chan Frame
	done        chan struct{}
	once        sync.Once
	delivered   map[int64]int64
	notices     map[int64]bool
	noticeOrder []int64
}

func New(accounts *account.Service, messages *messaging.Service, cfg Config) *Hub {
	if cfg.AuthInterval == 0 {
		cfg.AuthInterval = 2 * time.Second
	}
	if cfg.PingInterval == 0 {
		cfg.PingInterval = 20 * time.Second
	}
	if cfg.ReadTimeout == 0 {
		cfg.ReadTimeout = 60 * time.Second
	}
	return &Hub{Accounts: accounts, Messages: messages, Config: cfg, clients: map[int64]map[*client]struct{}{}}
}
func (h *Hub) originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	for _, allowed := range h.Config.AllowedOrigins {
		if origin == allowed {
			return true
		}
	}
	return false
}
func (h *Hub) Handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.originAllowed(r) {
		httpxError(w, account.Forbidden)
		return
	}
	var identity account.Identity
	var err error
	if authorization := r.Header.Get("Authorization"); authorization != "" {
		parts := strings.Fields(authorization)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			httpxError(w, account.Unauthorized)
			return
		}
		identity, err = h.Accounts.Authenticate(r.Context(), parts[1])
	} else {
		identity, err = h.Accounts.ConsumeTicket(r.Context(), r.URL.Query().Get("ticket"))
	}
	if err != nil {
		httpxError(w, err)
		return
	}
	if err := h.Accounts.Limit(r.Context(), "ws-connect:"+strconv.FormatInt(identity.UserID, 10), 60, time.Minute); err != nil {
		httpxError(w, err)
		return
	}
	upgrader := ws.Upgrader{ReadBufferSize: 4096, WriteBufferSize: 4096, CheckOrigin: h.originAllowed}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &client{hub: h, conn: conn, identity: identity, send: make(chan Frame, 64), done: make(chan struct{}), delivered: map[int64]int64{}, notices: map[int64]bool{}}
	h.mu.Lock()
	if h.clients[identity.UserID] == nil {
		h.clients[identity.UserID] = map[*client]struct{}{}
	}
	h.clients[identity.UserID][c] = struct{}{}
	h.mu.Unlock()
	c.enqueue(Frame{Event: "ready"})
	defer c.close()
	go c.writeLoop()
	c.readLoop()
}
func httpxError(w http.ResponseWriter, err error) {
	status := 500
	message := "服务暂时不可用"
	var problem *account.Error
	if errors.As(err, &problem) {
		status, message = problem.Status, problem.Message
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(authhttp.ErrorResponse{Code: status, Message: message})
}
func (c *client) close() {
	c.once.Do(func() {
		close(c.done)
		c.conn.Close()
		c.hub.mu.Lock()
		delete(c.hub.clients[c.identity.UserID], c)
		if len(c.hub.clients[c.identity.UserID]) == 0 {
			delete(c.hub.clients, c.identity.UserID)
		}
		c.hub.mu.Unlock()
	})
}
func (c *client) enqueue(frame Frame) {
	select {
	case <-c.done:
		return
	default:
	}
	select {
	case c.send <- frame:
	default:
		c.close()
	}
}
func (c *client) readLoop() {
	c.conn.SetReadLimit(64 << 10)
	c.conn.SetReadDeadline(time.Now().Add(c.hub.Config.ReadTimeout))
	c.conn.SetPongHandler(func(string) error { return c.conn.SetReadDeadline(time.Now().Add(c.hub.Config.ReadTimeout)) })
	for {
		kind, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		if kind != ws.TextMessage {
			c.enqueue(Frame{Event: "error", Error: &Failure{Code: 400, Message: "只接受文本 JSON 消息"}})
			continue
		}
		c.conn.SetReadDeadline(time.Now().Add(c.hub.Config.ReadTimeout))
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := c.hub.Accounts.CheckIdentity(ctx, c.identity); err != nil {
			cancel()
			return
		}
		if string(data) == "ping" {
			cancel()
			c.enqueue(Frame{Event: "pong"})
			continue
		}
		var req messaging.Request
		if err := json.Unmarshal(data, &req); err != nil {
			cancel()
			c.enqueue(Frame{Event: "error", Error: &Failure{Code: 400, Message: "消息格式错误"}})
			continue
		}
		if err := c.hub.Accounts.Limit(ctx, "message:"+strconv.FormatInt(c.identity.UserID, 10), 120, time.Minute); err != nil {
			cancel()
			c.failure(req.ClientMessageID, err)
			continue
		}
		stream := &c.hub.streams[uint64(req.SessionID)%uint64(len(c.hub.streams))]
		stream.Lock()
		result, err := c.hub.Messages.Send(account.WithIdentity(ctx, c.identity), c.identity.UserID, req)
		if err == nil {
			m := result.Message
			c.enqueue(Frame{Event: "ack", Ack: &Ack{MessageID: m.MessageID, SessionID: m.SessionID, Seq: m.Seq, ClientMessageID: m.ClientMessageID, Durable: true, Duplicate: result.Duplicate}})
			if !result.Duplicate && !c.hub.Config.Distributed {
				c.hub.Publish(result.Message, result.Recipients)
				for _, reply := range result.Replies {
					c.hub.Publish(reply, result.Recipients)
				}
			}
		} else {
			c.failure(req.ClientMessageID, err)
		}
		stream.Unlock()
		cancel()
	}
}
func (c *client) failure(clientID string, err error) {
	status, message := 500, "消息未确认，请使用同一 clientMessageId 重试"
	var problem *account.Error
	if errors.As(err, &problem) {
		status, message = problem.Status, problem.Message
	}
	c.enqueue(Frame{Event: "error", Error: &Failure{Code: status, Message: message, ClientMessageID: clientID}})
}
func (c *client) writeLoop() {
	defer c.close()
	authTicker := time.NewTicker(c.hub.Config.AuthInterval)
	defer authTicker.Stop()
	pingTicker := time.NewTicker(c.hub.Config.PingInterval)
	defer pingTicker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-authTicker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			err := c.hub.Accounts.CheckIdentity(ctx, c.identity)
			cancel()
			if err != nil {
				return
			}
		case <-pingTicker.C:
			c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := c.conn.WriteMessage(ws.PingMessage, nil); err != nil {
				return
			}
		case frame := <-c.send:
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			err := c.hub.Accounts.CheckIdentity(ctx, c.identity)
			hidden := false
			if err == nil && frame.Message != nil {
				var joined int64
				joined, _, err = c.hub.Messages.CanRead(ctx, c.hub.Messages.DB, c.identity.UserID, int64(frame.Message.SessionID))
				hidden = err == nil && int64(frame.Message.Seq) < joined
				if errors.Is(err, account.Forbidden) {
					hidden = true
					err = nil
				}
				if last, ok := c.delivered[int64(frame.Message.SessionID)]; ok && int64(frame.Message.Seq) <= last {
					hidden = true
				}
			}
			if err == nil && frame.Notification != nil {
				n := frame.Notification
				hidden = n.ReceiverID != c.identity.UserID || c.notices[n.ID]
				if !hidden {
					var read bool
					err = c.hub.Messages.DB.QueryRowContext(ctx, "SELECT is_read FROM system_notification WHERE id=? AND receiver_id=?", n.ID, c.identity.UserID).Scan(&read)
					if errors.Is(err, sql.ErrNoRows) {
						hidden = true
						err = nil
					}
					hidden = hidden || read
				}
			}
			cancel()
			if err != nil {
				return
			}
			if hidden {
				continue
			}
			c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := c.conn.WriteJSON(frame); err != nil {
				return
			}
			if frame.Message != nil {
				if len(c.delivered) >= 1024 {
					c.delivered = map[int64]int64{}
				}
				c.delivered[int64(frame.Message.SessionID)] = int64(frame.Message.Seq)
			}
			if frame.Notification != nil {
				id := frame.Notification.ID
				c.notices[id] = true
				c.noticeOrder = append(c.noticeOrder, id)
				if len(c.noticeOrder) > 4096 {
					delete(c.notices, c.noticeOrder[0])
					c.noticeOrder = c.noticeOrder[1:]
				}
			}
		}
	}
}

// AcceptEvent is called only after the bus validates the committed outbox.
func (h *Hub) AcceptEvent(ctx context.Context, e events.Envelope) error {
	if err := e.Validate(); err != nil {
		return err
	}
	if e.Topic == events.MessageTopic {
		var message messaging.Event
		if err := json.Unmarshal(e.Payload, &message); err != nil {
			return err
		}
		h.Publish(message.Message, message.Recipients)
		return nil
	}
	var notification events.Notification
	if err := json.Unmarshal(e.Payload, &notification); err != nil {
		return err
	}
	h.mu.RLock()
	targets := []*client{}
	for client := range h.clients[notification.ReceiverID] {
		targets = append(targets, client)
	}
	h.mu.RUnlock()
	for _, client := range targets {
		copy := notification
		client.enqueue(Frame{Event: "notification", Notification: &copy})
	}
	return nil
}
func (h *Hub) Publish(message messaging.Message, recipients []messaging.ID) {
	h.mu.RLock()
	targets := []*client{}
	for _, recipient := range recipients {
		for c := range h.clients[int64(recipient)] {
			targets = append(targets, c)
		}
	}
	h.mu.RUnlock()
	for _, c := range targets {
		copy := message
		c.enqueue(Frame{Event: "message", Message: &copy})
	}
}
func (h *Hub) Close() {
	h.mu.RLock()
	clients := []*client{}
	for _, set := range h.clients {
		for c := range set {
			clients = append(clients, c)
		}
	}
	h.mu.RUnlock()
	for _, c := range clients {
		c.close()
	}
}
func (h *Hub) Online() int { h.mu.RLock(); defer h.mu.RUnlock(); return len(h.clients) }
