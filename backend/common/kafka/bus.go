package kafka

import (
	"backend/common/events"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	k "github.com/segmentio/kafka-go"
	"github.com/segmentio/kafka-go/sasl"
	"github.com/segmentio/kafka-go/sasl/plain"
	"log/slog"
	"net"
	"regexp"
	"strconv"
	"time"
)

type Config struct {
	Brokers           []string
	Topic             string `json:",default=infinitechat-events"`
	Partitions        int    `json:",default=3"`
	ReplicationFactor int    `json:",default=1"`
	TLS               bool   `json:",default=false"`
	Username          string `json:",optional"`
	Password          string `json:",optional"`
	SkipCreate        bool   `json:",default=false"`
}
type Bus struct {
	DB        *sql.DB
	Config    Config
	Writer    *k.Writer
	dialer    *k.Dialer
	transport *k.Transport
}

var namePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

func New(ctx context.Context, db *sql.DB, c Config) (*Bus, error) {
	if len(c.Brokers) == 0 {
		return nil, fmt.Errorf("Kafka brokers required")
	}
	for _, address := range c.Brokers {
		if _, _, err := net.SplitHostPort(address); err != nil {
			return nil, fmt.Errorf("invalid Kafka broker address")
		}
	}
	if c.Topic == "" {
		c.Topic = "infinitechat-events"
	}
	if !namePattern.MatchString(c.Topic) {
		return nil, fmt.Errorf("invalid Kafka topic")
	}
	if c.Partitions == 0 {
		c.Partitions = 3
	}
	if c.ReplicationFactor == 0 {
		c.ReplicationFactor = 1
	}
	if c.Partitions < 1 || c.ReplicationFactor < 1 {
		return nil, fmt.Errorf("invalid Kafka replication or partition count")
	}
	var security *tls.Config
	var mechanism sasl.Mechanism
	if c.TLS {
		security = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if c.Username != "" || c.Password != "" {
		if !c.TLS || c.Username == "" || c.Password == "" {
			return nil, fmt.Errorf("Kafka SASL PLAIN requires TLS and both credentials")
		}
		mechanism = plain.Mechanism{Username: c.Username, Password: c.Password}
	}
	dialer := &k.Dialer{Timeout: 5 * time.Second, TLS: security, SASLMechanism: mechanism}
	transport := &k.Transport{TLS: security, SASL: mechanism, DialTimeout: 5 * time.Second}
	bus := &Bus{DB: db, Config: c, dialer: dialer, transport: transport}
	if !c.SkipCreate {
		if err := bus.ensureTopic(ctx); err != nil {
			transport.CloseIdleConnections()
			return nil, err
		}
	}
	bus.Writer = &k.Writer{Addr: k.TCP(c.Brokers...), Topic: c.Topic, Balancer: &k.Hash{}, RequiredAcks: k.RequireAll, Async: false, BatchSize: 1, MaxAttempts: 1, WriteTimeout: 4 * time.Second, Transport: transport}
	return bus, nil
}
func (b *Bus) ensureTopic(ctx context.Context) error {
	var last error
	for _, broker := range b.Config.Brokers {
		conn, err := b.dialer.DialContext(ctx, "tcp", broker)
		if err != nil {
			last = err
			continue
		}
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		controller, err := conn.Controller()
		conn.Close()
		if err != nil {
			last = err
			continue
		}
		admin, err := b.dialer.DialContext(ctx, "tcp", net.JoinHostPort(controller.Host, strconv.Itoa(controller.Port)))
		if err != nil {
			last = err
			continue
		}
		admin.SetDeadline(time.Now().Add(5 * time.Second))
		err = admin.CreateTopics(k.TopicConfig{Topic: b.Config.Topic, NumPartitions: b.Config.Partitions, ReplicationFactor: b.Config.ReplicationFactor})
		admin.Close()
		if err == nil || errors.Is(err, k.TopicAlreadyExists) {
			return nil
		}
		last = err
	}
	return last
}
func (b *Bus) Publish(ctx context.Context, event events.Envelope) error {
	if err := event.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return b.Writer.WriteMessages(ctx, k.Message{Key: []byte(event.Topic + ":" + event.Key), Value: data})
}
func (b *Bus) Close() error { err := b.Writer.Close(); b.transport.CloseIdleConnections(); return err }

type rejected struct{ reason string }

func (e *rejected) Error() string { return e.reason }

// verify fences Kafka input to the canonical committed outbox. A forged or
// malformed broker record cannot manufacture a message or cross-user notice.
func (b *Bus) verify(ctx context.Context, e events.Envelope) error {
	var topic, key string
	var payload []byte
	var created time.Time
	var quarantine int
	err := b.DB.QueryRowContext(ctx, `SELECT o.topic,o.aggregate_key,o.payload,o.created_at,(SELECT COUNT(*) FROM outbox_quarantine q WHERE q.event_id=o.event_id) FROM event_outbox o WHERE o.event_id=?`, e.EventID).Scan(&topic, &key, &payload, &created, &quarantine)
	if err == sql.ErrNoRows {
		return &rejected{"event_not_in_outbox"}
	}
	if err != nil {
		return err
	}
	expected, err := events.CanonicalJSON(payload)
	if err != nil {
		return &rejected{"invalid_outbox_payload"}
	}
	actual, err := events.CanonicalJSON(e.Payload)
	if err != nil {
		return &rejected{"invalid_event_payload"}
	}
	if quarantine != 0 || topic != e.Topic || key != e.Key || !bytes.Equal(expected, actual) || !created.Equal(e.CreatedAt) {
		return &rejected{"event_does_not_match_outbox"}
	}
	return nil
}
func (b *Bus) deadLetter(ctx context.Context, m k.Message, reason string) error {
	sum := fmt.Sprintf("%x", sha256.Sum256(m.Value))
	payload := m.Value
	if len(payload) > 1<<20 {
		payload = payload[:1<<20]
	}
	_, err := b.DB.ExecContext(ctx, "INSERT INTO event_dead_letter(topic,partition_id,offset_id,reason,payload,sha256) VALUES(?,?,?,?,?,?) ON DUPLICATE KEY UPDATE offset_id=VALUES(offset_id)", m.Topic, m.Partition, m.Offset, reason, payload, sum)
	return err
}

// Consume uses a distinct, stable group per Realtime node. Every node sees the
// event stream and only enqueues to its own sockets. Offsets commit after handling
// or durable dead-lettering, never on a transient database/handler failure.
func (b *Bus) Consume(ctx context.Context, nodeID string, handle func(context.Context, events.Envelope) error) error {
	if !namePattern.MatchString(nodeID) {
		return fmt.Errorf("invalid Kafka node ID")
	}
	reader := k.NewReader(k.ReaderConfig{Brokers: b.Config.Brokers, Topic: b.Config.Topic, GroupID: "ic." + b.Config.Topic + "." + nodeID, Dialer: b.dialer, MinBytes: 1, MaxBytes: 1 << 20, MaxWait: 250 * time.Millisecond, StartOffset: k.FirstOffset, CommitInterval: 0, SessionTimeout: 6 * time.Second, HeartbeatInterval: time.Second, RebalanceTimeout: 10 * time.Second, QueueCapacity: 100})
	defer reader.Close()
	for ctx.Err() == nil {
		message, err := reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			slog.WarnContext(ctx, "Kafka fetch failed; retrying", "error", err)
			if !pause(ctx, time.Second) {
				return nil
			}
			continue
		}
		for ctx.Err() == nil {
			var envelope events.Envelope
			var failure error
			if err := json.Unmarshal(message.Value, &envelope); err != nil {
				failure = &rejected{"invalid_event_json"}
			} else if err := envelope.Validate(); err != nil {
				failure = &rejected{"invalid_event_schema"}
			} else {
				failure = b.verify(ctx, envelope)
				if failure == nil {
					failure = handle(ctx, envelope)
				}
			}
			var permanent *rejected
			if errors.As(failure, &permanent) {
				failure = b.deadLetter(ctx, message, permanent.reason)
			}
			if failure == nil {
				break
			}
			if ctx.Err() != nil {
				return nil
			}
			slog.WarnContext(ctx, "event handling failed; offset retained", "error", failure)
			if !pause(ctx, time.Second) {
				return nil
			}
		}
		// A failed commit may cause replay after rebalance/restart. Live clients
		// deduplicate by message sequence / notification ID; durable state is unchanged.
		commit, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = reader.CommitMessages(commit, message)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "Kafka offset commit failed; replay is safe", "error", err)
		}
	}
	return nil
}
func pause(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
