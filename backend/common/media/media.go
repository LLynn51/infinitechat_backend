// Package media grants bounded S3 upload policies and publishes validated images.
package media

import (
	"backend/common/account"
	"backend/common/storage"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/minio/minio-go/v7/pkg/lifecycle"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var NotFound = &account.Error{Status: 404, Message: "文件不存在或尚未完成上传"}

type Config struct{ Endpoint, PublicEndpoint, Region, AccessKey, SecretKey, Bucket, BaseURL string }
type Service struct {
	DB     *sql.DB
	Client *minio.Client
	Signer *minio.Client
	Config Config
	Access func(context.Context, int64, int64) error
	slots  chan struct{}
}
type Upload struct {
	ID                              int64
	Owner                           int64
	Purpose                         string
	SessionID                       int64
	PendingKey, FinalKey, URL, MIME string
	MaxBytes, Size                  int64
	Hash                            string
	Status                          int
	Expires                         time.Time
}
type Grant struct {
	UploadID     string            `json:"uploadId"`
	UploadURL    string            `json:"uploadUrl"`
	UploadMethod string            `json:"uploadMethod"`
	UploadFields map[string]string `json:"uploadFields"`
	DownloadURL  string            `json:"downloadUrl"`
	ExpiresIn    int64             `json:"expiresIn"`
}
type Completed struct {
	UploadID    string `json:"uploadId"`
	DownloadURL string `json:"downloadUrl"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
}

func New(ctx context.Context, db *sql.DB, c Config) (*Service, error) {
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("invalid object storage endpoint")
	}
	base, err := url.Parse(c.BaseURL)
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, fmt.Errorf("invalid media base URL")
	}
	if base.Scheme != "https" {
		ip := net.ParseIP(base.Hostname())
		if base.Scheme != "http" || !(base.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())) {
			return nil, fmt.Errorf("media base URL requires HTTPS outside loopback")
		}
	}
	if c.Region == "" {
		c.Region = "us-east-1"
	}
	client, err := minio.New(u.Host, &minio.Options{Secure: u.Scheme == "https", Region: c.Region, Creds: credentials.NewStaticV4(c.AccessKey, c.SecretKey, "")})
	if err != nil {
		return nil, err
	}
	public := c.PublicEndpoint
	if public == "" {
		public = c.Endpoint
	}
	publicURL, err := url.Parse(public)
	if err != nil || publicURL.Host == "" || publicURL.User != nil || publicURL.RawQuery != "" || publicURL.Fragment != "" || (publicURL.Path != "" && publicURL.Path != "/") || (publicURL.Scheme != "http" && publicURL.Scheme != "https") {
		return nil, fmt.Errorf("invalid public object storage endpoint")
	}
	signer, err := minio.New(publicURL.Host, &minio.Options{Secure: publicURL.Scheme == "https", Region: c.Region, Creds: credentials.NewStaticV4(c.AccessKey, c.SecretKey, "")})
	if err != nil {
		return nil, err
	}
	exists, err := client.BucketExists(ctx, c.Bucket)
	if err != nil {
		return nil, err
	}
	if !exists {
		if err := client.MakeBucket(ctx, c.Bucket, minio.MakeBucketOptions{}); err != nil {
			response := minio.ToErrorResponse(err)
			if response.Code != "BucketAlreadyOwnedByYou" && response.Code != "BucketAlreadyExists" {
				return nil, err
			}
		}
	}
	c.BaseURL = strings.TrimSuffix(c.BaseURL, "/")
	// Signed POSTs remain reusable until expiry. Recreated pending objects must
	// eventually expire even after completion; published objects use another prefix.
	rules, err := client.GetBucketLifecycle(ctx, c.Bucket)
	if err != nil && minio.ToErrorResponse(err).Code != "NoSuchLifecycleConfiguration" {
		return nil, err
	}
	if rules == nil {
		rules = lifecycle.NewConfiguration()
	}
	found := false
	for _, rule := range rules.Rules {
		if rule.ID == "infinitechat-pending-uploads" {
			found = true
			break
		}
	}
	if !found {
		rules.Rules = append(rules.Rules, lifecycle.Rule{ID: "infinitechat-pending-uploads", Status: "Enabled", RuleFilter: lifecycle.Filter{Prefix: "pending/"}, Expiration: lifecycle.Expiration{Days: 1}})
		if err := client.SetBucketLifecycle(ctx, c.Bucket, rules); err != nil {
			return nil, err
		}
	}
	return &Service{DB: db, Client: client, Signer: signer, Config: c, slots: make(chan struct{}, 2)}, nil
}
func (s *Service) record(ctx context.Context, id int64) (Upload, error) {
	var u Upload
	err := s.DB.QueryRowContext(ctx, `SELECT upload_id,user_id,purpose,session_id,pending_key,final_key,public_url,content_type,max_bytes,size_bytes,sha256,status,expires_at FROM media_upload WHERE upload_id=?`, id).Scan(&u.ID, &u.Owner, &u.Purpose, &u.SessionID, &u.PendingKey, &u.FinalKey, &u.URL, &u.MIME, &u.MaxBytes, &u.Size, &u.Hash, &u.Status, &u.Expires)
	if err == sql.ErrNoRows {
		return Upload{}, NotFound
	}
	return u, err
}
func (s *Service) Issue(ctx context.Context, owner int64, purpose, mime, fileName string, sid, size int64) (Grant, error) {
	if owner <= 0 || (purpose != "avatar" && purpose != "chat") || len(fileName) > 255 || strings.ContainsAny(fileName, "\x00\r\n") || (mime != "image/png" && mime != "image/jpeg" && mime != "image/gif") {
		return Grant{}, account.Invalid
	}
	maxBytes := int64(2 << 20)
	if purpose == "chat" {
		maxBytes = 5 << 20
		if sid <= 0 || s.Access == nil {
			return Grant{}, account.Invalid
		}
		if err := s.Access(ctx, owner, sid); err != nil {
			return Grant{}, err
		}
	} else if sid != 0 {
		return Grant{}, account.Invalid
	}
	if size < 0 || size > maxBytes {
		return Grant{}, account.Invalid
	}
	if size > 0 {
		maxBytes = size
	}
	id, err := account.NewID()
	if err != nil {
		return Grant{}, err
	}
	pendingKey := fmt.Sprintf("pending/%d/%d", owner, id)
	public := fmt.Sprintf("%s/api/media/%d", s.Config.BaseURL, id)
	expires := time.Now().UTC().Add(5 * time.Minute)
	policy := minio.NewPostPolicy()
	if err := policy.SetBucket(s.Config.Bucket); err != nil {
		return Grant{}, err
	}
	if err := policy.SetKey(pendingKey); err != nil {
		return Grant{}, err
	}
	if err := policy.SetExpires(expires); err != nil {
		return Grant{}, err
	}
	if err := policy.SetContentType(mime); err != nil {
		return Grant{}, err
	}
	if err := policy.SetContentLengthRange(1, maxBytes); err != nil {
		return Grant{}, err
	}
	endpoint, fields, err := s.Signer.PresignedPostPolicy(ctx, policy)
	if err != nil {
		return Grant{}, err
	}
	err = storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		if err := lockActor(ctx, tx, owner); err != nil {
			return err
		}
		var pending int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM media_upload WHERE user_id=? AND status=0 AND expires_at>UTC_TIMESTAMP(6)", owner).Scan(&pending); err != nil {
			return err
		}
		if pending >= 10 {
			return account.RateLimited
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO media_upload(upload_id,user_id,purpose,session_id,pending_key,public_url,content_type,max_bytes,expires_at) VALUES(?,?,?,?,?,?,?,?,?)", id, owner, purpose, sid, pendingKey, public, mime, maxBytes, expires)
		return err
	})
	if err != nil {
		return Grant{}, err
	}
	return Grant{strconv.FormatInt(id, 10), endpoint.String(), "POST", fields, public, 300}, nil
}
func completed(u Upload) Completed {
	return Completed{strconv.FormatInt(u.ID, 10), u.URL, u.MIME, u.Size}
}
func (s *Service) Complete(ctx context.Context, owner, id int64) (Completed, error) {
	u, err := s.record(ctx, id)
	if err != nil {
		return Completed{}, err
	}
	if u.Owner != owner {
		return Completed{}, account.Forbidden
	}
	if u.Status == 1 {
		return completed(u), nil
	}
	if !u.Expires.After(time.Now().UTC()) {
		return Completed{}, account.Invalid
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return Completed{}, ctx.Err()
	}
	object, err := s.Client.GetObject(ctx, s.Config.Bucket, u.PendingKey, minio.GetObjectOptions{})
	if err != nil {
		return Completed{}, NotFound
	}
	defer object.Close()
	data, err := io.ReadAll(io.LimitReader(object, u.MaxBytes+1))
	if err != nil {
		return Completed{}, NotFound
	}
	if len(data) == 0 || int64(len(data)) > u.MaxBytes {
		return Completed{}, account.Invalid
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 {
		return Completed{}, account.Invalid
	}
	maxPixels := int64(16 * 1024 * 1024)
	if u.Purpose == "avatar" {
		maxPixels = 4 * 1024 * 1024
	}
	if int64(config.Width) > maxPixels/int64(config.Height) {
		return Completed{}, account.Invalid
	}
	actual := map[string]string{"png": "image/png", "jpeg": "image/jpeg", "gif": "image/gif"}[format]
	if actual == "" || actual != u.MIME {
		return Completed{}, account.Invalid
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return Completed{}, account.Invalid
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	key := fmt.Sprintf("objects/%d/%d/%s", owner, id, hash)
	if _, err := s.Client.PutObject(ctx, s.Config.Bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{ContentType: actual}); err != nil {
		return Completed{}, err
	}
	err = storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		if err := lockActor(ctx, tx, owner); err != nil {
			return err
		}
		var status int
		var expires time.Time
		if err := tx.QueryRowContext(ctx, "SELECT status,expires_at FROM media_upload WHERE upload_id=? AND user_id=? FOR UPDATE", id, owner).Scan(&status, &expires); err != nil {
			return err
		}
		if status == 1 {
			return nil
		}
		if !expires.After(time.Now().UTC()) {
			return account.Invalid
		}
		_, err := tx.ExecContext(ctx, "UPDATE media_upload SET status=1,final_key=?,content_type=?,size_bytes=?,sha256=? WHERE upload_id=?", key, actual, len(data), hash, id)
		return err
	})
	if err != nil {
		return Completed{}, err
	}
	u, err = s.record(ctx, id)
	if err != nil {
		return Completed{}, err
	}
	s.Client.RemoveObject(ctx, s.Config.Bucket, u.PendingKey, minio.RemoveObjectOptions{})
	return completed(u), nil
}
func lockActor(ctx context.Context, tx *sql.Tx, owner int64) error {
	var state, deleted int
	err := tx.QueryRowContext(ctx, "SELECT state,is_delete FROM user WHERE user_id=? FOR UPDATE", owner).Scan(&state, &deleted)
	if err != nil {
		return err
	}
	if state != 0 || deleted != 0 {
		return account.Forbidden
	}
	if id, err := account.Current(ctx); err == nil {
		if id.UserID != owner {
			return account.Forbidden
		}
		return account.CheckIdentityIn(ctx, tx, id, true)
	}
	return nil
}
func (s *Service) SetAvatar(ctx context.Context, owner, id int64) error {
	if _, err := s.Complete(ctx, owner, id); err != nil {
		return err
	}
	return storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		if err := lockActor(ctx, tx, owner); err != nil {
			return err
		}
		var uri string
		err := tx.QueryRowContext(ctx, "SELECT public_url FROM media_upload WHERE upload_id=? AND user_id=? AND status=1 AND purpose='avatar'", id, owner).Scan(&uri)
		if err == sql.ErrNoRows {
			return account.Invalid
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE user SET avatar=? WHERE user_id=?", uri, owner)
		return err
	})
}
func (s *Service) IDFromURL(value string) (int64, error) {
	prefix := s.Config.BaseURL + "/api/media/"
	if !strings.HasPrefix(value, prefix) {
		return 0, account.Invalid
	}
	id, err := account.ParseUserID(strings.TrimPrefix(value, prefix))
	if err != nil || id <= 0 {
		return 0, account.Invalid
	}
	return id, nil
}
func (s *Service) AuthorizeRead(ctx context.Context, actor, id int64) (Upload, error) {
	u, err := s.record(ctx, id)
	if err != nil {
		return Upload{}, err
	}
	if u.Status != 1 {
		return Upload{}, NotFound
	}
	if u.Purpose == "chat" {
		if actor <= 0 || s.Access == nil {
			return Upload{}, account.Unauthorized
		}
		if err := s.Access(ctx, actor, u.SessionID); err != nil {
			return Upload{}, err
		}
		if actor != u.Owner {
			var visible int
			err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM message m JOIN message_index i ON i.message_id=m.message_id
				LEFT JOIN session_read_state r ON r.user_id=? AND r.session_id=i.session_id
				WHERE m.session_id=? AND m.type=1 AND m.content=? AND i.seq>=COALESCE(r.joined_seq,0)`, actor, u.SessionID, u.URL).Scan(&visible)
			if err != nil {
				return Upload{}, err
			}
			if visible == 0 {
				return Upload{}, account.Forbidden
			}
		}
	}
	return u, nil
}
func (s *Service) DownloadURL(ctx context.Context, actor, id int64) (string, error) {
	u, err := s.AuthorizeRead(ctx, actor, id)
	if err != nil {
		return "", err
	}
	signed, err := s.Signer.PresignedGetObject(ctx, s.Config.Bucket, u.FinalKey, time.Minute, url.Values{"response-content-type": []string{u.MIME}})
	if err != nil {
		return "", err
	}
	return signed.String(), nil
}
func (s *Service) Serve(w http.ResponseWriter, r *http.Request, id, actor int64) error {
	u, err := s.AuthorizeRead(r.Context(), actor, id)
	if err != nil {
		return err
	}
	object, err := s.Client.GetObject(r.Context(), s.Config.Bucket, u.FinalKey, minio.GetObjectOptions{})
	if err != nil {
		return err
	}
	defer object.Close()
	info, err := object.Stat()
	if err != nil {
		return NotFound
	}
	w.Header().Set("Content-Type", u.MIME)
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=60")
	_, err = io.Copy(w, object)
	if err != nil {
		slog.WarnContext(r.Context(), "media stream interrupted", "error", err)
	}
	return nil
}

// ValidateReference only reads ownership metadata, so sending a chat image does
// not depend on object-store availability or accept arbitrary external URLs.
func ValidateReference(ctx context.Context, executor storage.Executor, actor, sid int64, value string) error {
	var owner, session int64
	var status int
	var purpose string
	err := executor.QueryRowContext(ctx, "SELECT user_id,session_id,status,purpose FROM media_upload WHERE public_url=?", value).Scan(&owner, &session, &status, &purpose)
	if err == sql.ErrNoRows {
		return account.Invalid
	}
	if err != nil {
		return err
	}
	if owner != actor || session != sid || status != 1 || purpose != "chat" {
		return account.Forbidden
	}
	return nil
}
