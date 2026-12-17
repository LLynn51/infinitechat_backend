// Package account implements authentication using authoritative database state.
// Bearer secrets are random, purpose-separated and stored only as SHA-256 hashes.
package account

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"backend/common/storage"
	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
)

type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

var (
	Invalid            = &Error{400, "请求参数无效"}
	Unauthorized       = &Error{401, "登录已失效，请重新登录"}
	Forbidden          = &Error{403, "无权操作该资源"}
	Conflict           = &Error{409, "账号已经注册"}
	RateLimited        = &Error{429, "请求过于频繁，请稍后重试"}
	InvalidCredentials = &Error{401, "账号、密码或验证码错误"}
	Unavailable        = &Error{503, "服务暂时不可用"}
)

type Sender interface {
	Send(context.Context, string, string, string) error
}
type Config struct {
	ProxySecret    string
	OTPSecret      string
	AccessTTL      time.Duration
	RefreshTTL     time.Duration
	CodeTTL        time.Duration
	ResendInterval time.Duration
	BcryptCost     int
	WSURL          string
}
type Service struct {
	DB     *sql.DB
	Config Config
	Sender Sender
	// AfterRegister runs inside the account transaction, before issuing tokens.
	AfterRegister func(context.Context, *sql.Tx, int64) error
	dummyHash     []byte
}

func New(db *sql.DB, cfg Config, sender Sender) (*Service, error) {
	if db == nil || len(cfg.OTPSecret) < 32 {
		return nil, errors.New("account database and a minimum 32-byte OTP secret are required")
	}
	if cfg.AccessTTL == 0 {
		cfg.AccessTTL = 15 * time.Minute
	}
	if cfg.RefreshTTL == 0 {
		cfg.RefreshTTL = 7 * 24 * time.Hour
	}
	if cfg.CodeTTL == 0 {
		cfg.CodeTTL = 5 * time.Minute
	}
	if cfg.ResendInterval == 0 {
		cfg.ResendInterval = time.Minute
	}
	if cfg.BcryptCost == 0 {
		cfg.BcryptCost = 12
	}
	if cfg.BcryptCost < bcrypt.MinCost || cfg.BcryptCost > 16 {
		return nil, errors.New("invalid bcrypt cost")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("dummy-account-password"), cfg.BcryptCost)
	if err != nil {
		return nil, err
	}
	return &Service{DB: db, Config: cfg, Sender: sender, dummyHash: hash}, nil
}

type User struct {
	ID          int64  `json:"userId,string"`
	Account     string `json:"account"`
	Nickname    string `json:"nickname"`
	Avatar      string `json:"avatar"`
	Gender      int64  `json:"gender"`
	Description string `json:"description"`
	Password    string `json:"-"`
	State       int64  `json:"-"`
	Deleted     int64  `json:"-"`
}
type Login struct {
	User
	Token        string `json:"token"`
	RefreshToken string `json:"refreshToken"`
	ExpiresIn    int64  `json:"expiresIn"`
	WSURL        string `json:"wsServerUri"`
}
type Identity struct {
	UserID         int64
	SessionID      string
	CredentialHash string `json:"-"`
}
type identityKey struct{}

func WithIdentity(ctx context.Context, identity Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, identity)
}
func Current(ctx context.Context) (Identity, error) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	if !ok || id.UserID <= 0 {
		return Identity{}, Unauthorized
	}
	return id, nil
}
func RequireSelf(ctx context.Context, claimed int64) (int64, error) {
	id, err := Current(ctx)
	if err != nil {
		return 0, err
	}
	if claimed != 0 && claimed != id.UserID {
		return 0, Forbidden
	}
	return id.UserID, nil
}

var phonePattern = regexp.MustCompile(`^1[3-9][0-9]{9}$`)

