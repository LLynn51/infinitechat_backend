package social

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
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

const (
	Owner           int64 = 0
	Admin           int64 = 1
	Member          int64 = 2
	MaxGroupMembers       = 200
)

type Group struct {
	SessionID   string `json:"sessionId"`
	SessionName string `json:"sessionName"`
	Avatar      string `json:"avatar"`
	CreatorID   string `json:"creatorId"`
	Role        int64  `json:"role"`
	MemberCount int64  `json:"memberCount"`
	CreatedTime string `json:"createdTime"`
}
type GroupMember struct {
	UserID   string `json:"userId"`
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatar"`
	Role     int64  `json:"role"`
	State    int64  `json:"state"`
}
type GroupCreated struct {
	SessionID       string   `json:"sessionId"`
	SessionName     string   `json:"sessionName"`
	SessionType     int      `json:"sessionType"`
	Avatar          string   `json:"avatar"`
	CreatorID       string   `json:"creatorId"`
	MembersCount    int      `json:"membersCount"`
	FailedMemberIDs []string `json:"failedMemberIds"`
}
type GroupBatch struct {
	SuccessIDs []string `json:"successIds"`
	FailedIDs  []string `json:"failedIds"`
}

var groupRequestID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,64}$`)

func validateCandidates(actor int64, ids []int64, limit int) error {
	if actor <= 0 || len(ids) < 1 || len(ids) > limit {
		return account.Invalid
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || id == actor || seen[id] {
			return account.Invalid
		}
		seen[id] = true
	}
	return nil
}
func lockCandidates(ctx context.Context, tx *sql.Tx, actor int64, ids []int64) ([]int64, []string, error) {
	return lockTargets(ctx, tx, actor, ids, true)
}
func lockTargets(ctx context.Context, tx *sql.Tx, actor int64, ids []int64, targetsActive bool) ([]int64, []string, error) {
	all := append([]int64{actor}, ids...)
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	active := []int64{}
	failed := []string{}
	for _, id := range all {
		var state, deleted int
		err := tx.QueryRowContext(ctx, "SELECT state,is_delete FROM user WHERE user_id=? FOR UPDATE", id).Scan(&state, &deleted)
		if err != nil && err != sql.ErrNoRows {
			return nil, nil, err
		}
		if err == sql.ErrNoRows || ((id == actor || targetsActive) && (state != 0 || deleted != 0)) {
			if id == actor {
				return nil, nil, account.Forbidden
			}
			failed = append(failed, strconv.FormatInt(id, 10))
			continue
		}
		if id != actor {
			active = append(active, id)
		}
	}
	if identity, err := account.Current(ctx); err == nil {
		if identity.UserID != actor {
			return nil, nil, account.Forbidden
		}
		if err := account.CheckIdentityIn(ctx, tx, identity, true); err != nil {
			return nil, nil, err
		}
	}
	return active, failed, nil
}
func activeFriends(ctx context.Context, tx *sql.Tx, actor int64, ids []int64, failed *[]string) ([]int64, error) {
	valid := []int64{}
	for _, id := range ids {
		a, b, err := checkPair(ctx, tx, actor, id)
		if err != nil {
			return nil, err
		}
		if a != 0 || b != 0 {
			*failed = append(*failed, strconv.FormatInt(id, 10))
			continue
		}
		valid = append(valid, id)
	}
	return valid, nil
}
func lockGroup(ctx context.Context, tx *sql.Tx, sid int64) error {
	var kind, status int
	err := tx.QueryRowContext(ctx, "SELECT type,status FROM session WHERE session_id=? FOR UPDATE", sid).Scan(&kind, &status)
	if err == sql.ErrNoRows {
		return NotFound
	}
	if err != nil {
		return err
	}
	if kind != 1 || status != 0 {
		return InvalidState
	}
	return nil
}
func (s *Service) GroupRole(ctx context.Context, executor storage.Executor, actor, sid int64) (int64, error) {
	if identity, err := account.Current(ctx); err == nil {
		_, lock := executor.(*sql.Tx)
		if err := account.CheckIdentityIn(ctx, executor, identity, lock); err != nil {
			return 0, err
		}
	}
	var role int64
	err := executor.QueryRowContext(ctx, `SELECT us.role FROM user_session us JOIN session s ON s.session_id=us.session_id JOIN user u ON u.user_id=us.user_id WHERE us.user_id=? AND us.session_id=? AND us.status=0 AND s.type=1 AND s.status=0 AND u.state=0 AND u.is_delete=0`, actor, sid).Scan(&role)
	if err == sql.ErrNoRows {
		return 0, account.Forbidden
	}
	return role, err
}
func (s *Service) GroupSendRecipients(ctx context.Context, tx *sql.Tx, actor, sid int64) (int64, []int64, error) {
	if err := lockGroup(ctx, tx, sid); err != nil {
		return 0, nil, err
	}
	role, err := s.GroupRole(ctx, tx, actor, sid)
	if err != nil {
		return 0, nil, err
	}
	ids, err := s.GroupMemberIDs(ctx, tx, sid)
	return role, ids, err
}
func (s *Service) GroupMemberIDs(ctx context.Context, executor storage.Executor, sid int64) ([]int64, error) {
	var valid int
	if err := executor.QueryRowContext(ctx, "SELECT COUNT(*) FROM session WHERE session_id=? AND type=1 AND status=0", sid).Scan(&valid); err != nil {
		return nil, err
	}
	if valid != 1 {
		return nil, NotFound
	}
	rows, err := executor.QueryContext(ctx, "SELECT us.user_id FROM user_session us JOIN user u ON u.user_id=us.user_id WHERE us.session_id=? AND us.status=0 AND u.state=0 AND u.is_delete=0 ORDER BY us.user_id", sid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
func groupJoin(ctx context.Context, tx *sql.Tx, uid, sid, role, joined int64) error {
	if _, err := tx.ExecContext(ctx, "INSERT INTO user_session(user_id,session_id,role,status) VALUES(?,?,?,0) ON DUPLICATE KEY UPDATE role=VALUES(role),status=0,updated_time=UTC_TIMESTAMP()", uid, sid, role); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO session_read_state(user_id,session_id,joined_seq,read_seq) VALUES(?,?,?,?) ON DUPLICATE KEY UPDATE joined_seq=VALUES(joined_seq),read_seq=GREATEST(read_seq,VALUES(read_seq)),updated_at=UTC_TIMESTAMP(6)`, uid, sid, joined, joined-1)
	return err
}
func notifyGroup(ctx context.Context, tx *sql.Tx, ids []int64, kind int, sid, actor int64, payload any) error {
	content := struct {
		SessionID  string `json:"sessionId"`
		OperatorID string `json:"operatorId"`
		Data       any    `json:"data"`
	}{strconv.FormatInt(sid, 10), strconv.FormatInt(actor, 10), payload}
	for _, id := range ids {
		if err := events.Notify(ctx, tx, id, kind, content); err != nil {
			return err
		}
	}
	return nil
}
func (s *Service) CreateGroup(ctx context.Context, actor int64, candidates []int64, name, requestID string) (GroupCreated, error) {
	if err := validateCandidates(actor, candidates, MaxGroupMembers-1); err != nil {
		return GroupCreated{}, err
	}
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > 64 || (requestID != "" && !groupRequestID.MatchString(requestID)) {
		return GroupCreated{}, account.Invalid
	}
	canonical := append([]int64(nil), candidates...)
	sort.Slice(canonical, func(i, j int) bool { return canonical[i] < canonical[j] })
	input, _ := json.Marshal(struct {
		IDs  []int64
		Name string
	}{canonical, name})
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(input))
	var result GroupCreated
	err := storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		valid, failed, err := lockCandidates(ctx, tx, actor, candidates)
		if err != nil {
			return err
		}
		if requestID != "" {
			var stored, body string
			err := tx.QueryRowContext(ctx, "SELECT fingerprint,response FROM group_request WHERE user_id=? AND request_id=?", actor, requestID).Scan(&stored, &body)
			if err == nil {
				if stored != fingerprint {
					return InvalidState
				}
				return json.Unmarshal([]byte(body), &result)
			}
			if err != sql.ErrNoRows {
				return err
			}
		}
		valid, err = activeFriends(ctx, tx, actor, valid, &failed)
		if err != nil {
			return err
		}
		if len(valid) == 0 {
			return InvalidState
		}
		if name == "" {
			var ownerName string
			if err := tx.QueryRowContext(ctx, "SELECT nickname FROM user WHERE user_id=?", actor).Scan(&ownerName); err != nil {
				return err
			}
			name = ownerName + "的群聊"
			if utf8.RuneCountInString(name) > 64 {
				name = string([]rune(name)[:64])
			}
		}
		sid, err := account.NewID()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO session(session_id,name,type,status,avatar) VALUES(?,?,1,0,'')", sid, name); err != nil {
			return err
		}
		if err := groupJoin(ctx, tx, actor, sid, Owner, 1); err != nil {
			return err
		}
		for _, id := range valid {
			if err := groupJoin(ctx, tx, id, sid, Member, 1); err != nil {
				return err
			}
		}
		all := append([]int64{actor}, valid...)
		if err := notifyGroup(ctx, tx, all, 103, sid, actor, struct {
			Name string `json:"name"`
		}{name}); err != nil {
			return err
		}
		result = GroupCreated{SessionID: strconv.FormatInt(sid, 10), SessionName: name, SessionType: 1, CreatorID: strconv.FormatInt(actor, 10), MembersCount: len(all), FailedMemberIDs: failed}
		if requestID != "" {
			data, err := json.Marshal(result)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO group_request(user_id,request_id,fingerprint,response) VALUES(?,?,?,?)", actor, requestID, fingerprint, data); err != nil {
				return err
			}
		}
		return nil
	})
	return result, err
}
func (s *Service) InviteGroup(ctx context.Context, actor, sid int64, candidates []int64) (GroupBatch, error) {
	if sid <= 0 {
		return GroupBatch{}, account.Invalid
	}
	if err := validateCandidates(actor, candidates, MaxGroupMembers); err != nil {
		return GroupBatch{}, err
	}
	result := GroupBatch{SuccessIDs: []string{}, FailedIDs: []string{}}
	err := storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		valid, failed, err := lockCandidates(ctx, tx, actor, candidates)
		if err != nil {
			return err
		}
		result.FailedIDs = failed
		if err := lockGroup(ctx, tx, sid); err != nil {
			return err
		}
		role, err := s.GroupRole(ctx, tx, actor, sid)
		if err != nil {
			return err
		}
		if role != Owner && role != Admin {
			return account.Forbidden
		}
		valid, err = activeFriends(ctx, tx, actor, valid, &result.FailedIDs)
		if err != nil {
			return err
		}
		var count, last int64
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM user_session WHERE session_id=? AND status=0", sid).Scan(&count); err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, "SELECT last_seq FROM session_sequence WHERE session_id=?", sid).Scan(&last)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		for _, id := range valid {
			var active int
			if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM user_session WHERE user_id=? AND session_id=? AND status=0", id, sid).Scan(&active); err != nil {
				return err
			}
			if active != 0 || count >= MaxGroupMembers {
				result.FailedIDs = append(result.FailedIDs, strconv.FormatInt(id, 10))
				continue
			}
			if err := groupJoin(ctx, tx, id, sid, Member, last+1); err != nil {
				return err
			}
			result.SuccessIDs = append(result.SuccessIDs, strconv.FormatInt(id, 10))
			count++
			if err := notifyGroup(ctx, tx, []int64{id}, 103, sid, actor, nil); err != nil {
				return err
			}
		}
		return nil
	})
	return result, err
}
func (s *Service) KickGroup(ctx context.Context, actor, sid int64, candidates []int64) (GroupBatch, error) {
	if sid <= 0 {
		return GroupBatch{}, account.Invalid
	}
	if err := validateCandidates(actor, candidates, 50); err != nil {
		return GroupBatch{}, err
	}
	result := GroupBatch{SuccessIDs: []string{}, FailedIDs: []string{}}
	err := storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		// Disabled members remain removable. Lock all existing users in order,
		// then validate only the actor's current account/session.
		valid, failed, err := lockTargets(ctx, tx, actor, candidates, false)
		if err != nil {
			return err
		}
		result.FailedIDs = failed
		if err := lockGroup(ctx, tx, sid); err != nil {
			return err
		}
		role, err := s.GroupRole(ctx, tx, actor, sid)
		if err != nil {
			return err
		}
		if role != Owner && role != Admin {
			return account.Forbidden
		}
		for _, id := range valid {
			var target int64
			err := tx.QueryRowContext(ctx, "SELECT role FROM user_session WHERE user_id=? AND session_id=? AND status=0", id, sid).Scan(&target)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if err == sql.ErrNoRows || target == Owner || (role == Admin && target != Member) {
				result.FailedIDs = append(result.FailedIDs, strconv.FormatInt(id, 10))
				continue
			}
			if _, err := tx.ExecContext(ctx, "UPDATE user_session SET status=1 WHERE user_id=? AND session_id=?", id, sid); err != nil {
				return err
			}
			result.SuccessIDs = append(result.SuccessIDs, strconv.FormatInt(id, 10))
			if err := notifyGroup(ctx, tx, []int64{id}, 104, sid, actor, nil); err != nil {
				return err
			}
		}
		return nil
	})
	return result, err
}
func (s *Service) ExitGroup(ctx context.Context, actor, sid int64) error {
	return storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		if err := LockUsers(ctx, tx, actor); err != nil {
			return err
		}
		if err := lockGroup(ctx, tx, sid); err != nil {
			return err
		}
		role, err := s.GroupRole(ctx, tx, actor, sid)
		if err != nil {
			return err
		}
		if role == Owner {
			return InvalidState
		}
		ids, err := s.GroupMemberIDs(ctx, tx, sid)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE user_session SET status=1 WHERE user_id=? AND session_id=?", actor, sid); err != nil {
			return err
		}
		return notifyGroup(ctx, tx, ids, 107, sid, actor, nil)
	})
}
func (s *Service) TransferGroup(ctx context.Context, actor, sid, target int64) error {
	return storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		if target <= 0 || target == actor {
			return account.Invalid
		}
		if err := LockUsers(ctx, tx, actor, target); err != nil {
			return err
		}
		if err := lockGroup(ctx, tx, sid); err != nil {
			return err
		}
		role, err := s.GroupRole(ctx, tx, actor, sid)
		if err != nil {
			return err
		}
		if role != Owner {
			return account.Forbidden
		}
		if _, err := s.GroupRole(ctx, tx, target, sid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE user_session SET role=? WHERE session_id=? AND user_id=?", Member, sid, actor); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE user_session SET role=? WHERE session_id=? AND user_id=?", Owner, sid, target); err != nil {
			return err
		}
		ids, err := s.GroupMemberIDs(ctx, tx, sid)
		if err != nil {
			return err
		}
		return notifyGroup(ctx, tx, ids, 109, sid, actor, struct {
			OwnerID string `json:"ownerId"`
		}{strconv.FormatInt(target, 10)})
	})
}
func (s *Service) SetGroupRole(ctx context.Context, actor, sid, target, role int64) error {
	return storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		if target <= 0 || target == actor || (role != Admin && role != Member) {
			return account.Invalid
		}
		if err := LockUsers(ctx, tx, actor, target); err != nil {
			return err
		}
		if err := lockGroup(ctx, tx, sid); err != nil {
			return err
		}
		current, err := s.GroupRole(ctx, tx, actor, sid)
		if err != nil {
			return err
		}
		if current != Owner {
			return account.Forbidden
		}
		targetRole, err := s.GroupRole(ctx, tx, target, sid)
		if err != nil {
			return err
		}
		if targetRole == Owner {
			return account.Forbidden
		}
		if targetRole == role {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE user_session SET role=? WHERE user_id=? AND session_id=?", role, target, sid); err != nil {
			return err
		}
		ids, err := s.GroupMemberIDs(ctx, tx, sid)
		if err != nil {
			return err
		}
		return notifyGroup(ctx, tx, ids, 108, sid, actor, struct {
			UserID string `json:"userId"`
			Role   int64  `json:"role"`
		}{strconv.FormatInt(target, 10), role})
	})
}
func (s *Service) DissolveGroup(ctx context.Context, actor, sid int64) error {
	return storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		if err := LockUsers(ctx, tx, actor); err != nil {
			return err
		}
		if err := lockGroup(ctx, tx, sid); err != nil {
			return err
		}
		role, err := s.GroupRole(ctx, tx, actor, sid)
		if err != nil {
			return err
		}
		if role != Owner {
			return account.Forbidden
		}
		ids, err := s.GroupMemberIDs(ctx, tx, sid)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE user_session SET status=1 WHERE session_id=?", sid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE session SET status=1 WHERE session_id=?", sid); err != nil {
			return err
		}
		return notifyGroup(ctx, tx, ids, 110, sid, actor, nil)
	})
}
func (s *Service) RenameGroup(ctx context.Context, actor, sid int64, name string) error {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 64 {
		return account.Invalid
	}
	return storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		if err := LockUsers(ctx, tx, actor); err != nil {
			return err
		}
		if err := lockGroup(ctx, tx, sid); err != nil {
			return err
		}
		role, err := s.GroupRole(ctx, tx, actor, sid)
		if err != nil {
			return err
		}
		if role != Owner && role != Admin {
			return account.Forbidden
		}
		if _, err := tx.ExecContext(ctx, "UPDATE session SET name=? WHERE session_id=?", name, sid); err != nil {
			return err
		}
		ids, err := s.GroupMemberIDs(ctx, tx, sid)
		if err != nil {
			return err
		}
		return notifyGroup(ctx, tx, ids, 111, sid, actor, struct {
			Name string `json:"name"`
		}{name})
	})
}
func (s *Service) GroupMembers(ctx context.Context, actor, sid int64, page, size int) (*dto.PageResponse[GroupMember], error) {
	if !validPage(page, size) {
		return nil, account.Invalid
	}
	if _, err := s.GroupRole(ctx, s.DB, actor, sid); err != nil {
		return nil, err
	}
	var total int64
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM user_session WHERE session_id=? AND status=0", sid).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT us.user_id,u.nickname,COALESCE(u.avatar,''),us.role,u.state FROM user_session us JOIN user u ON u.user_id=us.user_id WHERE us.session_id=? AND us.status=0 ORDER BY us.role,us.user_id LIMIT ? OFFSET ?", sid, size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []GroupMember{}
	for rows.Next() {
		var item GroupMember
		var id int64
		if err := rows.Scan(&id, &item.Nickname, &item.Avatar, &item.Role, &item.State); err != nil {
			return nil, err
		}
		item.UserID = strconv.FormatInt(id, 10)
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return dto.NewPageResponse(list, total, page, size), nil
}
func (s *Service) UserGroups(ctx context.Context, actor int64, page, size int) (*dto.PageResponse[Group], error) {
	if actor <= 0 || !validPage(page, size) {
		return nil, account.Invalid
	}
	var total int64
	filter := " FROM user_session us JOIN session s ON s.session_id=us.session_id WHERE us.user_id=? AND us.status=0 AND s.type=1 AND s.status=0"
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*)"+filter, actor).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT s.session_id,s.name,COALESCE(s.avatar,''),us.role,s.created_time,
		(SELECT user_id FROM user_session WHERE session_id=s.session_id AND role=0 AND status=0 LIMIT 1),
		(SELECT COUNT(*) FROM user_session WHERE session_id=s.session_id AND status=0)`+filter+" ORDER BY s.created_time DESC,s.session_id DESC LIMIT ? OFFSET ?", actor, size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Group{}
	for rows.Next() {
		var item Group
		var sid, owner int64
		var created time.Time
		if err := rows.Scan(&sid, &item.SessionName, &item.Avatar, &item.Role, &created, &owner, &item.MemberCount); err != nil {
			return nil, err
		}
		item.SessionID = strconv.FormatInt(sid, 10)
		item.CreatorID = strconv.FormatInt(owner, 10)
		item.CreatedTime = created.UTC().Format(time.RFC3339)
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return dto.NewPageResponse(list, total, page, size), nil
}
