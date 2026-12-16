package packet

import (
	"backend/common/account"
	"backend/common/wallet"
	"context"
	"database/sql"
	"strconv"
	"time"
)

type Basic struct {
	PacketID           string `json:"redPacketId"`
	Kind               int    `json:"redPacketType"`
	TotalAmount        string `json:"totalAmount"`
	TotalAmountFen     string `json:"totalAmountFen"`
	TotalCount         int    `json:"totalCount"`
	ReceivedCount      int    `json:"receivedCount"`
	ReceivedAmount     string `json:"receivedAmount"`
	ReceivedAmountFen  string `json:"receivedAmountFen"`
	RemainingAmountFen string `json:"remainingAmountFen"`
	RefundedAmountFen  string `json:"refundedAmountFen"`
	Status             int    `json:"status"`
	CreatedTime        string `json:"createdTime"`
	ExpiresAt          string `json:"expiresAt"`
}
type ReceiveRecord struct {
	ReceiverID string `json:"receiverId"`
	Nickname   string `json:"receiverNickname"`
	Avatar     string `json:"receiverAvatar"`
	Amount     string `json:"amount"`
	AmountFen  string `json:"amountFen"`
	ReceivedAt string `json:"receivedAt"`
}
type Detail struct {
	Basic
	SenderID       string          `json:"senderId"`
	SenderNickname string          `json:"senderNickname"`
	SenderAvatar   string          `json:"senderAvatar"`
	SessionID      string          `json:"sessionId"`
	SessionType    int             `json:"sessionType"`
	Wrapper        string          `json:"redPacketWrapperText"`
	ReceiveRecords []ReceiveRecord `json:"receiveRecords"`
	PageNum        int             `json:"pageNum"`
	PageSize       int             `json:"pageSize"`
	HasNext        bool            `json:"hasNext"`
}

func (s *Service) Detail(ctx context.Context, actor, id int64, page, size int) (Detail, error) {
	if actor <= 0 || id <= 0 || page < 1 || page > 1000000 || size < 1 || size > 100 {
		return Detail{}, account.Invalid
	}
	if identity, err := account.Current(ctx); err == nil && identity.UserID != actor {
		return Detail{}, account.Forbidden
	}
	if err := s.Expire(ctx, id); err != nil {
		return Detail{}, err
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return Detail{}, err
	}
	defer tx.Rollback()
	r, err := load(ctx, tx, id, false)
	if err != nil {
		return Detail{}, err
	}
	if err := s.canView(ctx, tx, actor, r); err != nil {
		return Detail{}, err
	}
	var received int64
	var receivedCount int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(SUM(amount),0) FROM red_packet_receive WHERE red_packet_id=?", id).Scan(&receivedCount, &received); err != nil {
		return Detail{}, err
	}
	out := Detail{Basic: Basic{PacketID: strconv.FormatInt(id, 10), Kind: r.Kind, TotalAmount: wallet.Format(r.Total), TotalAmountFen: strconv.FormatInt(r.Total, 10), TotalCount: r.Count, ReceivedCount: receivedCount, ReceivedAmount: wallet.Format(received), ReceivedAmountFen: strconv.FormatInt(received, 10), RemainingAmountFen: strconv.FormatInt(r.Remaining, 10), RefundedAmountFen: strconv.FormatInt(r.Refunded, 10), Status: r.Status, CreatedTime: r.Created.UTC().Format(time.RFC3339Nano), ExpiresAt: r.Expires.UTC().Format(time.RFC3339Nano)}, SenderID: strconv.FormatInt(r.Sender, 10), SessionID: strconv.FormatInt(r.Session, 10), SessionType: r.SessionType, Wrapper: r.Wrapper, ReceiveRecords: []ReceiveRecord{}, PageNum: page, PageSize: size, HasNext: page*size < receivedCount}
	if err := tx.QueryRowContext(ctx, "SELECT nickname,COALESCE(avatar,'') FROM user WHERE user_id=?", r.Sender).Scan(&out.SenderNickname, &out.SenderAvatar); err != nil {
		return Detail{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT rr.receiver_id,u.nickname,COALESCE(u.avatar,''),rr.amount,rr.received_at FROM red_packet_receive rr JOIN user u ON u.user_id=rr.receiver_id WHERE rr.red_packet_id=? ORDER BY rr.received_at,rr.red_packet_receive_id LIMIT ? OFFSET ?`, id, size, (page-1)*size)
	if err != nil {
		return Detail{}, err
	}
	for rows.Next() {
		var e ReceiveRecord
		var user, amount int64
		var at time.Time
		if err := rows.Scan(&user, &e.Nickname, &e.Avatar, &amount, &at); err != nil {
			rows.Close()
			return Detail{}, err
		}
		e.ReceiverID = strconv.FormatInt(user, 10)
		e.Amount = wallet.Format(amount)
		e.AmountFen = strconv.FormatInt(amount, 10)
		e.ReceivedAt = at.UTC().Format(time.RFC3339Nano)
		out.ReceiveRecords = append(out.ReceiveRecords, e)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return Detail{}, err
	}
	if err := tx.Commit(); err != nil {
		return Detail{}, err
	}
	return out, nil
}
func (s *Service) Basic(ctx context.Context, actor, id int64) (Basic, error) {
	out, err := s.Detail(ctx, actor, id, 1, 1)
	return out.Basic, err
}
