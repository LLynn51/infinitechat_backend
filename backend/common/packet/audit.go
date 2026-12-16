package packet

import (
	"context"
	"database/sql"
	"strconv"
)

type Violation struct {
	Entity    string `json:"entity"`
	ID        string `json:"id"`
	Invariant string `json:"invariant"`
}
type Audit struct {
	Packets    int         `json:"packets"`
	Wallets    int         `json:"wallets"`
	Violations []Violation `json:"violations"`
}

// Reconcile uses one repeatable-read snapshot; concurrent committed claims
// cannot produce false drift between the allocation, journal and balance reads.
// It reports discrepancies and never silently repairs financial history.
func (s *Service) Reconcile(ctx context.Context) (Audit, error) {
	out := Audit{Violations: []Violation{}}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT red_packet_id FROM red_packet ORDER BY red_packet_id")
	if err != nil {
		return out, err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return out, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	for _, id := range ids {
		out.Packets++
		flag := func(condition bool, invariant string) {
			if !condition {
				out.Violations = append(out.Violations, Violation{"packet", strconv.FormatInt(id, 10), invariant})
			}
		}
		r, err := load(ctx, tx, id, false)
		if err == NotFound {
			flag(false, "packet_state_and_message_exist")
			continue
		}
		if err != nil {
			return out, err
		}
		var shares, unclaimed, receivedCount int
		var total, unclaimedSum, received int64
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(SUM(amount),0),COALESCE(SUM(receiver_id IS NULL),0),COALESCE(SUM(IF(receiver_id IS NULL,amount,0)),0) FROM packet_share WHERE packet_id=?", id).Scan(&shares, &total, &unclaimed, &unclaimedSum); err != nil {
			return out, err
		}
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(SUM(amount),0) FROM red_packet_receive WHERE red_packet_id=?", id).Scan(&receivedCount, &received); err != nil {
			return out, err
		}
		flag(shares == r.Count && total == r.Total, "allocation_matches_total")
		flag(received+r.Remaining+r.Refunded == r.Total && r.Remaining >= 0 && r.Refunded >= 0, "escrow_conservation")
		flag(shares-unclaimed == receivedCount, "claim_count_matches_shares")
		var mismatched int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM packet_share s LEFT JOIN red_packet_receive rr ON rr.red_packet_id=s.packet_id AND rr.receiver_id=s.receiver_id WHERE s.packet_id=? AND s.receiver_id IS NOT NULL AND (rr.red_packet_receive_id IS NULL OR rr.amount<>s.amount)`, id).Scan(&mismatched); err != nil {
			return out, err
		}
		flag(mismatched == 0, "claimed_shares_match_receipts")
		switch r.Status {
		case Pending:
			flag(r.Refunded == 0 && r.Remaining == unclaimedSum && r.RemainingCount == unclaimed && r.RemainingCount > 0, "pending_escrow")
		case Completed:
			flag(r.Refunded == 0 && r.Remaining == 0 && r.RemainingCount == 0 && receivedCount == r.Count, "completed_escrow")
		case Expired:
			flag(r.Remaining == 0 && r.RemainingCount == 0 && r.Refunded == unclaimedSum && r.Refunded > 0, "expired_refund")
		default:
			flag(false, "known_packet_status")
		}
		var debitCount, creditCount, refundCount int
		var debit, credit, refund int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(type=0),0),COALESCE(SUM(IF(type=0,amount,0)),0),COALESCE(SUM(type=1),0),COALESCE(SUM(IF(type=1,amount,0)),0),COALESCE(SUM(type=2),0),COALESCE(SUM(IF(type=2,amount,0)),0) FROM balance_log WHERE related_id=? AND type IN (0,1,2)`, id).Scan(&debitCount, &debit, &creditCount, &credit, &refundCount, &refund); err != nil {
			return out, err
		}
		expectedRefunds := 0
		if r.Refunded > 0 {
			expectedRefunds = 1
		}
		flag(debitCount == 1 && debit == -r.Total && creditCount == receivedCount && credit == received && refundCount == expectedRefunds && refund == r.Refunded, "packet_journal_matches_escrow")
		var senderEntries int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM balance_log WHERE related_id=? AND user_id=? AND ((type=0 AND amount=?) OR (type=2 AND amount=?))", id, r.Sender, -r.Total, r.Refunded).Scan(&senderEntries); err != nil {
			return out, err
		}
		flag(senderEntries == 1+expectedRefunds, "sender_debit_and_refund")
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM red_packet_receive rr LEFT JOIN balance_log l ON l.related_id=rr.red_packet_id AND l.user_id=rr.receiver_id AND l.type=1 AND l.amount=rr.amount WHERE rr.red_packet_id=? AND l.balance_log_id IS NULL`, id).Scan(&mismatched); err != nil {
			return out, err
		}
		flag(mismatched == 0, "each_claim_credited")
		var messages int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM message m JOIN message_index i ON i.message_id=m.message_id WHERE m.message_id=? AND m.type=3 AND m.sender_id=? AND m.session_id=? AND JSON_UNQUOTE(JSON_EXTRACT(i.body,'$.body.redPacketId'))=CAST(? AS CHAR)`, r.MessageID, r.Sender, r.Session, id).Scan(&messages); err != nil {
			return out, err
		}
		flag(messages == 1, "durable_packet_message")
	}
	rows, err = tx.QueryContext(ctx, `SELECT b.user_id,b.balance,COALESCE(SUM(l.amount),0) FROM user_balance b LEFT JOIN balance_log l ON l.user_id=b.user_id GROUP BY b.user_id,b.balance`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var id, balance, journal int64
		if err := rows.Scan(&id, &balance, &journal); err != nil {
			rows.Close()
			return out, err
		}
		out.Wallets++
		if balance < 0 || balance != journal {
			out.Violations = append(out.Violations, Violation{"wallet", strconv.FormatInt(id, 10), "balance_matches_journal"})
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT o.balance_log_id FROM wallet_operation o LEFT JOIN balance_log l ON l.balance_log_id=o.balance_log_id WHERE l.balance_log_id IS NULL OR l.user_id<>o.user_id OR l.amount<>o.amount OR l.type<>o.type OR l.related_id<>o.related_id
	UNION ALL SELECT l.balance_log_id FROM balance_log l LEFT JOIN wallet_operation o ON o.balance_log_id=l.balance_log_id WHERE o.balance_log_id IS NULL`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return out, err
		}
		out.Violations = append(out.Violations, Violation{"operation", strconv.FormatInt(id, 10), "operation_matches_journal"})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}
