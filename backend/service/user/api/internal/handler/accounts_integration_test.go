package handler_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"backend/common/account"
	"backend/common/authhttp"
	"backend/common/social"
	"backend/common/storage"
	"backend/internal/testkit"
	"backend/migrations"
	"backend/service/user/api/internal/config"
	"backend/service/user/api/internal/handler"
	"backend/service/user/api/internal/middleware"
	"backend/service/user/api/internal/svc"
	"backend/service/user/api/internal/types"
	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/router"
)

func TestIntegrationHTTPAccountsAndSMTP(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	mailAPI := os.Getenv("MAILPIT_TEST_URL")
	if dsn == "" || mailAPI == "" {
		t.Skip("MYSQL_TEST_DSN and MAILPIT_TEST_URL required")
	}
	ctx := context.Background()
	db, err := storage.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var schema string
	if err := db.QueryRow("SELECT DATABASE()").Scan(&schema); err != nil || !strings.HasSuffix(schema, "_test") {
		t.Fatal("test database must end in _test")
	}
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	const mailbox = "http@infinitechat.test"
	const peerMailbox = "http-peer@infinitechat.test"
	cleanup := func() {
		for _, value := range []string{mailbox, peerMailbox} {
			var id string
			if err := db.QueryRow("SELECT user_id FROM user WHERE email=?", value).Scan(&id); err == nil {
				hash := sha256.Sum256([]byte("friend-request:" + id))
				db.Exec("DELETE FROM auth_rate_limit WHERE limit_key=LOWER(HEX(?))", hash[:])
			}
		}
		if err := testkit.CleanUsers(ctx, db, mailbox, peerMailbox); err != nil {
			t.Error(err)
		}
		db.Exec("DELETE FROM verification_code WHERE account IN (?,?)", mailbox, peerMailbox)
		for _, key := range []string{"otp:" + mailbox, "password:" + mailbox, "otp:" + peerMailbox, "password:" + peerMailbox, "otp-ip:127.0.0.1", "login-ip:127.0.0.1"} {
			hash := sha256.Sum256([]byte(key))
			db.Exec("DELETE FROM auth_rate_limit WHERE limit_key=LOWER(HEX(?))", hash[:])
		}
	}
	cleanup()
	defer cleanup()
	service, err := account.New(db, account.Config{OTPSecret: strings.Repeat("h", 32), BcryptCost: 4, ResendInterval: time.Millisecond}, &account.Delivery{Config: account.DeliveryConfig{SMTPHost: "127.0.0.1", SMTPPort: 11025, SMTPFrom: "noreply@infinitechat.local"}})
	if err != nil {
		t.Fatal(err)
	}
	var c config.Config
	if err := conf.FillDefault(&c); err != nil {
		t.Fatal(err)
	}
	c.Name = "user-api-integration"
	c.DevServer.Enabled = false
	c.Host = "127.0.0.1"
	c.Port = 18104
	serviceContext := &svc.ServiceContext{Config: c, DB: db, Account: service, Social: &social.Service{DB: db}, Auth: middleware.NewAuthMiddleware(service).Handle}
	server, err := rest.NewServer(c.RestConf)
	if err != nil {
		t.Fatal(err)
	}
	handler.RegisterHandlers(server, serviceContext)
	routes := router.NewRouter()
	for _, route := range server.Routes() {
		if err := routes.Handle(route.Method, route.Path, authhttp.Guard(service)(route.Handler)); err != nil {
			t.Fatal(err)
		}
	}
	authhttp.InstallErrorHandler()
	httpServer := httptest.NewServer(routes)
	defer httpServer.Close()
	client := &http.Client{Timeout: 10 * time.Second}
	request := func(method, path, token string, payload any, want int) []byte {
		t.Helper()
		var body io.Reader
		if raw, ok := payload.(string); ok {
			body = strings.NewReader(raw)
		} else if payload != nil {
			data, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			body = bytes.NewReader(data)
		}
		req, err := http.NewRequest(method, httpServer.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		// A caller-controlled identity header must not substitute for a session.
		req.Header.Set("X-User-Id", "123")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			var failure authhttp.ErrorResponse
			json.Unmarshal(data, &failure)
			t.Fatalf("%s %s: status %d, want %d; code=%d message=%s", method, path, resp.StatusCode, want, failure.Code, failure.Message)
		}
		if resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("account response can be cached")
		}
		return data
	}
	mailIDs := []string{}
	defer func() {
		for _, id := range mailIDs {
			req, _ := http.NewRequest(http.MethodDelete, mailAPI+"/api/v1/message/"+id, nil)
			resp, err := client.Do(req)
			if err == nil {
				resp.Body.Close()
			}
		}
	}()
	listMail := func() map[string]string {
		t.Helper()
		resp, err := client.Get(mailAPI + "/api/v1/messages?limit=100")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var inbox struct {
			Messages []struct {
				ID      string `json:"ID"`
				Subject string `json:"Subject"`
				To      []struct {
					Address string `json:"Address"`
				} `json:"To"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&inbox); err != nil {
			t.Fatal(err)
		}
		result := map[string]string{}
		for _, msg := range inbox.Messages {
			for _, recipient := range msg.To {
				if recipient.Address == mailbox {
					result[msg.ID] = msg.Subject
				}
			}
		}
		return result
	}
	getCode := func(purpose string) string {
		t.Helper()
		before := listMail()
		request(http.MethodGet, "/api/user/sendCaptcha?account="+url.QueryEscape(mailbox)+"&purpose="+purpose, "", nil, 200)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			for id, subject := range listMail() {
				if _, seen := before[id]; seen || !strings.Contains(subject, "("+purpose+")") {
					continue
				}
				resp, err := client.Get(mailAPI + "/api/v1/message/" + id)
				if err != nil {
					t.Fatal(err)
				}
				var message struct{ Text string }
				err = json.NewDecoder(resp.Body).Decode(&message)
				resp.Body.Close()
				if err != nil {
					t.Fatal(err)
				}
				mailIDs = append(mailIDs, id)
				match := regexp.MustCompile(`code is ([0-9]{6})`).FindStringSubmatch(message.Text)
				if len(match) != 2 {
					t.Fatal("verification message missing code")
				}
				return match[1]
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("verification email not delivered")
		return ""
	}
	request(http.MethodGet, "/healthz", "", nil, 200)
	request(http.MethodGet, "/api/user/getUserInfo", "", nil, 401)
	request(http.MethodPost, "/api/user/register", "", "{broken", 400)
	code := getCode("register")
	data := request(http.MethodPost, "/api/user/register", "", map[string]string{"account": mailbox, "password": "HTTP-password-123", "confirmPassword": "HTTP-password-123", "nickname": "HTTP tester", "code": code}, 200)
	var login types.LoginResponse
	if err := json.Unmarshal(data, &login); err != nil {
		t.Fatal(err)
	}
	if login.UserId == "" || login.Token == "" {
		t.Fatal("missing login response")
	}
	request(http.MethodGet, "/api/user/getUserInfo?userId="+login.UserId, login.Token, nil, 200)
	request(http.MethodGet, "/api/user/getUserInfo?userId=1", login.Token, nil, 403)
	request(http.MethodGet, "/api/user/getUserInfo", login.RefreshToken, nil, 401)
	request(http.MethodPost, "/api/user/profile", login.Token, map[string]any{"nickname": "Updated", "description": "profile", "gender": 1}, 200)
	ticketData := request(http.MethodPost, "/api/user/ws/ticket", login.Token, nil, 200)
	var ticket types.WsTicketResponse
	if err := json.Unmarshal(ticketData, &ticket); err != nil || ticket.Ticket == "" || ticket.ExpiresIn != 30 {
		t.Fatal("missing one-use browser ticket", err)
	}
	verified, err := service.Authenticate(ctx, login.Token)
	if err != nil {
		t.Fatal(err)
	}
	ticketIdentity, err := service.ConsumeTicket(ctx, ticket.Ticket)
	if err != nil || ticketIdentity.UserID != verified.UserID || ticketIdentity.SessionID != verified.SessionID {
		t.Fatal("ticket did not bind the verified session", err)
	}
	if _, err := service.ConsumeTicket(ctx, ticket.Ticket); err == nil {
		t.Fatal("HTTP-issued browser ticket reused")
	}
	// A second fixed identity exercises all contact routes. Only the account
	// registration above needs SMTP; the peer uses the same tested bcrypt hash.
	peerID, err := account.NewID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO user(user_id,email,nickname,avatar,password) SELECT ?,?,'HTTP peer','',password FROM user WHERE user_id=?", peerID, peerMailbox, login.UserId); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO user_balance(user_id,balance) VALUES(?,0)", peerID); err != nil {
		t.Fatal(err)
	}
	peerData := request(http.MethodPost, "/api/user/loginPassword", "", map[string]string{"account": peerMailbox, "password": "HTTP-password-123"}, 200)
	var peer types.LoginResponse
	if err := json.Unmarshal(peerData, &peer); err != nil {
		t.Fatal(err)
	}
	actorPath := "/api/contact/" + login.UserId
	peerPath := "/api/contact/" + peer.UserId
	request(http.MethodGet, actorPath+"/user/search?keyword="+url.QueryEscape(peerMailbox), login.Token, nil, 200)
	request(http.MethodPost, peerPath+"/friend/"+login.UserId, login.Token, map[string]string{"msg": "spoof"}, 403)
	request(http.MethodPost, actorPath+"/friend/"+peer.UserId, login.Token, map[string]string{"msg": "hello"}, 200)
	request(http.MethodGet, peerPath+"/apply", peer.Token, nil, 200)
	countData := request(http.MethodGet, peerPath+"/applyCount", peer.Token, nil, 200)
	var unread types.CountResponse
	json.Unmarshal(countData, &unread)
	if unread.Count != 1 {
		t.Fatal("missing unread friend application")
	}
	request(http.MethodPost, peerPath+"/application/3", peer.Token, map[string]any{"receiveuserIds": []string{login.UserId}}, 200)
	decisionData := request(http.MethodPost, peerPath+"/application/1", peer.Token, map[string]any{"receiveuserIds": []string{login.UserId}}, 200)
	var decision types.FriendDecisionResponse
	if err := json.Unmarshal(decisionData, &decision); err != nil || len(decision.Sessions) != 1 {
		t.Fatal("friend approval did not return a session", err)
	}
	request(http.MethodGet, actorPath+"/friend", login.Token, nil, 200)
	request(http.MethodGet, actorPath+"/friend/"+peer.UserId, login.Token, nil, 200)
	request(http.MethodGet, actorPath+"/friend?pageNum=0", login.Token, nil, 400)
	request(http.MethodPost, actorPath+"/block/"+peer.UserId, login.Token, nil, 200)
	request(http.MethodDelete, actorPath+"/block/"+peer.UserId, login.Token, nil, 200)
	request(http.MethodDelete, actorPath+"/friend/"+peer.UserId, login.Token, nil, 200)
	data = request(http.MethodPost, "/api/user/auth/refresh", "", map[string]string{"refreshToken": login.RefreshToken}, 200)
	var rotated types.LoginResponse
	if err := json.Unmarshal(data, &rotated); err != nil {
		t.Fatal(err)
	}
	request(http.MethodGet, "/api/user/getUserInfo", login.Token, nil, 401)
	request(http.MethodGet, "/api/user/getUserInfo", rotated.Token, nil, 200)
	request(http.MethodPost, "/api/user/logout", rotated.Token, nil, 200)
	request(http.MethodGet, "/api/user/getUserInfo", rotated.Token, nil, 401)
	code = getCode("login")
	data = request(http.MethodPost, "/api/user/loginCode", "", map[string]string{"account": mailbox, "code": code}, 200)
	if err := json.Unmarshal(data, &login); err != nil {
		t.Fatal(err)
	}
	code = getCode("reset")
	request(http.MethodPost, "/api/user/updatePassword", "", map[string]string{"account": mailbox, "password": "HTTP-password-456", "confirmPassword": "HTTP-password-456", "code": code}, 200)
	request(http.MethodGet, "/api/user/getUserInfo", login.Token, nil, 401)
	request(http.MethodPost, "/api/user/loginPassword", "", map[string]string{"account": mailbox, "password": "HTTP-password-123"}, 401)
	request(http.MethodPost, "/api/user/loginPassword", "", map[string]string{"account": mailbox, "password": "HTTP-password-456"}, 200)
	request(http.MethodGet, "/api/user/sendCaptcha?account=invalid&purpose=register", "", nil, 400)
}
