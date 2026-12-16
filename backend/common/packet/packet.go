// Package packet owns red-packet escrow, allocation, claims and refunds.
package packet

import (
	"backend/common/account"
	"backend/common/messaging"
	"backend/common/social"
	"backend/common/storage"
	"context"
	"database/sql"
	"strconv"
	"time"
)

const Pending = 0
const Completed = 1
const Expired = 2

var NotFound = &account.Error{Status: 404, Message: "红包不存在"}
var RequestConflict = &account.Error{Status: 409, Message: "相同 clientMessageId 的红包参数不一致"}

type Service struct {
	DB       *sql.DB
	Social   *social.Service
	Messages *messaging.Service
	TTL      time.Duration
}
type SendRequest struct {
	SenderID        int64  `json:"senderId"`
	SessionID       int64  `json:"sessionId"`
	SessionType     int    `json:"sessionType"`
	ReceiverID      int64  `json:"receiverId"`
	Kind            int    `json:"redPacketType"`
	TotalAmount     string `json:"totalAmount"`
	Count           int    `json:"totalCount"`
	Wrapper         string `json:"redPacketWrapperText"`
	ClientMessageID string `json:"clientMessageId"`
}
type SendResult struct {
	PacketID  string `json:"redPacketId"`
	MessageID string `json:"messageId"`
	Seq       string `json:"seq"`
	Durable   bool   `json:"durable"`
	Duplicate bool   `json:"duplicate"`
}
type ClaimResult struct {
	Status    int    `json:"status"`
	Message   string `json:"message"`
	Success   bool   `json:"success"`
	Duplicate bool   `json:"duplicate"`
	Amount    string `json:"amount"`
	AmountFen string `json:"amountFen"`
}
type record struct {
	ID, Sender, Session, Receiver, MessageID, Seq, Total, Remaining, Refunded int64
	SessionType, Kind, Count, RemainingCount, Status                          int
	Wrapper                                                                   string
	Created, Expires                                                          time.Time
}

const recordColumns = `SELECT r.red_packet_id,r.sender_id,r.session_id,r.session_type,r.red_packet_type,r.total_amount,r.total_count,r.status,r.red_packet_wrapper_text,r.created_time,
 p.receiver_id,p.message_id,p.expires_at,p.remaining_amount,p.remaining_count,p.refunded_amount,i.seq
 FROM red_packet r JOIN packet_state p ON p.packet_id=r.red_packet_id JOIN message_index i ON i.message_id=p.message_id WHERE r.red_packet_id=?`

func load(ctx context.Context, exec storage.Executor, id int64, lock bool) (record, error) {
	var r record
	query := recordColumns
	if lock {
		query += " FOR UPDATE"
	}
	err := exec.QueryRowContext(ctx, query, id).Scan(&r.ID, &r.Sender, &r.Session, &r.SessionType, &r.Kind, &r.Total, &r.Count, &r.Status, &r.Wrapper, &r.Created, &r.Receiver, &r.MessageID, &r.Expires, &r.Remaining, &r.RemainingCount, &r.Refunded, &r.Seq)
	if err == sql.ErrNoRows {
		return record{}, NotFound
	}
	return r, err
}
func dbNow(ctx context.Context, tx *sql.Tx) (time.Time, error) {
	var now time.Time
	err := tx.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6)").Scan(&now)
	return now, err
}
func checkIdentity(ctx context.Context, tx *sql.Tx, actor int64) error {
	if id, err := account.Current(ctx); err == nil {
		if id.UserID != actor {
			return account.Forbidden
		}
		return account.CheckIdentityIn(ctx, tx, id, true)
	}
	return nil
}
func result(r record, duplicate bool) SendResult {
	return SendResult{strconv.FormatInt(r.ID, 10), strconv.FormatInt(r.MessageID, 10), strconv.FormatInt(r.Seq, 10), true, duplicate}
}

func (s *Service) canView(ctx context.Context, exec storage.Executor, actor int64, r record) error {
	if actor == r.Sender {
		return nil
	}
	joined, _, err := s.Messages.CanRead(ctx, exec, actor, r.Session)
	if err != nil {
		return err
	}
	if r.Seq < joined {
		return account.Forbidden
	}
	var count int
	if err := exec.QueryRowContext(ctx, "SELECT COUNT(*) FROM packet_eligible WHERE packet_id=? AND user_id=?", r.ID, actor).Scan(&count); err != nil {
		return err
	}
	if count != 1 {
		return account.Forbidden
	}
	return nil
}
