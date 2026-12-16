// Package testkit contains destructive fixture cleanup guarded to *_test schemas.
package testkit

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func CleanUsers(ctx context.Context, db *sql.DB, accounts ...string) error {
	var schema string
	if err := db.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&schema); err != nil {
		return err
	}
	if !strings.HasSuffix(schema, "_test") {
		return fmt.Errorf("fixture cleanup requires a _test schema")
	}
	for _, value := range accounts {
		var id int64
		err := db.QueryRowContext(ctx, "SELECT user_id FROM user WHERE email=? OR phone=?", value, value).Scan(&id)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return err
		}
		rows, err := db.QueryContext(ctx, "SELECT session_id FROM user_session WHERE user_id=?", id)
		if err != nil {
			return err
		}
		sessions := []int64{}
		for rows.Next() {
			var sid int64
			if err := rows.Scan(&sid); err != nil {
				rows.Close()
				return err
			}
			sessions = append(sessions, sid)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, sid := range sessions {
			var packetTables int
			if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='packet_state'").Scan(&packetTables); err != nil {
				return err
			}
			if packetTables != 0 {
				if err := cleanPackets(ctx, db, sid); err != nil {
					return err
				}
			}
			// Messages are owned by their conversation; removing fixture users
			// must not leave sequence, replay or unread rows for later runs.
			for _, statement := range []string{"DELETE FROM message_index WHERE session_id=?", "DELETE FROM message WHERE session_id=?", "DELETE FROM session_read_state WHERE session_id=?", "DELETE FROM session_sequence WHERE session_id=?"} {
				var exists int
				table := strings.Split(statement, " ")[2]
				if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name=?", table).Scan(&exists); err != nil {
					return err
				}
				if exists != 0 {
					if _, err := db.ExecContext(ctx, statement, sid); err != nil {
						return err
					}
				}
			}
			for _, statement := range []string{"DELETE FROM event_outbox WHERE aggregate_key=CAST(? AS CHAR)", "DELETE FROM direct_session WHERE session_id=?", "DELETE FROM user_session WHERE session_id=?", "DELETE FROM session WHERE session_id=?"} {
				if strings.HasPrefix(statement, "DELETE FROM event_outbox") {
					if err := cleanEvents(ctx, db, sid); err != nil {
						return err
					}
					continue
				}
				if _, err := db.ExecContext(ctx, statement, sid); err != nil {
					return err
				}
			}
		}
		statements := []string{
			"DELETE FROM friend_application_read WHERE user_id=?",
			"DELETE FROM apply_friend WHERE sender_id=? OR receiver_id=?",
			"DELETE FROM friend WHERE user_id=? OR friend_id=?",
			"DELETE h FROM auth_spent_refresh h JOIN auth_session a ON a.session_id=h.session_id WHERE a.user_id=?",
			"DELETE FROM auth_session WHERE user_id=?",
			"DELETE FROM user_balance WHERE user_id=?",
			"DELETE FROM balance_log WHERE user_id=?",
			"DELETE FROM system_notification WHERE receiver_id=?",
			"DELETE FROM event_outbox WHERE aggregate_key=CAST(? AS CHAR)",
			"DELETE FROM user WHERE user_id=?",
		}
		var ticketsExist int
		for _, table := range []string{"media_upload", "wallet_operation", "system_bot"} {
			var exists int
			if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name=?", table).Scan(&exists); err != nil {
				return err
			}
			if exists != 0 {
				if _, err := db.ExecContext(ctx, "DELETE FROM "+table+" WHERE user_id=?", id); err != nil {
					return err
				}
			}
		}
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='ws_ticket'").Scan(&ticketsExist); err != nil {
			return err
		}
		if ticketsExist != 0 {
			if _, err := db.ExecContext(ctx, "DELETE FROM ws_ticket WHERE user_id=?", id); err != nil {
				return err
			}
		}
		var groupRequestsExist int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='group_request'").Scan(&groupRequestsExist); err != nil {
			return err
		}
		if groupRequestsExist != 0 {
			if _, err := db.ExecContext(ctx, "DELETE FROM group_request WHERE user_id=?", id); err != nil {
				return err
			}
		}
		for _, statement := range statements {
			if strings.HasPrefix(statement, "DELETE FROM event_outbox") {
				if err := cleanEvents(ctx, db, id); err != nil {
					return err
				}
				continue
			}
			args := []any{id}
			if strings.Count(statement, "?") == 2 {
				args = append(args, id)
			}
			if _, err := db.ExecContext(ctx, statement, args...); err != nil {
				return err
			}
		}
	}
	return nil
}

func cleanPackets(ctx context.Context, db *sql.DB, sid int64) error {
	rows, err := db.QueryContext(ctx, "SELECT red_packet_id FROM red_packet WHERE session_id=?", sid)
	if err != nil {
		return err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		for _, statement := range []string{"DELETE FROM packet_retry WHERE packet_id=?", "DELETE FROM packet_share WHERE packet_id=?", "DELETE FROM packet_eligible WHERE packet_id=?", "DELETE FROM packet_request WHERE packet_id=?", "DELETE FROM packet_state WHERE packet_id=?", "DELETE FROM red_packet_receive WHERE red_packet_id=?", "DELETE FROM red_packet WHERE red_packet_id=?"} {
			if _, err := db.ExecContext(ctx, statement, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// Select fixture-owned primary keys before deleting. An unindexed predicate
// DELETE can lock other packages' outbox rows and deadlock their transactions.
func cleanEvents(ctx context.Context, db *sql.DB, aggregate int64) error {
	rows, err := db.QueryContext(ctx, "SELECT event_id FROM event_outbox WHERE aggregate_key=CAST(? AS CHAR)", aggregate)
	if err != nil {
		return err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := db.ExecContext(ctx, "DELETE FROM event_outbox WHERE event_id=?", id); err != nil {
			return err
		}
	}
	return nil
}
