package events

import (
	"backend/common/account"
	"bytes"
	"encoding/json"
	"errors"
	"time"
)

const MessageTopic = "message-topic"

var Malformed = errors.New("invalid event schema")

type Envelope struct {
	EventID   string          `json:"eventId"`
	Topic     string          `json:"topic"`
	Key       string          `json:"key"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"createdAt"`
}

func positive(value string) bool { id, err := account.ParseUserID(value); return err == nil && id > 0 }
func (e Envelope) Validate() error {
	if !positive(e.EventID) || !positive(e.Key) || len(e.Payload) == 0 || len(e.Payload) > 128<<10 || e.CreatedAt.IsZero() {
		return Malformed
	}
	switch e.Topic {
	case MessageTopic:
		var p struct {
			Message struct {
				SessionID string `json:"sessionId"`
				ID        string `json:"messageId"`
				Seq       string `json:"seq"`
				Sender    string `json:"senderId"`
			} `json:"message"`
			Recipients []string `json:"recipientIds"`
		}
		if err := json.Unmarshal(e.Payload, &p); err != nil || p.Message.SessionID != e.Key || !positive(p.Message.ID) || !positive(p.Message.Seq) || !positive(p.Message.Sender) || len(p.Recipients) < 1 || len(p.Recipients) > 200 {
			return Malformed
		}
		seen := map[string]bool{}
		for _, id := range p.Recipients {
			if !positive(id) || seen[id] {
				return Malformed
			}
			seen[id] = true
		}
	case NotificationTopic:
		var p Notification
		if err := json.Unmarshal(e.Payload, &p); err != nil || p.ID <= 0 || !positive(p.MessageID) || p.ReceiverID <= 0 || p.Type <= 0 {
			return Malformed
		}
		var key string
		data, err := json.Marshal(p.ReceiverID)
		if err != nil {
			return Malformed
		}
		key = string(data)
		if key != e.Key {
			return Malformed
		}
	default:
		return Malformed
	}
	return nil
}

// CanonicalJSON preserves numbers as decimal tokens, including large IDs if
// an operator inspects a foreign payload. It never routes numbers via float64.
func CanonicalJSON(data []byte) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
