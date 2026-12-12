package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"backend/common/authhttp"
	"backend/common/social"
	offline "backend/service/offline/api/server"
	userapi "backend/service/user/api/server"
	userrpc "backend/service/user/rpc/server"
	"backend/service/user/rpc/user"
	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/rest"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestIntegrationGroupAndNotificationHTTP(t *testing.T) {
	f := newFixture(t)
	a, b, c := f.Users[0], f.Users[1], f.Users[2]
	befriend(t, f, a.ID, c.ID)
	authhttp.InstallErrorHandler()
	var config rest.RestConf
	if err := conf.FillDefault(&config); err != nil {
		t.Fatal(err)
	}
	config.Name = "group-http-integration"
	config.Port = 18104
	config.Host = "127.0.0.1"
	handler, err := userapi.Handler(config, f.Accounts, f.Social)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(handler)
	defer api.Close()
	config.Name = "notification-http-integration"
	config.Port = 18101
	offlineHandler, err := offline.Handler(config, f.Accounts, f.Messages)
	if err != nil {
		t.Fatal(err)
	}
	offlineAPI := httptest.NewServer(offlineHandler)
	defer offlineAPI.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	call := func(base, method, path, token string, payload any, want int) []byte {
		t.Helper()
		var body io.Reader
		if payload != nil {
			data, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			body = bytes.NewReader(data)
		}
		req, err := http.NewRequest(method, base+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != want {
			var problem authhttp.ErrorResponse
			json.Unmarshal(data, &problem)
			t.Fatalf("%s %s: HTTP %d want %d; %s", method, path, response.StatusCode, want, problem.Message)
		}
		return data
	}
	bID, cID, aID := strconv.FormatInt(b.ID, 10), strconv.FormatInt(c.ID, 10), strconv.FormatInt(a.ID, 10)
	call(api.URL, "POST", "/api/group", a.Token, map[string]any{"creatorId": bID, "memberIds": []string{bID}}, 403)
	data := call(api.URL, "POST", "/api/group", a.Token, map[string]any{"memberIds": []string{bID}, "name": "HTTP group", "clientRequestId": "http-create"}, 200)
	var created social.GroupCreated
	if err := json.Unmarshal(data, &created); err != nil || created.SessionID == "" {
		t.Fatal("missing group result", err)
	}
	sid := created.SessionID
	call(api.URL, "GET", "/api/group/"+sid+"/members", c.Token, nil, 403)
	call(api.URL, "GET", "/api/group/"+sid+"/members?pageSize=101", a.Token, nil, 400)
	call(api.URL, "GET", "/api/group/"+sid+"/members", a.Token, nil, 200)
	call(api.URL, "GET", "/api/group/"+sid+"/count", a.Token, nil, 200)
	call(api.URL, "GET", "/api/group/user/"+aID, a.Token, nil, 200)
	call(api.URL, "GET", "/api/group/user/"+aID, b.Token, nil, 403)
	call(api.URL, "POST", "/api/group/invite", b.Token, map[string]any{"sessionId": sid, "inviteeIds": []string{cID}}, 403)
	call(api.URL, "POST", "/api/group/invite", a.Token, map[string]any{"sessionId": sid, "inviteeIds": []string{cID}}, 200)
	call(api.URL, "POST", "/api/group/role", b.Token, map[string]any{"sessionId": sid, "targetUserId": cID, "role": 1}, 403)
	call(api.URL, "POST", "/api/group/role", a.Token, map[string]any{"sessionId": sid, "targetUserId": bID, "role": 1}, 200)
	call(api.URL, "POST", "/api/group/rename", b.Token, map[string]string{"sessionId": sid, "name": "Renamed by admin"}, 200)
	call(api.URL, "POST", "/api/group/kick", b.Token, map[string]any{"sessionId": sid, "memberIds": []string{cID}}, 200)
	call(api.URL, "GET", "/api/group/"+sid+"/members", c.Token, nil, 403)
	call(api.URL, "POST", "/api/group/invite", a.Token, map[string]any{"sessionId": sid, "inviteeIds": []string{cID}}, 200)
	call(api.URL, "POST", "/api/group/transfer", a.Token, map[string]string{"sessionId": sid, "newOwnerId": bID}, 200)
	call(api.URL, "POST", "/api/group/exit", b.Token, map[string]string{"sessionId": sid}, 409)
	call(api.URL, "POST", "/api/group/exit", a.Token, map[string]string{"sessionId": sid}, 200)
	call(api.URL, "POST", "/api/group/dissolve", a.Token, map[string]string{"sessionId": sid}, 403)
	call(api.URL, "POST", "/api/group/dissolve", b.Token, map[string]string{"sessionId": sid}, 200)
	path := "/api/offline/notification/" + bID
	call(offlineAPI.URL, "GET", path+"/unread", "", nil, 401)
	call(offlineAPI.URL, "GET", path+"/unread", a.Token, nil, 403)
	data = call(offlineAPI.URL, "GET", path+"/unread", b.Token, nil, 200)
	var page struct {
		List []struct {
			ID      string          `json:"id"`
			Content json.RawMessage `json:"content"`
		}
	}
	if err := json.Unmarshal(data, &page); err != nil || len(page.List) < 2 || len(page.List[0].Content) == 0 || page.List[0].Content[0] != '{' {
		t.Fatal("notification JSON content was not preserved", err)
	}
	call(offlineAPI.URL, "GET", path+"/unread/count", b.Token, nil, 200)
	call(offlineAPI.URL, "POST", path+"/read/"+page.List[0].ID, b.Token, nil, 200)
	call(offlineAPI.URL, "POST", path+"/read/batch", b.Token, map[string]any{"notificationIds": []string{page.List[1].ID}}, 200)
	// All-read deliberately has no notificationId field in its request.
	call(offlineAPI.URL, "POST", path+"/read/all", b.Token, nil, 200)
	data = call(offlineAPI.URL, "GET", path+"/unread/count", b.Token, nil, 200)
	var count struct{ Count int }
	if err := json.Unmarshal(data, &count); err != nil || count.Count != 0 {
		t.Fatal("HTTP mark-all failed", err)
	}
}