func Normalize(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) > 128 {
		return "", Invalid
	}
	if phonePattern.MatchString(value) {
		return value, nil
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || !strings.Contains(value, "@") {
		return "", Invalid
	}
	return value, nil
}
func validPassword(password string) bool {
	return len(password) >= 10 && len(password) <= 72 && utf8.ValidString(password)
}
func digest(value string) string {
	hash := sha256.Sum256([]byte(value))
	return hex.EncodeToString(hash[:])
}
func secret(prefix string, n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}
func NewID() (int64, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(9223372036854775806))
	if err != nil {
		return 0, err
	}
	return n.Int64() + 1, nil
}
func (s *Service) codeHash(account, purpose, code string) string {
	h := hmac.New(sha256.New, []byte(s.Config.OTPSecret))
	fmt.Fprintf(h, "%s\x00%s\x00%s", account, purpose, code)
	return hex.EncodeToString(h.Sum(nil))
}
func validPurpose(purpose string) bool {
	return purpose == "register" || purpose == "login" || purpose == "reset"
}

// Limit is persisted so restarts and multiple API instances cannot reset the
// account/IP budgets. Callers must supply a trusted peer address, not X-Forwarded-For.
func (s *Service) Limit(ctx context.Context, key string, maxHits int, window time.Duration) error {
	now := time.Now().UTC()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO auth_rate_limit(limit_key,hits,expires_at) VALUES(?,1,?)
		ON DUPLICATE KEY UPDATE hits=IF(expires_at<=?,1,hits+1), expires_at=IF(expires_at<=?,VALUES(expires_at),expires_at)`, digest(key), now.Add(window), now, now)
	if err != nil {
		return err
	}
	var hits int
	if err := s.DB.QueryRowContext(ctx, "SELECT hits FROM auth_rate_limit WHERE limit_key=?", digest(key)).Scan(&hits); err != nil {
		return err
	}
	if hits > maxHits {
		return RateLimited
	}
	return nil
}

func (s *Service) SendCode(ctx context.Context, raw, purpose string) error {
	account, err := Normalize(raw)
	if err != nil || !validPurpose(purpose) {
		return Invalid
	}
	if s.Sender == nil {
		return Unavailable
	}
	if err := s.Limit(ctx, "otp:"+account, 10, time.Hour); err != nil {
		return err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	now := time.Now().UTC()
	hash := s.codeHash(account, purpose, code)
	err = storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		// An insert first also locks the absent-key case, avoiding two concurrent sends.
		if _, err := tx.ExecContext(ctx, `INSERT INTO verification_code(account,purpose,code_hash,expires_at,resend_after,consumed)
			VALUES(?,?,?, ?,?,TRUE) ON DUPLICATE KEY UPDATE account=VALUES(account)`, account, purpose, hash, now.Add(-time.Second), now.Add(-time.Second)); err != nil {
			return err
		}
		var resend time.Time
		var consumed bool
		if err := tx.QueryRowContext(ctx, "SELECT resend_after,consumed FROM verification_code WHERE account=? AND purpose=? FOR UPDATE", account, purpose).Scan(&resend, &consumed); err != nil {
			return err
		}
		if resend.After(now) {
			return RateLimited
		}
		_, err := tx.ExecContext(ctx, "UPDATE verification_code SET code_hash=?,expires_at=?,resend_after=?,attempts=0,consumed=FALSE WHERE account=? AND purpose=?", hash, now.Add(s.Config.CodeTTL), now.Add(s.Config.ResendInterval), account, purpose)
		return err
	})
	if err != nil {
		return err
	}
	if err := s.Sender.Send(ctx, account, purpose, code); err != nil {
		// A failed delivery must never leave an apparently valid usable code.
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		s.DB.ExecContext(cleanupCtx, "UPDATE verification_code SET consumed=TRUE,resend_after=? WHERE account=? AND purpose=? AND code_hash=?", now, account, purpose, hash)
		return Unavailable
	}
	return nil
}

// ConsumeCode commits failed-attempt counters separately from the subsequent
// business transaction. Wrong attempts must survive a registration/login rollback.
func (s *Service) ConsumeCode(ctx context.Context, account, purpose, code string) error {
	if !validPurpose(purpose) || len(code) != 6 {
		return InvalidCredentials
	}
	accepted := false
	err := storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		var hash string
		var expires time.Time
		var attempts int
		var consumed bool
		err := tx.QueryRowContext(ctx, "SELECT code_hash,expires_at,attempts,consumed FROM verification_code WHERE account=? AND purpose=? FOR UPDATE", account, purpose).Scan(&hash, &expires, &attempts, &consumed)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		if consumed || attempts >= 5 || !expires.After(time.Now().UTC()) {
			return nil
		}
		accepted = subtle.ConstantTimeCompare([]byte(hash), []byte(s.codeHash(account, purpose, code))) == 1
		_, err = tx.ExecContext(ctx, "UPDATE verification_code SET attempts=attempts+1, consumed=? WHERE account=? AND purpose=?", accepted, account, purpose)
		return err
	})
	if err != nil {
		return err
	}
	if !accepted {
		return InvalidCredentials
	}
	return nil
}

const userColumns = "user_id,COALESCE(email,phone,''),nickname,COALESCE(avatar,''),gender,COALESCE(description,''),COALESCE(password,''),state,is_delete"

func scanUser(row *sql.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Account, &u.Nickname, &u.Avatar, &u.Gender, &u.Description, &u.Password, &u.State, &u.Deleted)
	return u, err
}
func (s *Service) GetUser(ctx context.Context, id int64) (User, error) {
	u, err := scanUser(s.DB.QueryRowContext(ctx, "SELECT "+userColumns+" FROM `user` WHERE user_id=?", id))
	if err == sql.ErrNoRows {
		return User{}, InvalidCredentials
	}
	return u, err
}
func (s *Service) findAccount(ctx context.Context, value string) (User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, "SELECT "+userColumns+" FROM `user` WHERE email=? OR phone=?", value, value))
}

func (s *Service) Register(ctx context.Context, raw, password, confirm, code, nickname string) (Login, error) {
	value, err := Normalize(raw)
	nickname = strings.TrimSpace(nickname)
	if err != nil || !validPassword(password) || password != confirm || utf8.RuneCountInString(nickname) < 1 || utf8.RuneCountInString(nickname) > 64 {
		return Login{}, Invalid
	}
	if err := s.ConsumeCode(ctx, value, "register", code); err != nil {
		return Login{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.Config.BcryptCost)
	if err != nil {
		return Login{}, err
	}
	id, err := NewID()
	if err != nil {
		return Login{}, err
	}
	now := time.Now().UTC()
	var email, phone any
	if strings.Contains(value, "@") {
		email = value
	} else {
		phone = value
	}
	u := User{ID: id, Account: value, Nickname: nickname, Gender: 2}
	var result Login
	err = storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO `user`(user_id,email,phone,password,nickname,avatar,gender,created_time,updated_time) VALUES(?,?,?,?,?,'',2,?,?)", id, email, phone, string(hash), nickname, now, now)
		if err != nil {
			var duplicate *mysql.MySQLError
			if errors.As(err, &duplicate) && duplicate.Number == 1062 {
				return Conflict
			}
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO user_balance(user_id,balance) VALUES(?,0)", id); err != nil {
			return err
		}
		if s.AfterRegister != nil {
			if err := s.AfterRegister(ctx, tx, id); err != nil {
				return err
			}
		}
		result, err = s.issue(ctx, tx, u)
		return err
	})
	return result, err
}

func (s *Service) PasswordLogin(ctx context.Context, raw, password string) (Login, error) {
	value, err := Normalize(raw)
	if err != nil || len(password) > 72 {
		return Login{}, InvalidCredentials
	}
	if err := s.Limit(ctx, "password:"+value, 15, 15*time.Minute); err != nil {
		return Login{}, err
	}
	u, err := s.findAccount(ctx, value)
	if err != nil && err != sql.ErrNoRows {
		return Login{}, err
	}
	hash := []byte(u.Password)
	if err == sql.ErrNoRows {
		hash = s.dummyHash
	}
	match := bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil
	if !match || u.ID == 0 || u.State != 0 || u.Deleted != 0 {
		return Login{}, InvalidCredentials
	}
	return s.login(ctx, u)
}
func (s *Service) CodeLogin(ctx context.Context, raw, code string) (Login, error) {
	value, err := Normalize(raw)
	if err != nil {
		return Login{}, InvalidCredentials
	}
	if err := s.ConsumeCode(ctx, value, "login", code); err != nil {
		return Login{}, err
	}
	u, err := s.findAccount(ctx, value)
	if err == sql.ErrNoRows {
		return Login{}, InvalidCredentials
	}
	if err != nil {
		return Login{}, err
	}
	if u.State != 0 || u.Deleted != 0 {
		return Login{}, InvalidCredentials
	}
	return s.login(ctx, u)
}
func (s *Service) login(ctx context.Context, u User) (Login, error) {
	var result Login
	err := storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error { var err error; result, err = s.issue(ctx, tx, u); return err })
	return result, err
}
func (s *Service) issue(ctx context.Context, tx *sql.Tx, u User) (Login, error) {
	access, err := secret("ic_a_", 32)
	if err != nil {
		return Login{}, err
	}
	refresh, err := secret("ic_r_", 32)
	if err != nil {
		return Login{}, err
	}
	sessionID, err := secret("", 16)
	if err != nil {
		return Login{}, err
	}
	now := time.Now().UTC()
	// Lock the user to serialize login against password reset/disable, then
	// revoke previous sessions for the reference project's single-login policy.
	var state, deleted int
	var currentHash string
	if err := tx.QueryRowContext(ctx, "SELECT state,is_delete,COALESCE(password,'') FROM `user` WHERE user_id=? FOR UPDATE", u.ID).Scan(&state, &deleted, &currentHash); err != nil {
		return Login{}, err
	}
	if state != 0 || deleted != 0 || (u.Password != "" && currentHash != u.Password) {
		return Login{}, InvalidCredentials
	}
	if _, err := tx.ExecContext(ctx, "UPDATE auth_session SET revoked=TRUE WHERE user_id=? AND revoked=FALSE", u.ID); err != nil {
		return Login{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO auth_session(session_id,user_id,access_hash,refresh_hash,access_expires,refresh_expires) VALUES(?,?,?,?,?,?)`, sessionID, u.ID, digest(access), digest(refresh), now.Add(s.Config.AccessTTL), now.Add(s.Config.RefreshTTL))
	return Login{User: u, Token: access, RefreshToken: refresh, ExpiresIn: int64(s.Config.AccessTTL.Seconds()), WSURL: s.Config.WSURL}, err
}

