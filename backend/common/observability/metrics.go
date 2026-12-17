// Package observability exposes internal operational gauges without user data.
package observability

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"
)

func Metrics(db *sql.DB, online func() int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		up := 1
		if db.PingContext(ctx) != nil {
			up = 0
		}
		fmt.Fprintf(w, "infinitechat_db_up %d\n", up)
		if online != nil {
			fmt.Fprintf(w, "infinitechat_ws_online_users %d\n", online())
		}
		if up == 0 {
			return
		}
		queries := []struct{ name, query string }{{"infinitechat_outbox_pending", "SELECT COUNT(*) FROM event_outbox o WHERE published_at IS NULL AND NOT EXISTS(SELECT 1 FROM outbox_quarantine q WHERE q.event_id=o.event_id)"}, {"infinitechat_outbox_quarantined", "SELECT COUNT(*) FROM outbox_quarantine"}, {"infinitechat_event_dead_letters", "SELECT COUNT(*) FROM event_dead_letter"}, {"infinitechat_refunds_due", "SELECT COUNT(*) FROM packet_state WHERE remaining_count>0 AND expires_at<=UTC_TIMESTAMP(6)"}, {"infinitechat_refund_retries", "SELECT COALESCE(SUM(attempts),0) FROM packet_retry"}}
		for _, q := range queries {
			var value int64
			if err := db.QueryRowContext(ctx, q.query).Scan(&value); err != nil {
				fmt.Fprintf(w, "infinitechat_metrics_query_error 1\n")
				return
			}
			fmt.Fprintf(w, "%s %d\n", q.name, value)
		}
	}
}
