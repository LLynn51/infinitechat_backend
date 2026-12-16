package packet

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// Sweep recovers all due packets from durable state, including after downtime.
// Each packet commits separately; one failed refund does not block other work.
func (s *Service) Sweep(ctx context.Context, limit int) (int, error) {
	if limit < 1 || limit > 1000 {
		return 0, fmt.Errorf("invalid expiry batch limit")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT p.packet_id FROM packet_state p LEFT JOIN packet_retry r ON r.packet_id=p.packet_id WHERE p.remaining_count>0 AND p.expires_at<=UTC_TIMESTAMP(6) AND (r.packet_id IS NULL OR r.next_attempt<=UTC_TIMESTAMP(6)) ORDER BY p.expires_at,p.packet_id LIMIT ?`, limit)
	if err != nil {
		return 0, err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	count := 0
	var first error
	for _, id := range ids {
		if err := s.Expire(ctx, id); err != nil {
			if ctx.Err() == nil {
				_, retryErr := s.DB.ExecContext(ctx, `INSERT INTO packet_retry(packet_id,attempts,next_attempt) VALUES(?,1,TIMESTAMPADD(SECOND,1,UTC_TIMESTAMP(6))) ON DUPLICATE KEY UPDATE next_attempt=TIMESTAMPADD(SECOND,LEAST(60,1 << LEAST(attempts,6)),UTC_TIMESTAMP(6)),attempts=attempts+1,updated_at=UTC_TIMESTAMP(6)`, id)
				if retryErr != nil {
					slog.ErrorContext(ctx, "record packet retry failed", "packetId", id, "error", retryErr)
				}
			}
			if first == nil {
				first = err
			}
			slog.ErrorContext(ctx, "packet refund failed; retained for retry", "packetId", id, "error", err)
		} else {
			if _, err := s.DB.ExecContext(ctx, "DELETE FROM packet_retry WHERE packet_id=?", id); err != nil {
				if first == nil {
					first = err
				}
			}
			count++
		}
	}
	return count, first
}
func (s *Service) RunExpiry(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := s.Sweep(ctx, 100); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "packet expiry sweep failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
