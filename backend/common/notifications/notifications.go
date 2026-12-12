package notifications

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"backend/common/account"
	"backend/common/model/dto"
	"backend/common/storage"
)

type Service struct{ DB *sql.DB }
type Notification struct {
	ID          int64           `json:"id,string"`
	MessageID   string          `json:"messageId"`
	Type        int             `json:"type"`
	Content     json.RawMessage `json:"content"`
	IsRead      bool            `json:"isRead"`
	CreatedTime time.Time       `json:"createdTime"`
}

func (s *Service) Unread(ctx context.Context, actor int64, page, size int) (*dto.PageResponse[Notification], error) {
	if actor <= 0 || page < 1 || page > 1000000 || size < 1 || size > 100 {
		return nil, account.Invalid
	}
	total, err := s.Count(ctx, actor)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT id,message_id,type,content,is_read,created_time FROM system_notification WHERE receiver_id=? AND is_read=0 ORDER BY created_time DESC,id DESC LIMIT ? OFFSET ?", actor, size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Notification{}
	for rows.Next() {
		var item Notification
		var content []byte
		if err := rows.Scan(&item.ID, &item.MessageID, &item.Type, &content, &item.IsRead, &item.CreatedTime); err != nil {
			return nil, err
		}
		item.Content = append(json.RawMessage(nil), content...)
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return dto.NewPageResponse(list, total, page, size), nil
}
func (s *Service) Count(ctx context.Context, actor int64) (int64, error) {
	if actor <= 0 {
		return 0, account.Invalid
	}
	var total int64
	err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM system_notification WHERE receiver_id=? AND is_read=0", actor).Scan(&total)
	return total, err
}
func (s *Service) Mark(ctx context.Context, actor int64, ids []int64) (int64, error) {
	if actor <= 0 || len(ids) < 1 || len(ids) > 1000 {
		return 0, account.Invalid
	}
	seen := map[int64]bool{}
	args := []any{actor}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return 0, account.Invalid
		}
		seen[id] = true
		args = append(args, id)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	var changed int64
	err := storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		var owned int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM system_notification WHERE receiver_id=? AND id IN ("+placeholders+")", args...).Scan(&owned); err != nil {
			return err
		}
		if owned != len(ids) {
			return account.Forbidden
		}
		result, err := tx.ExecContext(ctx, "UPDATE system_notification SET is_read=1 WHERE receiver_id=? AND id IN ("+placeholders+") AND is_read=0", args...)
		if err != nil {
			return err
		}
		changed, err = result.RowsAffected()
		return err
	})
	return changed, err
}
func (s *Service) MarkAll(ctx context.Context, actor int64) (int64, error) {
	if actor <= 0 {
		return 0, account.Invalid
	}
	result, err := s.DB.ExecContext(ctx, "UPDATE system_notification SET is_read=1 WHERE receiver_id=? AND is_read=0", actor)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