func TestIntegrationAuthenticatedUserRPC(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	a, b, c := f.Users[0].ID, f.Users[1].ID, f.Users[2].ID
	created, err := f.Social.CreateGroup(ctx, a, []int64{b}, "RPC group", "rpc-create")
	if err != nil {
		t.Fatal(err)
	}
	sid, err := strconv.ParseInt(created.SessionID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("r", 32)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer(grpc.UnaryInterceptor(userrpc.Authorize(secret)))
	userrpc.Register(server, f.DB)
	go server.Serve(listener)
	defer server.Stop()
	connection, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	client := user.NewUserRpcClient(connection)
	if _, err := client.GetUserInfo(ctx, &user.UserIdReq{UserId: a}); status.Code(err) != codes.Unauthenticated {
		t.Fatal("RPC accepted unauthenticated access", err)
	}
	wrong := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+strings.Repeat("w", 32))
	if _, err := client.GetUserInfo(wrong, &user.UserIdReq{UserId: a}); status.Code(err) != codes.Unauthenticated {
		t.Fatal("RPC accepted wrong service key", err)
	}
	authorized := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+secret)
	health, err := client.Health(authorized, &user.HealthRequest{})
	if err != nil || health.Status != "ok" {
		t.Fatal("RPC health failed", err)
	}
	info, err := client.GetUserInfo(authorized, &user.UserIdReq{UserId: a})
	if err != nil || info.UserId != a || info.Nickname == "" {
		t.Fatal("RPC user info failed", err)
	}
	batch, err := client.BatchGetUserInfos(authorized, &user.BatchGetUserInfosReq{UserIds: []int64{a, b, a}})
	if err != nil || len(batch.Users) != 2 {
		t.Fatal("RPC batch failed", err)
	}
	if _, err := client.GetUserInfo(authorized, &user.UserIdReq{UserId: 999}); status.Code(err) != codes.NotFound {
		t.Fatal("missing RPC user not reported", err)
	}
	if _, err := client.BatchGetUserInfos(authorized, &user.BatchGetUserInfosReq{UserIds: []int64{0}}); status.Code(err) != codes.InvalidArgument {
		t.Fatal("RPC accepted invalid IDs", err)
	}
	members, err := client.GetGroupMemberIds(authorized, &user.SessionIdReq{SessionId: sid})
	if err != nil || len(members.UserIds) != 2 {
		t.Fatal("RPC group IDs failed", err)
	}
	role, err := client.GetUserSessionRole(authorized, &user.UserSessionRoleReq{SessionId: sid, UserId: a})
	if err != nil || role.Role != 0 {
		t.Fatal("RPC group role failed", err)
	}
	if _, err := client.GetUserSessionRole(authorized, &user.UserSessionRoleReq{SessionId: sid, UserId: c}); status.Code(err) != codes.PermissionDenied {
		t.Fatal("RPC outsider role accepted", err)
	}
	allowed, err := client.ValidateSingleMessage(authorized, &user.ValidateSingleMessageReq{SenderId: a, ReceiverId: b, SessionId: f.SessionID})
	if err != nil || !allowed.Allowed {
		t.Fatal("RPC direct validation failed", err)
	}
	allowed, err = client.ValidateSingleMessage(authorized, &user.ValidateSingleMessageReq{SenderId: a, ReceiverId: b, SessionId: sid})
	if err != nil || allowed.Allowed {
		t.Fatal("RPC accepted wrong direct session", err)
	}
	allowed, err = client.ValidateGroupMessage(authorized, &user.ValidateGroupMessageReq{SenderId: a, SessionId: sid})
	if err != nil || !allowed.Allowed {
		t.Fatal("RPC group validation failed", err)
	}
	allowed, err = client.ValidateGroupMessage(authorized, &user.ValidateGroupMessageReq{SenderId: c, SessionId: sid})
	if err != nil || allowed.Allowed {
		t.Fatal("RPC outsider group send accepted", err)
	}
	allowed, err = client.ValidateGroupMessage(authorized, &user.ValidateGroupMessageReq{SenderId: a, SessionId: f.SessionID})
	if err != nil || allowed.Allowed {
		t.Fatal("RPC used direct session as group", err)
	}
	if err := f.Social.SetRelation(ctx, b, a, 1); err != nil {
		t.Fatal(err)
	}
	allowed, err = client.ValidateSingleMessage(authorized, &user.ValidateSingleMessageReq{SenderId: a, ReceiverId: b, SessionId: f.SessionID})
	if err != nil || allowed.Allowed {
		t.Fatal("RPC cache ignored new block", err)
	}
}
