package integration_test

import (
	"backend/common/account"
	"backend/common/authhttp"
	"backend/common/media"
	"backend/common/messaging"
	"backend/common/storage"
	"backend/common/wallet"
	userapi "backend/service/user/api/server"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/minio/minio-go/v7"
	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/rest"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestIntegrationWalletAtomicityAndConcurrency(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := f.Users[0].ID
	apply := func(amount int64, kind int, key string) error {
		return storage.WithinTx(ctx, f.DB, func(tx *sql.Tx) error { return wallet.ApplyTx(ctx, tx, id, amount, kind, id, key) })
	}
	var wg sync.WaitGroup
	failures := make(chan error, 25)
	for i := 0; i < 25; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); failures <- apply(100000, wallet.Registration, "register-once") }()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	assertError(t, apply(99999, wallet.Registration, "register-once"), wallet.OperationConflict)
	forced := errors.New("rollback")
	err := storage.WithinTx(ctx, f.DB, func(tx *sql.Tx) error {
		if err := wallet.ApplyTx(ctx, tx, id, -100, wallet.Send, id, "rollback"); err != nil {
			return err
		}
		return forced
	})
	assertError(t, err, forced)
	outcomes := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(n int) { defer wg.Done(); outcomes <- apply(-20000, wallet.Send, fmt.Sprintf("spend:%d", n)) }(i)
	}
	wg.Wait()
	close(outcomes)
	paid, denied := 0, 0
	for err := range outcomes {
		if err == nil {
			paid++
		} else if errors.Is(err, wallet.Insufficient) {
			denied++
		} else {
			t.Fatal(err)
		}
	}
	if paid != 5 || denied != 5 {
		t.Fatalf("overspend guard: paid=%d denied=%d", paid, denied)
	}
	service := &wallet.Service{DB: f.DB}
	balance, err := service.Balance(ctx, id)
	if err != nil || balance.BalanceFen != "0" || balance.Balance != "0.00" {
		t.Fatal("incorrect balance", balance, err)
	}
	entries, err := service.Entries(ctx, id, 1, 100)
	if err != nil || entries.Total != 6 {
		t.Fatal("journal not atomic/idempotent", entries, err)
	}
	var sum int64
	for _, e := range entries.List {
		n, e := strconv.ParseInt(e.AmountFen, 10, 64)
		if e != nil {
			t.Fatal(e)
		}
		sum += n
	}
	if sum != 0 {
		t.Fatal("journal does not reconcile", sum)
	}
	if wallet.Format(-9223372036854775808) != "-92233720368547758.08" {
		t.Fatal("format overflow")
	}
}

