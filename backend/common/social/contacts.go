package social

import (
	"context"
	"database/sql"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"backend/common/account"
	"backend/common/events"
	"backend/common/model/dto"
	"backend/common/storage"
)

var NotFound = &account.Error{Status: 404, Message: "用户、好友关系或申请不存在"}
var InvalidState = &account.Error{Status: 409, Message: "当前关系状态不允许此操作"}

type Service struct{ DB *sql.DB }
type Friend struct {
	UserID    string `json:"userId"`
	Nickname  string `json:"nickname"`
	Avatar    string `json:"avatar"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
	Signature string `json:"signature"`
	Gender    int64  `json:"gender"`
	SessionID string `json:"sessionId"`
	Status    int64  `json:"status"`
}
type Application struct {
	ID         string `json:"applicationId"`
	UserID     string `json:"userId"`
	Nickname   string `json:"nickname"`
	Avatar     string `json:"avatar"`
	Message    string `json:"msg"`
	Status     int64  `json:"status"`
	IsReceiver bool   `json:"isReceiver"`
	Read       bool   `json:"read"`
	Time       string `json:"time"`
}
type Session struct {
	SessionID string `json:"sessionId"`
	FriendID  string `json:"friendId"`
}

func pair(a, b int64) (int64, int64) {
	if a > b {
		return b, a
	}
	return a, b
}

// LockUsers is shared by all social/message mutations. Taking user locks in
// ascending order prevents opposite-direction friend operations from deadlocking.
func LockUsers(ctx context.Context, tx *sql.Tx, ids ...int64) error {
	return lockUsers(ctx, tx, true, ids...)
}
func lockUsers(ctx context.Context, tx *sql.Tx, active bool, ids ...int64) error {
	ids = append([]int64(nil), ids...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var previous int64
	for _, id := range ids {
		if id <= 0 {
			return account.Invalid
		}
		if id == previous {
			continue
		}
		previous = id
		var state, deleted int
		err := tx.QueryRowContext(ctx, "SELECT state,is_delete FROM user WHERE user_id=? FOR UPDATE", id).Scan(&state, &deleted)
		if err == sql.ErrNoRows {
			return NotFound
		}
		if err != nil {
			return err
		}
		if active && (state != 0 || deleted != 0) {
			return account.Forbidden
		}
	}
	return nil
}
func relation(ctx context.Context, executor storage.Executor, a, b int64) (int64, error) {
	var status int64
	err := executor.QueryRowContext(ctx, "SELECT status FROM friend WHERE user_id=? AND friend_id=?", a, b).Scan(&status)
	if err == sql.ErrNoRows {
		return -1, nil
	}
	return status, err
}
func checkPair(ctx context.Context, executor storage.Executor, a, b int64) (int64, int64, error) {
	first, err := relation(ctx, executor, a, b)
	if err != nil {
		return 0, 0, err
	}
	second, err := relation(ctx, executor, b, a)
	return first, second, err
}
func (s *Service) Request(ctx context.Context, actor, other int64, message string) (int64, error) {
	if actor <= 0 || other <= 0 || actor == other || utf8.RuneCountInString(message) > 255 {
		return 0, account.Invalid
	}
	message = strings.TrimSpace(message)
	if message == "" {
		message = "请求添加好友"
	}
	var applicationID int64
	err := storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		if err := LockUsers(ctx, tx, actor, other); err != nil {
			return err
		}
		a, b, err := checkPair(ctx, tx, actor, other)
		if err != nil {
			return err
		}
		if a == 1 || b == 1 {
			return account.Forbidden
		}
		if a == 0 && b == 0 {
			return InvalidState
		}
		var status int64
		var updated time.Time
		err = tx.QueryRowContext(ctx, "SELECT apply_friend_id,status,updated_time FROM apply_friend WHERE sender_id=? AND receiver_id=? FOR UPDATE", actor, other).Scan(&applicationID, &status, &updated)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == nil && status == 0 && updated.After(time.Now().Add(-7*24*time.Hour)) {
			return nil
		}
		if err == sql.ErrNoRows {
			applicationID, err = account.NewID()
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO apply_friend(apply_friend_id,sender_id,receiver_id,message,status) VALUES(?,?,?,?,0)", applicationID, actor, other, message); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx, "UPDATE apply_friend SET message=?,status=0,updated_time=UTC_TIMESTAMP() WHERE apply_friend_id=?", message, applicationID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM friend_application_read WHERE application_id=?", applicationID); err != nil {
			return err
		}
		return events.Notify(ctx, tx, other, 101, struct {
			ApplicationID string `json:"applicationId"`
			SenderID      string `json:"senderId"`
			Message       string `json:"msg"`
		}{strconv.FormatInt(applicationID, 10), strconv.FormatInt(actor, 10), message})
	})
	return applicationID, err
}
func (s *Service) Decide(ctx context.Context, actor int64, senders []int64, status int64) ([]Session, error) {
	if actor <= 0 || len(senders) == 0 || len(senders) > 50 || (status != 1 && status != 2 && status != 3) {
		return nil, account.Invalid
	}
	unique := map[int64]bool{}
	for _, id := range senders {
		if id <= 0 || id == actor || unique[id] {
			return nil, account.Invalid
		}
		unique[id] = true
	}
	result := []Session{}
	err := storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		all := append([]int64{actor}, senders...)
		if err := LockUsers(ctx, tx, all...); err != nil {
			return err
		}
		for _, sender := range senders {
			var applicationID, current int64
			var updated time.Time
			err := tx.QueryRowContext(ctx, "SELECT apply_friend_id,status,updated_time FROM apply_friend WHERE sender_id=? AND receiver_id=? FOR UPDATE", sender, actor).Scan(&applicationID, &current, &updated)
			if err == sql.ErrNoRows {
				return NotFound
			}
			if err != nil {
				return err
			}
			if status == 3 {
				if _, err := tx.ExecContext(ctx, "INSERT INTO friend_application_read(user_id,application_id) VALUES(?,?) ON DUPLICATE KEY UPDATE read_at=UTC_TIMESTAMP(6)", actor, applicationID); err != nil {
					return err
				}
				continue
			}
			if current == status {
				if status == 1 {
					sid, err := s.activeDirect(ctx, tx, actor, sender)
					if err != nil {
						return err
					}
					result = append(result, Session{strconv.FormatInt(sid, 10), strconv.FormatInt(sender, 10)})
				}
				continue
			}
			if current != 0 || !updated.After(time.Now().Add(-7*24*time.Hour)) {
				return InvalidState
			}
			if status == 1 {
				a, b, err := checkPair(ctx, tx, actor, sender)
				if err != nil {
					return err
				}
				if a == 1 || b == 1 {
					return account.Forbidden
				}
				sid, err := s.addDirect(ctx, tx, actor, sender)
				if err != nil {
					return err
				}
				// Opposite-direction pending applications describe the same
				// friendship. Close them together instead of leaving a stale unread
				// request after both sides already became friends.
				if _, err := tx.ExecContext(ctx, "UPDATE apply_friend SET status=1,updated_time=UTC_TIMESTAMP() WHERE sender_id=? AND receiver_id=? AND status=0", actor, sender); err != nil {
					return err
				}
				result = append(result, Session{strconv.FormatInt(sid, 10), strconv.FormatInt(sender, 10)})
				for _, receiver := range []int64{actor, sender} {
					other := sender
					if receiver == sender {
						other = actor
					}
					if err := events.Notify(ctx, tx, receiver, 102, struct {
						SessionID string `json:"sessionId"`
						FriendID  string `json:"friendId"`
					}{strconv.FormatInt(sid, 10), strconv.FormatInt(other, 10)}); err != nil {
						return err
					}
				}
			}
			if status == 2 {
				if err := events.Notify(ctx, tx, sender, 106, struct {
					ReceiverID string `json:"receiverId"`
					Status     int64  `json:"status"`
				}{strconv.FormatInt(actor, 10), status}); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, "UPDATE apply_friend SET status=?,updated_time=UTC_TIMESTAMP() WHERE apply_friend_id=?", status, applicationID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO friend_application_read(user_id,application_id) VALUES(?,?) ON DUPLICATE KEY UPDATE read_at=UTC_TIMESTAMP(6)", actor, applicationID); err != nil {
				return err
			}
		}
		return nil
	})
	return result, err
}
func (s *Service) addDirect(ctx context.Context, tx *sql.Tx, a, b int64) (int64, error) {
	low, high := pair(a, b)
	var sid int64
	err := tx.QueryRowContext(ctx, "SELECT session_id FROM direct_session WHERE user_low=? AND user_high=? FOR UPDATE", low, high).Scan(&sid)
	if err == sql.ErrNoRows {
		sid, err = account.NewID()
		if err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO session(session_id,name,type,status,avatar) VALUES(?,'',0,0,'')", sid); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO direct_session(user_low,user_high,session_id) VALUES(?,?,?)", low, high, sid); err != nil {
			return 0, err
		}
	} else if err != nil {
		return 0, err
	} else {
		if _, err := tx.ExecContext(ctx, "UPDATE session SET status=0 WHERE session_id=?", sid); err != nil {
			return 0, err
		}
	}
	for _, p := range [][2]int64{{a, b}, {b, a}} {
		if _, err := tx.ExecContext(ctx, "INSERT INTO friend(user_id,friend_id,status) VALUES(?,?,0) ON DUPLICATE KEY UPDATE status=0", p[0], p[1]); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO user_session(user_id,session_id,role,status) VALUES(?,?,2,0) ON DUPLICATE KEY UPDATE status=0", p[0], sid); err != nil {
			return 0, err
		}
	}
	return sid, nil
}

// OnboardTx connects a newly registered user to the configured system bot. The
// account service owns the transaction; no partially registered relation escapes.
func (s *Service) OnboardTx(ctx context.Context, tx *sql.Tx, actor, bot int64) (int64, error) {
	if actor == bot {
		return 0, account.Invalid
	}
	if err := LockUsers(ctx, tx, actor, bot); err != nil {
		return 0, err
	}
	var enabled int
	if err := tx.QueryRowContext(ctx, "SELECT enabled FROM system_bot WHERE user_id=?", bot).Scan(&enabled); err != nil {
		return 0, err
	}
	if enabled != 1 {
		return 0, account.Invalid
	}
	a, b, err := checkPair(ctx, tx, actor, bot)
	if err != nil {
		return 0, err
	}
	if a == 1 || b == 1 {
		return 0, account.Forbidden
	}
	return s.addDirect(ctx, tx, actor, bot)
}
func (s *Service) activeDirect(ctx context.Context, executor storage.Executor, a, b int64) (int64, error) {
	low, high := pair(a, b)
	var sid int64
	err := executor.QueryRowContext(ctx, "SELECT d.session_id FROM direct_session d JOIN session s ON s.session_id=d.session_id WHERE d.user_low=? AND d.user_high=? AND s.status=0 AND s.type=0", low, high).Scan(&sid)
	if err == sql.ErrNoRows {
		return 0, InvalidState
	}
	return sid, err
}
func (s *Service) SetRelation(ctx context.Context, actor, other, status int64) error {
	if actor <= 0 || other <= 0 || actor == other || (status != 0 && status != 1 && status != 2) {
		return account.Invalid
	}
	return storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		if err := lockUsers(ctx, tx, false, actor, other); err != nil {
			return err
		}
		var actorState, actorDeleted int
		if err := tx.QueryRowContext(ctx, "SELECT state,is_delete FROM user WHERE user_id=?", actor).Scan(&actorState, &actorDeleted); err != nil {
			return err
		}
		if actorState != 0 || actorDeleted != 0 {
			return account.Forbidden
		}
		current, err := relation(ctx, tx, actor, other)
		if err != nil {
			return err
		}
		if current < 0 {
			return NotFound
		}
		if current == status {
			return nil
		}
		if status == 0 && current != 1 {
			return InvalidState
		}
		if status == 1 && current == 2 {
			return InvalidState
		}
		if status != 2 {
			_, err := tx.ExecContext(ctx, "UPDATE friend SET status=? WHERE user_id=? AND friend_id=?", status, actor, other)
			if err != nil {
				return err
			}
			return events.Notify(ctx, tx, actor, 105, struct {
				FriendID string `json:"friendId"`
				Status   int64  `json:"status"`
			}{strconv.FormatInt(other, 10), status})
		}
		if _, err := tx.ExecContext(ctx, "UPDATE friend SET status=2 WHERE (user_id=? AND friend_id=?) OR (user_id=? AND friend_id=?)", actor, other, other, actor); err != nil {
			return err
		}
		low, high := pair(actor, other)
		var sid int64
		err = tx.QueryRowContext(ctx, "SELECT session_id FROM direct_session WHERE user_low=? AND user_high=?", low, high).Scan(&sid)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE user_session SET status=1 WHERE session_id=?", sid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE session SET status=1 WHERE session_id=?", sid); err != nil {
			return err
		}
		for _, receiver := range []int64{actor, other} {
			peer := other
			if receiver == other {
				peer = actor
			}
			if err := events.Notify(ctx, tx, receiver, 105, struct {
				FriendID  string `json:"friendId"`
				SessionID string `json:"sessionId"`
				Status    int64  `json:"status"`
			}{strconv.FormatInt(peer, 10), strconv.FormatInt(sid, 10), 2}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) ValidateDirect(ctx context.Context, executor storage.Executor, sender, receiver, sid int64) error {
	if sender <= 0 || receiver <= 0 || sender == receiver || sid <= 0 {
		return account.Invalid
	}
	actual, err := s.activeDirect(ctx, executor, sender, receiver)
	if err != nil {
		return err
	}
	if actual != sid {
		return account.Forbidden
	}
	a, b, err := checkPair(ctx, executor, sender, receiver)
	if err != nil {
		return err
	}
	if a != 0 || b != 0 {
		return account.Forbidden
	}
	var count int
	err = executor.QueryRowContext(ctx, "SELECT COUNT(*) FROM user u JOIN user_session us ON us.user_id=u.user_id WHERE us.session_id=? AND us.status=0 AND u.state=0 AND u.is_delete=0 AND u.user_id IN (?,?)", sid, sender, receiver).Scan(&count)
	if err != nil {
		return err
	}
	if count != 2 {
		return account.Forbidden
	}
	return nil
}

const friendColumns = "u.user_id,u.nickname,COALESCE(u.avatar,''),COALESCE(u.email,''),COALESCE(u.phone,''),COALESCE(u.description,''),u.gender,COALESCE(f.status,-1),COALESCE(d.session_id,0)"

func scanFriend(scanner interface{ Scan(...any) error }) (Friend, error) {
	var f Friend
	var uid, sid int64
	err := scanner.Scan(&uid, &f.Nickname, &f.Avatar, &f.Email, &f.Phone, &f.Signature, &f.Gender, &f.Status, &sid)
	f.UserID = strconv.FormatInt(uid, 10)
	if sid != 0 && f.Status != 2 {
		f.SessionID = strconv.FormatInt(sid, 10)
	}
	if f.Status < 0 || f.Status == 2 {
		f.Email = ""
		f.Phone = ""
	}
	return f, err
}
func (s *Service) Detail(ctx context.Context, actor, other int64) (Friend, error) {
	if actor <= 0 || other <= 0 {
		return Friend{}, account.Invalid
	}
	f, err := scanFriend(s.DB.QueryRowContext(ctx, "SELECT "+friendColumns+" FROM user u LEFT JOIN friend f ON f.user_id=? AND f.friend_id=u.user_id LEFT JOIN direct_session d ON d.user_low=LEAST(?,u.user_id) AND d.user_high=GREATEST(?,u.user_id) WHERE u.user_id=? AND u.state=0 AND u.is_delete=0", actor, actor, actor, other))
	if err == sql.ErrNoRows {
		return Friend{}, NotFound
	}
	return f, err
}
func (s *Service) Search(ctx context.Context, actor int64, keyword string) (Friend, error) {
	keyword = strings.TrimSpace(keyword)
	if len(keyword) > 128 || keyword == "" {
		return Friend{}, account.Invalid
	}
	id, _ := strconv.ParseInt(keyword, 10, 64)
	var other int64
	err := s.DB.QueryRowContext(ctx, "SELECT user_id FROM user WHERE (user_id=? OR email=? OR phone=?) AND state=0 AND is_delete=0 ORDER BY user_id LIMIT 1", id, strings.ToLower(keyword), keyword).Scan(&other)
	if err == sql.ErrNoRows {
		return Friend{}, NotFound
	}
	if err != nil {
		return Friend{}, err
	}
	return s.Detail(ctx, actor, other)
}
func validPage(page, size int) bool { return page >= 1 && page <= 1000000 && size >= 1 && size <= 100 }
func (s *Service) Friends(ctx context.Context, actor int64, page, size int, key string) (*dto.PageResponse[Friend], error) {
	if actor <= 0 || !validPage(page, size) || utf8.RuneCountInString(key) > 64 {
		return nil, account.Invalid
	}
	filter := " FROM friend f JOIN user u ON u.user_id=f.friend_id LEFT JOIN direct_session d ON d.user_low=LEAST(f.user_id,f.friend_id) AND d.user_high=GREATEST(f.user_id,f.friend_id) WHERE f.user_id=? AND f.status IN (0,1) AND u.state=0 AND u.is_delete=0 AND u.nickname LIKE ?"
	var total int64
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*)"+filter, actor, "%"+key+"%").Scan(&total); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT "+friendColumns+filter+" ORDER BY u.user_id LIMIT ? OFFSET ?", actor, "%"+key+"%", size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Friend{}
	for rows.Next() {
		f, err := scanFriend(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return dto.NewPageResponse(list, total, page, size), nil
}
func (s *Service) Applications(ctx context.Context, actor int64, page, size int) (*dto.PageResponse[Application], error) {
	if actor <= 0 || !validPage(page, size) {
		return nil, account.Invalid
	}
	var total int64
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM apply_friend WHERE sender_id=? OR receiver_id=?", actor, actor).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT a.apply_friend_id,u.user_id,u.nickname,COALESCE(u.avatar,''),a.message,a.status,a.receiver_id,a.updated_time,
		(r.read_at IS NOT NULL AND r.read_at>=a.updated_time) FROM apply_friend a JOIN user u ON u.user_id=IF(a.sender_id=?,a.receiver_id,a.sender_id)
		LEFT JOIN friend_application_read r ON r.user_id=? AND r.application_id=a.apply_friend_id WHERE a.sender_id=? OR a.receiver_id=?
		ORDER BY a.updated_time DESC,a.apply_friend_id DESC LIMIT ? OFFSET ?`, actor, actor, actor, actor, size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Application{}
	for rows.Next() {
		var a Application
		var id, uid, receiver int64
		var updated time.Time
		if err := rows.Scan(&id, &uid, &a.Nickname, &a.Avatar, &a.Message, &a.Status, &receiver, &updated, &a.Read); err != nil {
			return nil, err
		}
		a.ID = strconv.FormatInt(id, 10)
		a.UserID = strconv.FormatInt(uid, 10)
		a.IsReceiver = receiver == actor
		a.Time = updated.UTC().Format(time.RFC3339)
		if a.Status == 0 && !updated.After(time.Now().Add(-7*24*time.Hour)) {
			a.Status = 4
		}
		list = append(list, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return dto.NewPageResponse(list, total, page, size), nil
}
func (s *Service) UnreadApplications(ctx context.Context, actor int64) (int64, error) {
	var count int64
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM apply_friend a LEFT JOIN friend_application_read r ON r.user_id=? AND r.application_id=a.apply_friend_id WHERE a.receiver_id=? AND a.status=0 AND a.updated_time>UTC_TIMESTAMP()-INTERVAL 7 DAY AND (r.read_at IS NULL OR r.read_at<a.updated_time)`, actor, actor).Scan(&count)
	return count, err
}
