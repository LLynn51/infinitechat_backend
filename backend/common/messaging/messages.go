// Package messaging owns durable messages and per-conversation sequence cursors.
package messaging

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"backend/common/account"
	"backend/common/events"
	"backend/common/social"
	"backend/common/storage"
)

const MessageTopic = "message-topic"

var DuplicateConflict = &account.Error{Status: 409, Message: "同一 clientMessageId 不能用于不同消息"}
var clientIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,64}$`)

type ID int64

func (id ID) MarshalJSON() ([]byte, error) { return json.Marshal(strconv.FormatInt(int64(id), 10)) }
func (id *ID) UnmarshalJSON(data []byte) error {
	value := string(data)
	if len(value) > 0 && value[0] == '"' {
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 0 {
		return account.Invalid
	}
	*id = ID(n)
	return nil
}

type Body struct {
	Content              string `json:"content"`
	ReplyID              ID     `json:"replyId,omitempty"`
	RedPacketID          string `json:"redPacketId,omitempty"`
	RedPacketWrapperText string `json:"redPacketWrapperText,omitempty"`
}
type Request struct {
	SessionID       ID     `json:"sessionId"`
	SenderID        ID     `json:"senderId,omitempty"`
	ReceiverID      *ID    `json:"receiverId,omitempty"`
	SessionType     int    `json:"sessionType"`
	Type            int    `json:"type"`
	ClientMessageID string `json:"clientMessageId"`
	Body            Body   `json:"body"`
}
type Message struct {
	MessageID       ID        `json:"messageId"`
	SessionID       ID        `json:"sessionId"`
	Seq             ID        `json:"seq"`
	SenderID        ID        `json:"senderId"`
	ReceiverID      *ID       `json:"receiverId,omitempty"`
	SessionType     int       `json:"sessionType"`
	Type            int       `json:"type"`
	ClientMessageID string    `json:"clientMessageId"`
	Body            Body      `json:"body"`
	Nickname        string    `json:"nickname"`
	Avatar          string    `json:"avatar"`
	Role            *int64    `json:"role,omitempty"`
	CreatedTime     time.Time `json:"createdTime"`
}
type Event struct {
	Message    Message `json:"message"`
	Recipients []ID    `json:"recipientIds"`
}
type Result struct {
	Message    Message
	Recipients []ID
	Duplicate  bool
}
type Service struct {
	DB     *sql.DB
	Social *social.Service
}

func (s *Service) Send(ctx context.Context, actor int64, req Request) (Result, error) {
	if actor <= 0 || req.SessionID <= 0 || (req.SenderID != 0 && int64(req.SenderID) != actor) {
		return Result{}, account.Forbidden
	}
	if (req.SessionType != 0 && req.SessionType != 1) || !clientIDPattern.MatchString(req.ClientMessageID) {
		return Result{}, account.Invalid
	}
	if (req.SessionType == 0 && (req.ReceiverID == nil || *req.ReceiverID <= 0 || int64(*req.ReceiverID) == actor)) || (req.SessionType == 1 && req.ReceiverID != nil) {
		return Result{}, account.Invalid
	}
	if req.Type < 0 || req.Type > 2 || req.Body.RedPacketID != "" || req.Body.RedPacketWrapperText != "" || len(req.Body.Content) > 16384 || !utf8.ValidString(req.Body.Content) || strings.TrimSpace(req.Body.Content) == "" {
		return Result{}, account.Invalid
	}
	if req.Type == 1 {
		u, err := url.Parse(req.Body.Content)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return Result{}, account.Invalid
		}
	}
	if req.Type == 2 && utf8.RuneCountInString(req.Body.Content) > 64 {
		return Result{}, account.Invalid
	}
	req.SenderID = ID(actor)
	canonical, err := json.Marshal(req)
	if err != nil {
		return Result{}, err
	}
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(canonical))
	var result Result
	err = storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		var receiver int64
		users := []int64{actor}
		if req.ReceiverID != nil {
			receiver = int64(*req.ReceiverID)
			users = append(users, receiver)
		}
		if err := social.LockUsers(ctx, tx, users...); err != nil {
			return err
		}
		if identity, err := account.Current(ctx); err == nil {
			if identity.UserID != actor {
				return account.Forbidden
			}
			if err := account.CheckIdentityIn(ctx, tx, identity, true); err != nil {
				return err
			}
		}
		recipients := []ID{ID(actor), ID(receiver)}
		var groupRole *int64
		if req.SessionType == 0 {
			if err := s.Social.ValidateDirect(ctx, tx, actor, receiver, int64(req.SessionID)); err != nil {
				return err
			}
		} else {
			role, ids, err := s.Social.GroupSendRecipients(ctx, tx, actor, int64(req.SessionID))
			if err != nil {
				return err
			}
			groupRole = &role
			recipients = []ID{}
			for _, id := range ids {
				recipients = append(recipients, ID(id))
			}
		}
		var storedFingerprint, storedBody string
		err := tx.QueryRowContext(ctx, "SELECT fingerprint,body FROM message_index WHERE sender_id=? AND client_message_id=?", actor, req.ClientMessageID).Scan(&storedFingerprint, &storedBody)
		if err == nil {
			if storedFingerprint != fingerprint {
				return DuplicateConflict
			}
			if err := json.Unmarshal([]byte(storedBody), &result.Message); err != nil {
				return err
			}
			result.Duplicate = true
			result.Recipients = recipients
			return nil
		}
		if err != sql.ErrNoRows {
			return err
		}
		if req.Body.ReplyID > 0 {
			var sessionID, replySeq int64
			err := tx.QueryRowContext(ctx, "SELECT session_id,seq FROM message_index WHERE message_id=?", req.Body.ReplyID).Scan(&sessionID, &replySeq)
			if err == sql.ErrNoRows {
				return account.Invalid
			}
			if err != nil {
				return err
			}
			if sessionID != int64(req.SessionID) {
				return account.Invalid
			}
			joined, _, err := s.CanRead(ctx, tx, actor, sessionID)
			if err != nil {
				return err
			}
			if replySeq < joined {
				return account.Forbidden
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO session_sequence(session_id,last_seq) VALUES(?,0) ON DUPLICATE KEY UPDATE session_id=VALUES(session_id)", req.SessionID); err != nil {
			return err
		}
		var seq int64
		if err := tx.QueryRowContext(ctx, "SELECT last_seq FROM session_sequence WHERE session_id=? FOR UPDATE", req.SessionID).Scan(&seq); err != nil {
			return err
		}
		seq++
		messageID, err := account.NewID()
		if err != nil {
			return err
		}
		m := Message{MessageID: ID(messageID), SessionID: req.SessionID, Seq: ID(seq), SenderID: ID(actor), ReceiverID: req.ReceiverID, SessionType: req.SessionType, Type: req.Type, ClientMessageID: req.ClientMessageID, Body: req.Body, CreatedTime: time.Now().UTC().Truncate(time.Microsecond)}
		m.Role = groupRole
		if err := tx.QueryRowContext(ctx, "SELECT nickname,COALESCE(avatar,'') FROM user WHERE user_id=?", actor).Scan(&m.Nickname, &m.Avatar); err != nil {
			return err
		}
		var reply any
		if req.Body.ReplyID > 0 {
			reply = int64(req.Body.ReplyID)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO message(message_id,sender_id,session_id,type,content,reply_id,session_type,created_time,updated_time) VALUES(?,?,?,?,?,?,?,?,?)", messageID, actor, req.SessionID, req.Type, req.Body.Content, reply, req.SessionType, m.CreatedTime, m.CreatedTime); err != nil {
			return err
		}
		body, err := json.Marshal(m)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO message_index(message_id,session_id,seq,sender_id,client_message_id,fingerprint,body,created_at) VALUES(?,?,?,?,?,?,?,?)", messageID, req.SessionID, seq, actor, req.ClientMessageID, fingerprint, body, m.CreatedTime); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE session_sequence SET last_seq=? WHERE session_id=?", seq, req.SessionID); err != nil {
			return err
		}
		result = Result{Message: m, Recipients: recipients}
		_, err = events.Record(ctx, tx, MessageTopic, strconv.FormatInt(int64(req.SessionID), 10), Event{m, result.Recipients})
		return err
	})
	return result, err
}

func (s *Service) CanRead(ctx context.Context, executor storage.Executor, actor, sid int64) (int64, int64, error) {
	if actor <= 0 || sid <= 0 {
		return 0, 0, account.Invalid
	}
	var joined, read int64
	err := executor.QueryRowContext(ctx, `SELECT COALESCE(r.joined_seq,0),COALESCE(r.read_seq,0) FROM user_session us
		JOIN session s ON s.session_id=us.session_id JOIN user u ON u.user_id=us.user_id
		LEFT JOIN session_read_state r ON r.user_id=us.user_id AND r.session_id=us.session_id
		WHERE us.user_id=? AND us.session_id=? AND us.status=0 AND s.status=0 AND u.state=0 AND u.is_delete=0`, actor, sid).Scan(&joined, &read)
	if err == sql.ErrNoRows {
		return 0, 0, account.Forbidden
	}
	return joined, read, err
}

type Page struct {
	List       []Message `json:"list"`
	NextCursor ID        `json:"nextCursor"`
	HasMore    bool      `json:"hasMore"`
}

// History returns descending sequence order. After returns ascending replay
// order. Cursors are database sequences, so equal timestamps cannot skip rows.
func (s *Service) History(ctx context.Context, actor, sid, before int64, limit int) (Page, error) {
	return s.page(ctx, actor, sid, before, limit, false)
}
func (s *Service) After(ctx context.Context, actor, sid, after int64, limit int) (Page, error) {
	return s.page(ctx, actor, sid, after, limit, true)
}
func (s *Service) page(ctx context.Context, actor, sid, cursor int64, limit int, forward bool) (Page, error) {
	if cursor < -1 || limit < 1 || limit > 100 {
		return Page{}, account.Invalid
	}
	joined, read, err := s.CanRead(ctx, s.DB, actor, sid)
	if err != nil {
		return Page{}, err
	}
	comparison, order := "<", "DESC"
	if forward {
		comparison, order = ">", "ASC"
		if cursor < 0 {
			cursor = read
		}
	} else if cursor <= 0 {
		cursor = 9223372036854775807
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT body,seq FROM message_index WHERE session_id=? AND seq "+comparison+" ? AND seq>=? ORDER BY seq "+order+" LIMIT ?", sid, cursor, joined, limit+1)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	page := Page{List: []Message{}}
	for rows.Next() {
		var body string
		var seq ID
		if err := rows.Scan(&body, &seq); err != nil {
			return Page{}, err
		}
		if len(page.List) == limit {
			page.HasMore = true
			break
		}
		var m Message
		if err := json.Unmarshal([]byte(body), &m); err != nil {
			return Page{}, err
		}
		page.List = append(page.List, m)
		page.NextCursor = seq
	}
	return page, rows.Err()
}
func (s *Service) MarkRead(ctx context.Context, actor, sid, seq int64) error {
	if seq < 0 {
		return account.Invalid
	}
	return storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		if err := social.LockUsers(ctx, tx, actor); err != nil {
			return err
		}
		joined, _, err := s.CanRead(ctx, tx, actor, sid)
		if err != nil {
			return err
		}
		var last int64
		err = tx.QueryRowContext(ctx, "SELECT last_seq FROM session_sequence WHERE session_id=? FOR UPDATE", sid).Scan(&last)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if seq > last || (seq > 0 && seq < joined-1) {
			return account.Invalid
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO session_read_state(user_id,session_id,joined_seq,read_seq) VALUES(?,?,?,?)
			ON DUPLICATE KEY UPDATE read_seq=GREATEST(read_seq,VALUES(read_seq)),updated_at=UTC_TIMESTAMP(6)`, actor, sid, joined, seq)
		return err
	})
}

