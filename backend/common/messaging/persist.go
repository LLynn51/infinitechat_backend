package messaging

import (
	"backend/common/account"
	"backend/common/events"
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"time"
)

// appendTx is internal: callers must hold participant/session locks and check
// permissions first. Message, sequence, index and outbox commit together.
func appendTx(ctx context.Context, tx *sql.Tx, actor int64, req Request, role *int64, fingerprint string, recipients []ID) (Message, error) {
	fail := func(err error) (Message, error) { return Message{}, err }
	if _, err := tx.ExecContext(ctx, "INSERT INTO session_sequence(session_id,last_seq) VALUES(?,0) ON DUPLICATE KEY UPDATE session_id=VALUES(session_id)", req.SessionID); err != nil {
		return fail(err)
	}
	var seq int64
	if err := tx.QueryRowContext(ctx, "SELECT last_seq FROM session_sequence WHERE session_id=? FOR UPDATE", req.SessionID).Scan(&seq); err != nil {
		return fail(err)
	}
	seq++
	messageID, err := account.NewID()
	if err != nil {
		return fail(err)
	}
	m := Message{MessageID: ID(messageID), SessionID: req.SessionID, Seq: ID(seq), SenderID: ID(actor), ReceiverID: req.ReceiverID, SessionType: req.SessionType, Type: req.Type, ClientMessageID: req.ClientMessageID, Body: req.Body, CreatedTime: time.Now().UTC().Truncate(time.Microsecond), Role: role}
	if err := tx.QueryRowContext(ctx, "SELECT nickname,COALESCE(avatar,'') FROM user WHERE user_id=?", actor).Scan(&m.Nickname, &m.Avatar); err != nil {
		return fail(err)
	}
	var reply any
	if req.Body.ReplyID > 0 {
		reply = int64(req.Body.ReplyID)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO message(message_id,sender_id,session_id,type,content,reply_id,session_type,created_time,updated_time) VALUES(?,?,?,?,?,?,?,?,?)", messageID, actor, req.SessionID, req.Type, req.Body.Content, reply, req.SessionType, m.CreatedTime, m.CreatedTime); err != nil {
		return fail(err)
	}
	body, err := json.Marshal(m)
	if err != nil {
		return fail(err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO message_index(message_id,session_id,seq,sender_id,client_message_id,fingerprint,body,created_at) VALUES(?,?,?,?,?,?,?,?)", messageID, req.SessionID, seq, actor, req.ClientMessageID, fingerprint, body, m.CreatedTime); err != nil {
		return fail(err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE session_sequence SET last_seq=? WHERE session_id=?", seq, req.SessionID); err != nil {
		return fail(err)
	}
	_, err = events.Record(ctx, tx, MessageTopic, strconv.FormatInt(int64(req.SessionID), 10), Event{m, recipients})
	return m, err
}

// WelcomeTx sends the configured system bot greeting once in the registering
// user's transaction. It cannot send as an arbitrary user or external actor.
func WelcomeTx(ctx context.Context, tx *sql.Tx, userID, botID, sid int64) error {
	var greeting string
	if err := tx.QueryRowContext(ctx, "SELECT greeting FROM system_bot WHERE user_id=? AND enabled=1", botID).Scan(&greeting); err != nil {
		return err
	}
	key := "welcome:" + strconv.FormatInt(userID, 10)
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM message_index WHERE sender_id=? AND client_message_id=?", botID, key).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		return nil
	}
	to := ID(userID)
	_, err := appendTx(ctx, tx, botID, Request{SessionID: ID(sid), ReceiverID: &to, ClientMessageID: key, Body: Body{Content: greeting}}, nil, "system", []ID{ID(userID), ID(botID)})
	return err
}

// RedPacketTx is called only after packet permissions, debit, allocation and
// packet metadata have been written in the same transaction. It cannot be
// reached through the normal WS Send method, which rejects forged packet types.
func RedPacketTx(ctx context.Context, tx *sql.Tx, actor int64, req Request, packetID int64, role *int64, recipients []ID) (Message, error) {
	var sender, sid int64
	var sessionType int
	var wrapper string
	err := tx.QueryRowContext(ctx, "SELECT sender_id,session_id,session_type,red_packet_wrapper_text FROM red_packet WHERE red_packet_id=?", packetID).Scan(&sender, &sid, &sessionType, &wrapper)
	if err != nil {
		return Message{}, err
	}
	if sender != actor || sid != int64(req.SessionID) || sessionType != req.SessionType || !clientIDPattern.MatchString(req.ClientMessageID) {
		return Message{}, account.Invalid
	}
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM message_index WHERE sender_id=? AND client_message_id=?", actor, req.ClientMessageID).Scan(&exists); err != nil {
		return Message{}, err
	}
	if exists != 0 {
		return Message{}, DuplicateConflict
	}
	req.Type = 3
	req.SenderID = ID(actor)
	req.Body = Body{RedPacketID: strconv.FormatInt(packetID, 10), RedPacketWrapperText: wrapper}
	return appendTx(ctx, tx, actor, req, role, "packet", recipients)
}
