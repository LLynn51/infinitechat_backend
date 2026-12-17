package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/url"
	"strconv"
	"strings"
)

func (r *runner) friends(a, b login) (string, error) {
	if err := r.json("POST", "/api/contact/"+a.ID+"/friend/"+b.ID, a.Token, map[string]string{"msg": "acceptance"}, nil); err != nil {
		return "", err
	}
	var decision struct {
		Sessions []struct {
			ID string `json:"sessionId"`
		}
	}
	if err := r.json("POST", "/api/contact/"+b.ID+"/application/1", b.Token, map[string]any{"receiveuserIds": []string{a.ID}}, &decision); err != nil {
		return "", err
	}
	if len(decision.Sessions) != 1 {
		return "", fmt.Errorf("accepted friendship has no session")
	}
	return decision.Sessions[0].ID, nil
}
func (r *runner) upload(actor login, purpose, sid string) (string, string, error) {
	query := url.Values{"fileName": {"acceptance.png"}, "mime": {"image/png"}, "purpose": {purpose}}
	if sid != "" {
		query.Set("sessionId", sid)
	}
	var grant struct {
		ID     string            `json:"uploadId"`
		URL    string            `json:"uploadUrl"`
		Fields map[string]string `json:"uploadFields"`
	}
	if err := r.json("GET", "/api/user/uploadUrl?"+query.Encode(), actor.Token, nil, &grant); err != nil {
		return "", "", err
	}
	if !localURL(grant.URL) {
		return "", "", fmt.Errorf("signed upload endpoint is not locally reachable")
	}
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		return "", "", err
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range grant.Fields {
		if err := writer.WriteField(key, value); err != nil {
			return "", "", err
		}
	}
	file, err := writer.CreateFormFile("file", "acceptance.png")
	if err != nil {
		return "", "", err
	}
	if _, err := file.Write(imageData.Bytes()); err != nil {
		return "", "", err
	}
	if err := writer.Close(); err != nil {
		return "", "", err
	}
	response, err := r.client.Post(grant.URL, writer.FormDataContentType(), &body)
	if err != nil {
		return "", "", fmt.Errorf("signed public upload endpoint failed")
	}
	io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if response.StatusCode != 204 {
		return "", "", fmt.Errorf("object upload returned %d", response.StatusCode)
	}
	var complete struct {
		URL string `json:"downloadUrl"`
	}
	if err := r.json("POST", "/api/user/upload/complete", actor.Token, map[string]string{"uploadId": grant.ID}, &complete); err != nil {
		return "", "", err
	}
	return grant.ID, complete.URL, nil
}
func (r *runner) balance(user login) (int64, error) {
	var out struct {
		Value string `json:"balanceFen"`
	}
	if err := r.json("GET", "/api/user/balance/"+user.ID, user.Token, nil, &out); err != nil {
		return 0, err
	}
	return strconv.ParseInt(out.Value, 10, 64)
}
func (r *runner) run() error {
	if _, err := r.call("GET", "/readyz", "", nil, 200); err != nil {
		return err
	}
	if _, err := r.call("GET", "/api/user/getUserInfo", "", nil, 401); err != nil {
		return err
	}
	for _, name := range []string{"chat-a@infinitechat.test", "chat-b@infinitechat.test", "chat-c@infinitechat.test"} {
		code, err := r.code(name, "register")
		if err != nil {
			return err
		}
		var user login
		if err := r.json("POST", "/api/user/register", "", map[string]string{"account": name, "password": r.password, "confirmPassword": r.password, "code": code, "nickname": "Container acceptance"}, &user); err != nil {
			return err
		}
		if _, err := id(user.ID); err != nil || user.Token == "" {
			return fmt.Errorf("registration did not return an exact identity")
		}
		r.users = append(r.users, user)
		balance, err := r.balance(user)
		if err != nil || balance != 100000 {
			return fmt.Errorf("registration balance not initialized")
		}
	}
	r.step("SMTP registration, exact identities and initial wallet credit")
	a, b, c := r.users[0], r.users[1], r.users[2]
	if err := r.json("POST", "/api/user/profile", a.Token, map[string]any{"nickname": "Acceptance updated", "description": "container lifecycle", "gender": 1}, nil); err != nil {
		return err
	}
	avatar, _, err := r.upload(a, "avatar", "")
	if err != nil {
		return err
	}
	if err := r.json("POST", "/api/user/update/avatar", a.Token, map[string]string{"uploadId": avatar}, nil); err != nil {
		return err
	}
	r.step("public presigned upload, validation and avatar update")
	sid, err := r.friends(a, b)
	if err != nil {
		return err
	}
	if _, err := r.friends(a, c); err != nil {
		return err
	}
	var bot struct {
		Session string `json:"sessionId"`
	}
	if err := r.json("GET", "/api/contact/"+a.ID+"/friend/123", a.Token, nil, &bot); err != nil || bot.Session == "" {
		return fmt.Errorf("onboarding bot relationship missing")
	}
	connA, err := r.dial(a, true)
	if err != nil {
		return err
	}
	defer connA.Close()
	connB, err := r.dial(b, false)
	if err != nil {
		return err
	}
	defer connB.Close()
	if err := send(connA, bot.Session, "123", "acceptance-help", "帮助", 0, 0); err != nil {
		return err
	}
	if _, err := frame(connA, "ack", "acceptance-help"); err != nil {
		return err
	}
	for i := 0; i < 2; i++ {
		if _, err := frame(connA, "message", ""); err != nil {
			return err
		}
	}
	if err := send(connA, sid, b.ID, "acceptance-direct-1", "durable direct", 0, 0); err != nil {
		return err
	}
	ack, err := frame(connA, "ack", "acceptance-direct-1")
	if err != nil || !ack.Ack.Durable {
		return fmt.Errorf("direct message not durable")
	}
	message, err := frame(connB, "message", "acceptance-direct-1")
	if err != nil || message.Message.MessageID != ack.Ack.MessageID {
		return fmt.Errorf("cross-node direct delivery differs")
	}
	r.step("onboarding reply, browser WS ticket and cross-node durable chat")
	_, imageURL, err := r.upload(a, "chat", sid)
	if err != nil {
		return err
	}
	if err := send(connA, sid, b.ID, "acceptance-image", imageURL, 1, 0); err != nil {
		return err
	}
	if _, err := frame(connA, "ack", "acceptance-image"); err != nil {
		return err
	}
	if _, err := frame(connB, "message", "acceptance-image"); err != nil {
		return err
	}
	if !strings.HasPrefix(imageURL, r.base+"/api/media/") {
		return fmt.Errorf("media URL does not use the configured Gateway")
	}
	mediaPath := strings.TrimPrefix(imageURL, r.base)
	if _, err := r.call("GET", mediaPath, b.Token, nil, 200); err != nil {
		return err
	}
	if _, err := r.call("GET", mediaPath, c.Token, nil, 403); err != nil {
		return err
	}
	r.step("chat image upload, push and recipient-only retrieval")
	if r.faults {
		connA, err = r.faultRecovery(connA, connB, a, b, sid)
		if err != nil {
			return err
		}
		defer connA.Close()
	}
	if err := r.groupsAndFunds(connA, connB, a, b, c); err != nil {
		return err
	}
	path := "/api/contact/" + a.ID
	if err := r.json("POST", path+"/block/"+b.ID, a.Token, nil, nil); err != nil {
		return err
	}
	if err := send(connA, sid, b.ID, "acceptance-blocked", "blocked", 0, 0); err != nil {
		return err
	}
	denied, err := frame(connA, "error", "acceptance-blocked")
	if err != nil || denied.Error.Code != 403 {
		return fmt.Errorf("blocked send was not rejected")
	}
	if err := r.json("DELETE", path+"/block/"+b.ID, a.Token, nil, nil); err != nil {
		return err
	}
	if err := r.json("DELETE", path+"/friend/"+b.ID, a.Token, nil, nil); err != nil {
		return err
	}
	restored, err := r.friends(a, b)
	if err != nil || restored != sid {
		return fmt.Errorf("re-added friend did not restore original session")
	}
	r.step("block enforcement, unblock, delete and session restoration")
	return r.authLifecycle(connA, a, c)
}
