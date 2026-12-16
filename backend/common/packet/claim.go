package packet

import (
	"backend/common/account"
	"backend/common/events"
	"backend/common/social"
	"backend/common/storage"
	"backend/common/wallet"
	"context"
	"database/sql"
	"strconv"
)

func (s *Service) Claim(ctx context.Context, actor, id int64) (ClaimResult, error) {
	if actor <= 0 || id <= 0 {
		return ClaimResult{}, account.Invalid
	}
	initial, err := load(ctx, s.DB, id, false)
	if err != nil {
		return ClaimResult{}, err
	}
	var out ClaimResult
	err = storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		if err := social.LockUsers(ctx, tx, actor, initial.Sender); err != nil {
			return err
		}
		if err := checkIdentity(ctx, tx, actor); err != nil {
			return err
		}
		if initial.SessionType == 0 {
			if actor != initial.Receiver {
				return account.Forbidden
			}
			if err := s.Social.ValidateDirect(ctx, tx, initial.Sender, actor, initial.Session); err != nil {
				return err
			}
		} else {
			if _, _, err := s.Social.GroupSendRecipients(ctx, tx, actor, initial.Session); err != nil {
				return err
			}
		}
		r, err := load(ctx, tx, id, true)
		if err != nil {
			return err
		}
		var eligible int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM packet_eligible WHERE packet_id=? AND user_id=?", id, actor).Scan(&eligible); err != nil {
			return err
		}
		if eligible != 1 {
			return account.Forbidden
		}
		joined, _, err := s.Messages.CanRead(ctx, tx, actor, r.Session)
		if err != nil {
			return err
		}
		if joined > r.Seq {
			return account.Forbidden
		}
		if err := expireTx(ctx, tx, &r); err != nil {
			return err
		}
		var oldAmount int64
		err = tx.QueryRowContext(ctx, "SELECT amount FROM red_packet_receive WHERE red_packet_id=? AND receiver_id=?", id, actor).Scan(&oldAmount)
		if err == nil {
			out = ClaimResult{r.Status, "已经领取过该红包", true, true, wallet.Format(oldAmount), strconv.FormatInt(oldAmount, 10)}
			return nil
		}
		if err != sql.ErrNoRows {
			return err
		}
		if r.Status != Pending {
			message := "红包已被领完"
			if r.Status == Expired {
				message = "红包已过期"
			}
			out = ClaimResult{Status: r.Status, Message: message, Amount: "0.00", AmountFen: "0"}
			return nil
		}
		var ordinal int
		var amount int64
		if err := tx.QueryRowContext(ctx, "SELECT ordinal,amount FROM packet_share WHERE packet_id=? AND receiver_id IS NULL ORDER BY ordinal LIMIT 1 FOR UPDATE", id).Scan(&ordinal, &amount); err != nil {
			return err
		}
		if amount <= 0 || amount > r.Remaining || r.RemainingCount <= 0 {
			return account.Invalid
		}
		now, err := dbNow(ctx, tx)
		if err != nil {
			return err
		}
		if err := wallet.ApplyTx(ctx, tx, actor, amount, wallet.Receive, id, "packet:claim:"+strconv.FormatInt(id, 10)); err != nil {
			return err
		}
		receiveID, err := account.NewID()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO red_packet_receive(red_packet_receive_id,red_packet_id,receiver_id,amount,received_at,created_time,updated_time) VALUES(?,?,?,?,?,?,?)", receiveID, id, actor, amount, now, now, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE packet_share SET receiver_id=?,claimed_at=? WHERE packet_id=? AND ordinal=?", actor, now, id, ordinal); err != nil {
			return err
		}
		r.Remaining -= amount
		r.RemainingCount--
		if r.RemainingCount == 0 {
			r.Status = Completed
			if r.Remaining != 0 {
				return account.Invalid
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE packet_state SET remaining_amount=?,remaining_count=? WHERE packet_id=?", r.Remaining, r.RemainingCount, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE red_packet SET status=?,updated_time=? WHERE red_packet_id=?", r.Status, now, id); err != nil {
			return err
		}
		payload := struct {
			PacketID   string `json:"redPacketId"`
			ReceiverID string `json:"receiverId"`
			AmountFen  string `json:"amountFen"`
			Status     int    `json:"status"`
		}{strconv.FormatInt(id, 10), strconv.FormatInt(actor, 10), strconv.FormatInt(amount, 10), r.Status}
		if err := events.Notify(ctx, tx, r.Sender, 110, payload); err != nil {
			return err
		}
		out = ClaimResult{r.Status, "领取成功", true, false, wallet.Format(amount), strconv.FormatInt(amount, 10)}
		return nil
	})
	return out, err
}

// expireTx is serialized with claims by participant locks plus the packet row.
// Refunds credit disabled/closed accounts too: their remaining funds cannot be
// abandoned just because the sender can no longer authenticate.
func expireTx(ctx context.Context, tx *sql.Tx, r *record) error {
	if r.Status != Pending {
		return nil
	}
	now, err := dbNow(ctx, tx)
	if err != nil {
		return err
	}
	if now.Before(r.Expires) {
		return nil
	}
	if r.Remaining <= 0 || r.RemainingCount <= 0 {
		return account.Invalid
	}
	amount := r.Remaining
	if err := wallet.ApplyTx(ctx, tx, r.Sender, amount, wallet.Refund, r.ID, "packet:refund:"+strconv.FormatInt(r.ID, 10)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE packet_state SET remaining_amount=0,remaining_count=0,refunded_amount=? WHERE packet_id=?", amount, r.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE red_packet SET status=2,updated_time=? WHERE red_packet_id=?", now, r.ID); err != nil {
		return err
	}
	if err := events.Notify(ctx, tx, r.Sender, 111, struct {
		PacketID  string `json:"redPacketId"`
		AmountFen string `json:"amountFen"`
	}{strconv.FormatInt(r.ID, 10), strconv.FormatInt(amount, 10)}); err != nil {
		return err
	}
	r.Refunded = amount
	r.Remaining = 0
	r.RemainingCount = 0
	r.Status = Expired
	return nil
}

func (s *Service) Expire(ctx context.Context, id int64) error {
	initial, err := load(ctx, s.DB, id, false)
	if err != nil {
		return err
	}
	return storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		var sender int64
		if err := tx.QueryRowContext(ctx, "SELECT user_id FROM user WHERE user_id=? FOR UPDATE", initial.Sender).Scan(&sender); err != nil {
			return err
		}
		r, err := load(ctx, tx, id, true)
		if err != nil {
			return err
		}
		return expireTx(ctx, tx, &r)
	})
}
