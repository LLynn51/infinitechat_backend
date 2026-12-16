// Package wallet serializes integer-fen balances and their idempotent journal.
package wallet

import (
	"backend/common/account"
	"backend/common/model/dto"
	"context"
	"database/sql"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"time"
)

const (
	Send         = 0
	Receive      = 1
	Refund       = 2
	Registration = 3
)

var Insufficient = &account.Error{Status: 409, Message: "余额不足"}
var OperationConflict = &account.Error{Status: 409, Message: "重复资金操作的参数不一致"}
var operationPattern = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)

type Service struct{ DB *sql.DB }
type Balance struct {
	BalanceFen string `json:"balanceFen"`
	Balance    string `json:"balance"`
}
type Entry struct {
	ID          string `json:"balanceLogId"`
	AmountFen   string `json:"amountFen"`
	Amount      string `json:"amount"`
	Type        int    `json:"type"`
	RelatedID   string `json:"relatedId"`
	CreatedTime string `json:"createdTime"`
}

func Format(fen int64) string {
	negative := fen < 0
	var magnitude uint64
	if negative {
		magnitude = uint64(-(fen + 1)) + 1
	} else {
		magnitude = uint64(fen)
	}
	value := fmt.Sprintf("%d.%02d", magnitude/100, magnitude%100)
	if negative {
		return "-" + value
	}
	return value
}

// ApplyTx never publishes externally and never commits independently of the
// packet/account transaction. Every successful mutation has exactly one log.
func ApplyTx(ctx context.Context, tx *sql.Tx, userID, amount int64, kind int, relatedID int64, key string) error {
	if userID <= 0 || amount == 0 || amount == math.MinInt64 || kind < Send || kind > Registration || relatedID <= 0 || !operationPattern.MatchString(key) {
		return account.Invalid
	}
	if (kind == Send) != (amount < 0) {
		return account.Invalid
	}
	var balance int64
	if err := tx.QueryRowContext(ctx, "SELECT balance FROM user_balance WHERE user_id=? FOR UPDATE", userID).Scan(&balance); err != nil {
		return err
	}
	if balance < 0 {
		return account.Invalid
	}
	var oldAmount, oldRelated int64
	var oldKind int
	err := tx.QueryRowContext(ctx, "SELECT amount,type,related_id FROM wallet_operation WHERE operation_key=? AND user_id=?", key, userID).Scan(&oldAmount, &oldKind, &oldRelated)
	if err == nil {
		if oldAmount != amount || oldKind != kind || oldRelated != relatedID {
			return OperationConflict
		}
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	if amount < 0 && balance < -amount {
		return Insufficient
	}
	if amount > 0 && balance > math.MaxInt64-amount {
		return account.Invalid
	}
	next := balance + amount
	logID, err := account.NewID()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE user_balance SET balance=? WHERE user_id=?", next, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO balance_log(balance_log_id,user_id,amount,type,related_id) VALUES(?,?,?,?,?)", logID, userID, amount, kind, relatedID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO wallet_operation(operation_key,user_id,amount,type,related_id,balance_log_id) VALUES(?,?,?,?,?,?)", key, userID, amount, kind, relatedID, logID)
	return err
}
func InitializeTx(ctx context.Context, tx *sql.Tx, userID, amount int64) error {
	if amount < 0 {
		return account.Invalid
	}
	if amount == 0 {
		return nil
	}
	return ApplyTx(ctx, tx, userID, amount, Registration, userID, "registration:"+strconv.FormatInt(userID, 10))
}
func (s *Service) Balance(ctx context.Context, userID int64) (Balance, error) {
	if userID <= 0 {
		return Balance{}, account.Invalid
	}
	var amount int64
	err := s.DB.QueryRowContext(ctx, "SELECT balance FROM user_balance WHERE user_id=?", userID).Scan(&amount)
	if err != nil {
		return Balance{}, err
	}
	return Balance{strconv.FormatInt(amount, 10), Format(amount)}, nil
}
func (s *Service) Entries(ctx context.Context, userID int64, page, size int) (*dto.PageResponse[Entry], error) {
	if userID <= 0 || page < 1 || page > 1000000 || size < 1 || size > 100 {
		return nil, account.Invalid
	}
	var total int64
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM balance_log WHERE user_id=?", userID).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT balance_log_id,amount,type,COALESCE(related_id,0),created_time FROM balance_log WHERE user_id=? ORDER BY created_time DESC,balance_log_id DESC LIMIT ? OFFSET ?", userID, size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Entry{}
	for rows.Next() {
		var e Entry
		var id, amount, related int64
		var created time.Time
		if err := rows.Scan(&id, &amount, &e.Type, &related, &created); err != nil {
			return nil, err
		}
		e.ID = strconv.FormatInt(id, 10)
		e.AmountFen = strconv.FormatInt(amount, 10)
		e.Amount = Format(amount)
		e.RelatedID = strconv.FormatInt(related, 10)
		e.CreatedTime = created.UTC().Format(time.RFC3339Nano)
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return dto.NewPageResponse(list, total, page, size), nil
}