func (s *Service) Authenticate(ctx context.Context, token string) (Identity, error) {
	if !strings.HasPrefix(token, "ic_a_") || len(token) != 69 {
		return Identity{}, Unauthorized
	}
	var identity Identity
	identity.CredentialHash = digest(token)
	err := s.DB.QueryRowContext(ctx, `SELECT a.user_id,a.session_id FROM auth_session a JOIN user u ON u.user_id=a.user_id
		WHERE a.access_hash=? AND a.revoked=FALSE AND a.access_expires>UTC_TIMESTAMP(6) AND u.state=0 AND u.is_delete=0`, digest(token)).Scan(&identity.UserID, &identity.SessionID)
	if err == sql.ErrNoRows {
		return Identity{}, Unauthorized
	}
	return identity, err
}

func (s *Service) Refresh(ctx context.Context, token string) (Login, error) {
	if !strings.HasPrefix(token, "ic_r_") || len(token) != 69 {
		return Login{}, Unauthorized
	}
	var result Login
	rejected := false
	err := storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		var sessionID string
		var uid int64
		var expires time.Time
		var revoked bool
		err := tx.QueryRowContext(ctx, "SELECT session_id,user_id,refresh_expires,revoked FROM auth_session WHERE refresh_hash=? FOR UPDATE", digest(token)).Scan(&sessionID, &uid, &expires, &revoked)
		if err == sql.ErrNoRows {
			var family string
			err = tx.QueryRowContext(ctx, "SELECT session_id FROM auth_spent_refresh WHERE token_hash=? AND expires_at>UTC_TIMESTAMP(6)", digest(token)).Scan(&family)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if err == nil {
				if _, err := tx.ExecContext(ctx, "UPDATE auth_session SET revoked=TRUE WHERE session_id=?", family); err != nil {
					return err
				}
			}
			rejected = true
			return nil
		}
		if err != nil {
			return err
		}
		if revoked || !expires.After(time.Now().UTC()) {
			rejected = true
			return nil
		}
		u, err := scanUser(tx.QueryRowContext(ctx, "SELECT "+userColumns+" FROM `user` WHERE user_id=?", uid))
		if err != nil {
			return err
		}
		if u.State != 0 || u.Deleted != 0 {
			rejected = true
			return nil
		}
		access, err := secret("ic_a_", 32)
		if err != nil {
			return err
		}
		refresh, err := secret("ic_r_", 32)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO auth_spent_refresh(token_hash,session_id,expires_at) VALUES(?,?,?)", digest(token), sessionID, expires); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE auth_session SET access_hash=?,refresh_hash=?,access_expires=?,updated_time=UTC_TIMESTAMP(6) WHERE session_id=?", digest(access), digest(refresh), time.Now().UTC().Add(s.Config.AccessTTL), sessionID); err != nil {
			return err
		}
		result = Login{User: u, Token: access, RefreshToken: refresh, ExpiresIn: int64(s.Config.AccessTTL.Seconds()), WSURL: s.Config.WSURL}
		return nil
	})
	if err != nil {
		return Login{}, err
	}
	if rejected {
		return Login{}, Unauthorized
	}
	return result, nil
}
func (s *Service) Logout(ctx context.Context, identity Identity) error {
	_, err := s.DB.ExecContext(ctx, "UPDATE auth_session SET revoked=TRUE WHERE session_id=? AND user_id=?", identity.SessionID, identity.UserID)
	return err
}
func (s *Service) ResetPassword(ctx context.Context, raw, password, confirm, code string) error {
	value, err := Normalize(raw)
	if err != nil || !validPassword(password) || password != confirm {
		return Invalid
	}
	if err := s.ConsumeCode(ctx, value, "reset", code); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.Config.BcryptCost)
	if err != nil {
		return err
	}
	return storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		var id int64
		err := tx.QueryRowContext(ctx, "SELECT user_id FROM `user` WHERE (email=? OR phone=?) AND state=0 AND is_delete=0 FOR UPDATE", value, value).Scan(&id)
		if err == sql.ErrNoRows {
			return InvalidCredentials
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE `user` SET password=? WHERE user_id=?", string(hash), id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE auth_session SET revoked=TRUE WHERE user_id=?", id)
		return err
	})
}
func (s *Service) UpdateProfile(ctx context.Context, id int64, nickname, description string, gender int64) (User, error) {
	nickname = strings.TrimSpace(nickname)
	if utf8.RuneCountInString(nickname) < 1 || utf8.RuneCountInString(nickname) > 64 || utf8.RuneCountInString(description) > 500 || gender < 0 || gender > 2 {
		return User{}, Invalid
	}
	if _, err := s.DB.ExecContext(ctx, "UPDATE `user` SET nickname=?,description=?,gender=? WHERE user_id=? AND state=0 AND is_delete=0", nickname, description, gender, id); err != nil {
		return User{}, err
	}
	return s.GetUser(ctx, id)
}

func ParseUserID(value string) (int64, error) {
	if value == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, Invalid
	}
	return id, nil
}