func testMedia(t *testing.T, f *fixture) *media.Service {
	t.Helper()
	endpoint := os.Getenv("MINIO_TEST_ENDPOINT")
	if endpoint == "" {
		t.Skip("MINIO_TEST_ENDPOINT required")
	}
	service, err := media.New(context.Background(), f.DB, media.Config{Endpoint: endpoint, AccessKey: os.Getenv("MINIO_ACCESS_KEY"), SecretKey: os.Getenv("MINIO_SECRET_KEY"), Bucket: "infinitechat-test", BaseURL: "http://127.0.0.1:8104"})
	if err != nil {
		t.Fatal(err)
	}
	service.Access = func(ctx context.Context, actor, sid int64) error {
		_, _, err := f.Messages.CanRead(ctx, f.DB, actor, sid)
		return err
	}
	rules, err := service.Client.GetBucketLifecycle(context.Background(), service.Config.Bucket)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rule := range rules.Rules {
		if rule.ID == "infinitechat-pending-uploads" && rule.Status == "Enabled" && rule.RuleFilter.Prefix == "pending/" && rule.Expiration.Days == 1 {
			found = true
		}
	}
	if !found {
		t.Fatal("pending object cleanup policy missing")
	}
	t.Cleanup(func() {
		ctx := context.Background()
		for _, u := range f.Users {
			for _, prefix := range []string{fmt.Sprintf("pending/%d/", u.ID), fmt.Sprintf("objects/%d/", u.ID)} {
				for object := range service.Client.ListObjects(ctx, service.Config.Bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
					if object.Err != nil {
						t.Error(object.Err)
						continue
					}
					if err := service.Client.RemoveObject(ctx, service.Config.Bucket, object.Key, minio.RemoveObjectOptions{}); err != nil {
						t.Error(err)
					}
				}
			}
		}
	})
	return service
}
func pngImage(t *testing.T, c color.Color) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 2, 2))
	im.Set(0, 0, c)
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func postImage(t *testing.T, g media.Grant, data []byte) int {
	t.Helper()
	var b bytes.Buffer
	writer := multipart.NewWriter(&b)
	for k, v := range g.UploadFields {
		if err := writer.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	part, err := writer.CreateFormFile("file", "image.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(g.UploadURL, writer.FormDataContentType(), &b)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}
func TestIntegrationMediaAndWalletHTTP(t *testing.T) {
	f := newFixture(t)
	m := testMedia(t, f)
	ctx := context.Background()
	a, b, c := f.Users[0], f.Users[1], f.Users[2]
	authhttp.InstallErrorHandler()
	var config rest.RestConf
	if err := conf.FillDefault(&config); err != nil {
		t.Fatal(err)
	}
	config.Name = "media-wallet-test"
	config.Host = "127.0.0.1"
	config.Port = 18104
	handler, err := userapi.Handler(config, f.Accounts, f.Social, m)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	client := &http.Client{Timeout: 10 * time.Second}
	call := func(method, path, token string, body any, want int) []byte {
		t.Helper()
		var input io.Reader
		if body != nil {
			data, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			input = bytes.NewReader(data)
		}
		req, err := http.NewRequest(method, server.URL+path, input)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Fatalf("%s %s: got %d want %d", method, path, resp.StatusCode, want)
		}
		return data
	}
	grant := func(purpose string, sid int64) media.Grant {
		t.Helper()
		q := url.Values{"fileName": {"头像.png"}, "purpose": {purpose}}
		if sid > 0 {
			q.Set("sessionId", strconv.FormatInt(sid, 10))
		}
		data := call("GET", "/api/user/uploadUrl?"+q.Encode(), a.Token, nil, 200)
		var g media.Grant
		if err := json.Unmarshal(data, &g); err != nil {
			t.Fatal(err)
		}
		if g.UploadMethod != "POST" || g.UploadID == "" {
			t.Fatal("missing bounded upload policy")
		}
		return g
	}
	aID, bID := strconv.FormatInt(a.ID, 10), strconv.FormatInt(b.ID, 10)
	call("GET", "/api/user/balance/"+aID, "", nil, 401)
	call("GET", "/api/user/balance/"+bID, a.Token, nil, 403)
	call("GET", "/api/user/balanceDetail/"+bID, a.Token, nil, 403)
	call("GET", "/api/user/balanceDetail/"+aID+"?pageSize=101", a.Token, nil, 400)
	data := call("GET", "/api/user/balance/"+aID, a.Token, nil, 200)
	var balance wallet.Balance
	json.Unmarshal(data, &balance)
	if balance.BalanceFen != "0" {
		t.Fatal("bad balance response")
	}
	g := grant("avatar", 0)
	upload, _ := strconv.ParseInt(g.UploadID, 10, 64)
	image1 := pngImage(t, color.White)
	if status := postImage(t, g, image1); status != 204 {
		t.Fatal("S3 POST failed", status)
	}
	call("POST", "/api/user/upload/complete", b.Token, map[string]string{"uploadId": g.UploadID}, 403)
	call("POST", "/api/user/update/avatar", a.Token, map[string]string{"userId": bID, "uploadId": g.UploadID}, 403)
	call("POST", "/api/user/update/avatar", a.Token, map[string]string{"uri": "https://untrusted.example/avatar.png"}, 400)
	call("POST", "/api/user/update/avatar", a.Token, map[string]string{"uploadId": g.UploadID}, 200)
	call("POST", "/api/user/upload/complete", a.Token, map[string]string{"uploadId": g.UploadID}, 200)
	user, err := f.Accounts.GetUser(ctx, a.ID)
	if err != nil || user.Avatar != g.DownloadURL {
		t.Fatal("avatar not persisted", err)
	}
	path := "/api/media/" + g.UploadID
	if got := call("GET", path, "", nil, 200); !bytes.Equal(got, image1) {
		t.Fatal("published image mismatch")
	}
	if status := postImage(t, g, pngImage(t, color.Black)); status != 204 {
		t.Fatal("policy replay test failed", status)
	}
	call("POST", "/api/user/upload/complete", a.Token, map[string]string{"uploadId": g.UploadID}, 200)
	if got := call("GET", path, "", nil, 200); !bytes.Equal(got, image1) {
		t.Fatal("replayed policy changed published image")
	}
	signed, err := m.DownloadURL(ctx, a.ID, upload)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Get(signed)
	if err != nil {
		t.Fatal(err)
	}
	signedData, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || !bytes.Equal(signedData, image1) {
		t.Fatal("signed GET failed", err)
	}
	bad := grant("avatar", 0)
	if postImage(t, bad, []byte("not an image")) != 204 {
		t.Fatal("fixture upload failed")
	}
	call("POST", "/api/user/upload/complete", a.Token, map[string]string{"uploadId": bad.UploadID}, 400)
	oversized := grant("avatar", 0)
	if status := postImage(t, oversized, make([]byte, (2<<20)+1)); status < 400 {
		t.Fatal("S3 accepted oversized policy")
	}
	chat := grant("chat", f.SessionID)
	if postImage(t, chat, image1) != 204 {
		t.Fatal("chat upload failed")
	}
	call("POST", "/api/user/upload/complete", a.Token, map[string]string{"uploadId": chat.UploadID}, 200)
	call("GET", "/api/media/"+chat.UploadID, "", nil, 401)
	call("GET", "/api/media/"+chat.UploadID, b.Token, nil, 403)
	req := f.request("image-message", chat.DownloadURL)
	req.Type = 1
	if _, err := f.Messages.Send(ctx, a.ID, req); err != nil {
		t.Fatal(err)
	}
	call("GET", "/api/media/"+chat.UploadID, b.Token, nil, 200)
	call("GET", "/api/media/"+chat.UploadID, c.Token, nil, 403)
	call("POST", "/api/user/update/avatar", a.Token, map[string]string{"uploadId": chat.UploadID}, 400)
	forged := f.request("external-image", "https://untrusted.example/image.png")
	forged.Type = 1
	_, err = f.Messages.Send(ctx, a.ID, forged)
	assertError(t, err, account.Invalid)
	swapped := f.request("avatar-as-chat", g.DownloadURL)
	swapped.Type = 1
	_, err = f.Messages.Send(ctx, a.ID, swapped)
	assertError(t, err, account.Forbidden)
	reverse := messaging.Request{SessionID: messaging.ID(f.SessionID), ReceiverID: new(messaging.ID(a.ID)), Type: 1, ClientMessageID: "stolen-image", Body: messaging.Body{Content: chat.DownloadURL}}
	_, err = f.Messages.Send(ctx, b.ID, reverse)
	assertError(t, err, account.Forbidden)
}

func TestIntegrationImageJoinBoundaryAndUploadLimits(t *testing.T) {
	f := newFixture(t)
	m := testMedia(t, f)
	ctx := context.Background()
	a, b, c := f.Users[0].ID, f.Users[1].ID, f.Users[2].ID
	created, err := f.Social.CreateGroup(ctx, a, []int64{b}, "Image boundary", "image-boundary")
	if err != nil {
		t.Fatal(err)
	}
	sid, err := strconv.ParseInt(created.SessionID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	imageData := pngImage(t, color.White)
	send := func(key string) int64 {
		t.Helper()
		g, err := m.Issue(ctx, a, "chat", "image/png", "image.png", sid, 0)
		if err != nil {
			t.Fatal(err)
		}
		if postImage(t, g, imageData) != 204 {
			t.Fatal("upload failed")
		}
		id, _ := strconv.ParseInt(g.UploadID, 10, 64)
		if _, err := m.Complete(ctx, a, id); err != nil {
			t.Fatal(err)
		}
		req := groupRequest(sid, key)
		req.Type = 1
		req.Body.Content = g.DownloadURL
		if _, err := f.Messages.Send(ctx, a, req); err != nil {
			t.Fatal(err)
		}
		return id
	}
	before := send("image-before-join")
	befriend(t, f, a, c)
	if _, err := f.Social.InviteGroup(ctx, a, sid, []int64{c}); err != nil {
		t.Fatal(err)
	}
	_, err = m.AuthorizeRead(ctx, c, before)
	assertError(t, err, account.Forbidden)
	after := send("image-after-join")
	if _, err := m.AuthorizeRead(ctx, c, after); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Social.KickGroup(ctx, a, sid, []int64{c}); err != nil {
		t.Fatal(err)
	}
	_, err = m.AuthorizeRead(ctx, c, after)
	assertError(t, err, account.Forbidden)
	if _, err := f.Social.InviteGroup(ctx, a, sid, []int64{c}); err != nil {
		t.Fatal(err)
	}
	_, err = m.AuthorizeRead(ctx, c, after)
	assertError(t, err, account.Forbidden)
	wrong, err := m.Issue(ctx, a, "avatar", "image/gif", "mismatch.gif", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if postImage(t, wrong, imageData) != 204 {
		t.Fatal("upload failed")
	}
	wrongID, _ := strconv.ParseInt(wrong.UploadID, 10, 64)
	_, err = m.Complete(ctx, a, wrongID)
	assertError(t, err, account.Invalid)
	if _, err := f.DB.Exec("UPDATE media_upload SET expires_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE upload_id=?", wrongID); err != nil {
		t.Fatal(err)
	}
	_, err = m.Complete(ctx, a, wrongID)
	assertError(t, err, account.Invalid)
	var wg sync.WaitGroup
	results := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := m.Issue(ctx, b, "avatar", "image/png", "image.png", 0, 0)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	accepted, rejected := 0, 0
	for err := range results {
		if err == nil {
			accepted++
		} else if errors.Is(err, account.RateLimited) {
			rejected++
		} else {
			t.Fatal(err)
		}
	}
	if accepted != 10 || rejected != 10 {
		t.Fatalf("concurrent policy limit bypassed: %d accepted %d rejected", accepted, rejected)
	}
}
