// Package events records events in the same transaction as their domain change.
// The outbox worker may publish more than once; event IDs are consumer dedupe keys.
package events

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"time"

	"backend/common/account"
)

const NotificationTopic = "system-notification-topic"

type Notification struct {
	ID         int64           `json:"notificationId,string"`
	MessageID  string          `json:"messageId"`
	ReceiverID int64           `json:"receiverId,string"`
	Type       int             `json:"type"`
	Content    json.RawMessage `json:"content"`
	CreatedAt  time.Time       `json:"createdTime"`
}

func Record(ctx context.Context, tx *sql.Tx, topic, key string, payload any) (int64, error) {
	id, err := account.NewID()
	if err != nil {
		return 0, err
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO event_outbox(event_id,aggregate_key,topic,payload) VALUES(?,?,?,?)", id, key, topic, data)
	return id, err
}
func Notify(ctx context.Context, tx *sql.Tx, receiver int64, kind int, content any) error {
	id, err := account.NewID()
	if err != nil {
		return err
	}
	body, err := json.Marshal(content)
	if err != nil {
		return err
	}
	notification := Notification{ID: id, MessageID: strconv.FormatInt(id, 10), ReceiverID: receiver, Type: kind, Content: body, CreatedAt: time.Now().UTC()}
	data, err := json.Marshal(notification)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO system_notification(id,message_id,receiver_id,type,content) VALUES(?,?,?,?,?)", id, notification.MessageID, receiver, kind, data); err != nil {
		return err
	}
	_, err = Record(ctx, tx, NotificationTopic, strconv.FormatInt(receiver, 10), notification)
	return err
}
