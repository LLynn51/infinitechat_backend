package packet

import (
	"backend/common/account"
	"backend/common/messaging"
	"backend/common/social"
	"backend/common/storage"
	"backend/common/wallet"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var clientPattern = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,64}$`)

func (s *Service) Send(ctx context.Context, actor int64, req SendRequest) (SendResult, error) {
	if actor <= 0 || (req.SenderID != 0 && req.SenderID != actor) {
		return SendResult{}, account.Forbidden
	}
	if req.SessionID <= 0 || req.SessionType < 0 || req.SessionType > 1 || !clientPattern.MatchString(req.ClientMessageID) || !utf8.ValidString(req.Wrapper) || utf8.RuneCountInString(req.Wrapper) > 50 {
		return SendResult{}, account.Invalid
	}
	if (req.SessionType == 0 && (req.ReceiverID <= 0 || req.ReceiverID == actor || req.Count != 1)) || (req.SessionType == 1 && req.ReceiverID != 0) {
		return SendResult{}, account.Invalid
	}
	amount, err := ParseAmount(req.TotalAmount)
	if err != nil {
		return SendResult{}, err
	}
	shares, err := Allocate(amount, req.Count, req.Kind)
	if err != nil {
		return SendResult{}, err
	}
	ttl := s.TTL
	if ttl == 0 {
		ttl = 24 * time.Hour
	}
	if ttl < time.Millisecond || ttl > 24*time.Hour {
		return SendResult{}, account.Invalid
	}
	req.SenderID = actor
	req.TotalAmount = wallet.Format(amount)
	req.Wrapper = strings.TrimSpace(req.Wrapper)
	if req.Wrapper == "" {
		req.Wrapper = "恭喜发财，大吉大利"
	}
	encoded, err := json.Marshal(req)
	if err != nil {
		return SendResult{}, err
	}
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(encoded))
	var out SendResult
	err = storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		users := []int64{actor}
		if req.SessionType == 0 {
			users = append(users, req.ReceiverID)
		}
		if err := social.LockUsers(ctx, tx, users...); err != nil {
			return err
		}
		if err := checkIdentity(ctx, tx, actor); err != nil {
			return err
		}
		recipients := []messaging.ID{messaging.ID(actor)}
		var role *int64
		if req.SessionType == 0 {
			if err := s.Social.ValidateDirect(ctx, tx, actor, req.ReceiverID, req.SessionID); err != nil {
				return err
			}
			recipients = append(recipients, messaging.ID(req.ReceiverID))
		} else {
			r, ids, err := s.Social.GroupSendRecipients(ctx, tx, actor, req.SessionID)
			if err != nil {
				return err
			}
			role = &r
			recipients = []messaging.ID{}
			for _, id := range ids {
				recipients = append(recipients, messaging.ID(id))
			}
		}
		var oldID int64
		var oldHash string
		err := tx.QueryRowContext(ctx, "SELECT packet_id,fingerprint FROM packet_request WHERE sender_id=? AND client_id=?", actor, req.ClientMessageID).Scan(&oldID, &oldHash)
		if err == nil {
			if oldHash != fingerprint {
				return RequestConflict
			}
			r, err := load(ctx, tx, oldID, false)
			if err != nil {
				return err
			}
			out = result(r, true)
			return nil
		}
		if err != sql.ErrNoRows {
			return err
		}
		id, err := account.NewID()
		if err != nil {
			return err
		}
		now, err := dbNow(ctx, tx)
		if err != nil {
			return err
		}
		if err := wallet.ApplyTx(ctx, tx, actor, -amount, wallet.Send, id, "packet:send:"+strconv.FormatInt(id, 10)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO red_packet(red_packet_id,sender_id,session_id,session_type,red_packet_wrapper_text,red_packet_type,total_amount,total_count,status,created_time,updated_time) VALUES(?,?,?,?,?,?,?,?,0,?,?)", id, actor, req.SessionID, req.SessionType, req.Wrapper, req.Kind, amount, req.Count, now, now); err != nil {
			return err
		}
		for i, share := range shares {
			if _, err := tx.ExecContext(ctx, "INSERT INTO packet_share(packet_id,ordinal,amount) VALUES(?,?,?)", id, i, share); err != nil {
				return err
			}
		}
		for _, user := range recipients {
			if req.SessionType == 0 && int64(user) == actor {
				continue
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO packet_eligible(packet_id,user_id) VALUES(?,?)", id, user); err != nil {
				return err
			}
		}
		msgReq := messaging.Request{SessionID: messaging.ID(req.SessionID), SessionType: req.SessionType, ClientMessageID: req.ClientMessageID}
		if req.SessionType == 0 {
			receiver := messaging.ID(req.ReceiverID)
			msgReq.ReceiverID = &receiver
		}
		message, err := messaging.RedPacketTx(ctx, tx, actor, msgReq, id, role, recipients)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO packet_state(packet_id,receiver_id,message_id,expires_at,remaining_amount,remaining_count) VALUES(?,?,?,?,?,?)", id, req.ReceiverID, message.MessageID, now.Add(ttl), amount, req.Count); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO packet_request(sender_id,client_id,packet_id,fingerprint) VALUES(?,?,?,?)", actor, req.ClientMessageID, id, fingerprint); err != nil {
			return err
		}
		out = SendResult{strconv.FormatInt(id, 10), strconv.FormatInt(int64(message.MessageID), 10), strconv.FormatInt(int64(message.Seq), 10), true, false}
		return nil
	})
	return out, err
}