type Summary struct {
	SessionID   ID       `json:"sessionId"`
	SessionType int      `json:"sessionType"`
	Name        string   `json:"name"`
	Avatar      string   `json:"avatar"`
	LastSeq     ID       `json:"lastSeq"`
	ReadSeq     ID       `json:"readSeq"`
	Count       int64    `json:"count"`
	LastMessage *Message `json:"lastMessage"`
}

func (s *Service) Summaries(ctx context.Context, actor int64, page, limit int) ([]Summary, error) {
	if actor <= 0 || page < 1 || page > 1000000 || limit < 1 || limit > 100 {
		return nil, account.Invalid
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT s.session_id,s.type,
		IF(s.type=0,COALESCE(peer.nickname,''),s.name),IF(s.type=0,COALESCE(peer.avatar,''),COALESCE(s.avatar,'')),
		COALESCE(ss.last_seq,0),COALESCE(r.read_seq,0),COALESCE(m.body,''),
		(SELECT COUNT(*) FROM message_index mi WHERE mi.session_id=s.session_id AND mi.seq>COALESCE(r.read_seq,0) AND mi.seq>=COALESCE(r.joined_seq,0) AND mi.sender_id<>?)
		FROM user_session us JOIN session s ON s.session_id=us.session_id
		LEFT JOIN direct_session d ON d.session_id=s.session_id LEFT JOIN user peer ON peer.user_id=IF(d.user_low=?,d.user_high,d.user_low)
		LEFT JOIN session_sequence ss ON ss.session_id=s.session_id
		LEFT JOIN session_read_state r ON r.session_id=s.session_id AND r.user_id=us.user_id
		LEFT JOIN message_index m ON m.session_id=s.session_id AND m.seq=ss.last_seq AND m.seq>=COALESCE(r.joined_seq,0)
		WHERE us.user_id=? AND us.status=0 AND s.status=0 ORDER BY COALESCE(m.created_at,s.created_time) DESC,s.session_id DESC LIMIT ? OFFSET ?`, actor, actor, actor, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Summary{}
	for rows.Next() {
		var summary Summary
		var body string
		if err := rows.Scan(&summary.SessionID, &summary.SessionType, &summary.Name, &summary.Avatar, &summary.LastSeq, &summary.ReadSeq, &body, &summary.Count); err != nil {
			return nil, err
		}
		if body != "" {
			var m Message
			if err := json.Unmarshal([]byte(body), &m); err != nil {
				return nil, err
			}
			summary.LastMessage = &m
		}
		result = append(result, summary)
	}
	return result, rows.Err()
}
