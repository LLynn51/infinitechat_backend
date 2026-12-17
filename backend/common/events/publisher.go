package events

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"log/slog"
	"strconv"
	"time"
)

type Sink interface {
	Publish(context.Context, Envelope) error
}
type Outbox struct {
	DB    *sql.DB
	Sink  Sink
	Batch int
}

// Tick holds a connection-scoped database leadership lock through this batch.
// A send may succeed before SQL marking fails; consumers must tolerate replay.
func (o *Outbox) Tick(ctx context.Context) (int, error) {
	conn, err := o.DB.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	var schema string
	if err := conn.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&schema); err != nil {
		return 0, err
	}
	lock := fmt.Sprintf("infinitechat:outbox:%x", sha256.Sum256([]byte(schema)))[:64]
	var owned int
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?,0)", lock).Scan(&owned); err != nil {
		return 0, err
	}
	if owned != 1 {
		return 0, nil
	}
	defer func() {
		release, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		conn.ExecContext(release, "SELECT RELEASE_LOCK(?)", lock)
	}()
	limit := o.Batch
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := conn.QueryContext(ctx, `SELECT o.event_id,o.topic,o.aggregate_key,o.payload,o.created_at FROM event_outbox o
 WHERE o.published_at IS NULL AND o.next_attempt<=UTC_TIMESTAMP(6) AND NOT EXISTS(SELECT 1 FROM outbox_quarantine q WHERE q.event_id=o.event_id)
 AND NOT EXISTS(SELECT 1 FROM event_outbox p WHERE p.topic=o.topic AND p.aggregate_key=o.aggregate_key AND p.published_at IS NULL
 AND NOT EXISTS(SELECT 1 FROM outbox_quarantine q WHERE q.event_id=p.event_id)
 AND ((o.topic='message-topic' AND CAST(JSON_UNQUOTE(JSON_EXTRACT(p.payload,'$.message.seq')) AS UNSIGNED)<CAST(JSON_UNQUOTE(JSON_EXTRACT(o.payload,'$.message.seq')) AS UNSIGNED))
 OR (o.topic<>'message-topic' AND (p.created_at<o.created_at OR (p.created_at=o.created_at AND p.event_id<o.event_id)))))
 ORDER BY o.created_at,o.event_id LIMIT ?`, limit)
	if err != nil {
		return 0, err
	}
	batch := []Envelope{}
	for rows.Next() {
		var id int64
		var e Envelope
		var payload []byte
		if err := rows.Scan(&id, &e.Topic, &e.Key, &payload, &e.CreatedAt); err != nil {
			rows.Close()
			return 0, err
		}
		e.Payload = payload
		e.EventID = strconv.FormatInt(id, 10)
		batch = append(batch, e)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	count := 0
	var first error
	for _, e := range batch {
		var held bool
		if err := conn.QueryRowContext(ctx, "SELECT IS_USED_LOCK(?)=CONNECTION_ID()", lock).Scan(&held); err != nil {
			return count, err
		}
		if !held {
			return count, fmt.Errorf("outbox leadership lost")
		}
		if err := e.Validate(); err != nil {
			if _, err := conn.ExecContext(ctx, "INSERT INTO outbox_quarantine(event_id,reason) VALUES(?,'invalid_event_schema') ON DUPLICATE KEY UPDATE event_id=VALUES(event_id)", e.EventID); err != nil {
				return count, err
			}
			count++
			continue
		}
		send, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := o.Sink.Publish(send, e)
		cancel()
		if err != nil {
			if first == nil {
				first = err
			}
			if _, retryErr := conn.ExecContext(ctx, `UPDATE event_outbox SET next_attempt=TIMESTAMPADD(SECOND,LEAST(60,1 << LEAST(attempts,6)),UTC_TIMESTAMP(6)),attempts=attempts+1 WHERE event_id=? AND published_at IS NULL`, e.EventID); retryErr != nil {
				return count, retryErr
			}
			continue
		}
		if _, err := conn.ExecContext(ctx, "UPDATE event_outbox SET published_at=UTC_TIMESTAMP(6) WHERE event_id=? AND published_at IS NULL", e.EventID); err != nil {
			return count, err
		}
		count++
	}
	return count, first
}
func (o *Outbox) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 100 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		count, err := o.Tick(ctx)
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "outbox publication failed; retained for retry", "error", err)
		}
		if ctx.Err() != nil {
			return
		}
		// Drain a busy stream without imposing a fixed messages-per-poll cap.
		if count > 0 && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
