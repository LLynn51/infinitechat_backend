package main

import (
	"backend/common/messaging"
	"backend/common/realtime"
	"bytes"
	"encoding/json"
	"fmt"
	ws "github.com/gorilla/websocket"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

func (r *runner) call(method, path, token string, payload any, want int) ([]byte, error) {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequest(method, r.base+path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := r.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%s %s transport failed", method, path)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode != want {
		return nil, fmt.Errorf("%s %s returned %d, expected %d", method, path, response.StatusCode, want)
	}
	return data, nil
}
func (r *runner) json(method, path, token string, payload, out any) error {
	data, err := r.call(method, path, token, payload, 200)
	if err != nil {
		return err
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}
func (r *runner) code(account, purpose string) (string, error) {
	list := func() (map[string]string, error) {
		response, err := r.client.Get(r.mail + "/api/v1/search?query=" + url.QueryEscape("to:"+account))
		if err != nil {
			return nil, fmt.Errorf("Mailpit search failed")
		}
		defer response.Body.Close()
		var page struct {
			Messages []struct{ ID, Subject string }
		}
		if err := json.NewDecoder(response.Body).Decode(&page); err != nil {
			return nil, err
		}
		out := map[string]string{}
		for _, m := range page.Messages {
			out[m.ID] = m.Subject
		}
		return out, nil
	}
	before, err := list()
	if err != nil {
		return "", err
	}
	if _, err := r.call("GET", "/api/user/sendCaptcha?account="+url.QueryEscape(account)+"&purpose="+purpose, "", nil, 200); err != nil {
		return "", err
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		after, err := list()
		if err != nil {
			return "", err
		}
		for identifier, subject := range after {
			if _, ok := before[identifier]; ok || !strings.Contains(subject, "("+purpose+")") {
				continue
			}
			response, err := r.client.Get(r.mail + "/api/v1/message/" + identifier)
			if err != nil {
				return "", fmt.Errorf("Mailpit message read failed")
			}
			var message struct{ Text string }
			err = json.NewDecoder(response.Body).Decode(&message)
			response.Body.Close()
			if err != nil {
				return "", err
			}
			match := regexp.MustCompile("code is ([0-9]{6})").FindStringSubmatch(message.Text)
			if len(match) != 2 {
				return "", fmt.Errorf("verification code missing")
			}
			r.mailIDs = append(r.mailIDs, identifier)
			return match[1], nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return "", fmt.Errorf("verification delivery timed out")
}
func (r *runner) dial(user login, ticket bool) (*ws.Conn, error) {
	address := user.WSURL
	if address == "" {
		address = "ws" + strings.TrimPrefix(r.base, "http") + "/ws/chat"
	}
	if !localURL(address) {
		return nil, fmt.Errorf("acceptance WS endpoint must be loopback")
	}
	header := http.Header{}
	if ticket {
		var issued struct {
			Ticket string `json:"ticket"`
		}
		if err := r.json("POST", "/api/user/ws/ticket", user.Token, nil, &issued); err != nil {
			return nil, err
		}
		address += "?ticket=" + url.QueryEscape(issued.Ticket)
	} else {
		header.Set("Authorization", "Bearer "+user.Token)
	}
	conn, _, err := ws.DefaultDialer.Dial(address, header)
	if err != nil {
		return nil, fmt.Errorf("WS connection failed")
	}
	if _, err := frame(conn, "ready", ""); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}
func frame(conn *ws.Conn, event, key string) (realtime.Frame, error) {
	conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	for i := 0; i < 1000; i++ {
		var out realtime.Frame
		if err := conn.ReadJSON(&out); err != nil {
			return out, fmt.Errorf("WS %s delivery failed", event)
		}
		if out.Event == "error" && event != "error" {
			return out, fmt.Errorf("WS rejected message: code %d", out.Error.Code)
		}
		if out.Event == event && (key == "" || (out.Message != nil && out.Message.ClientMessageID == key) || (out.Ack != nil && out.Ack.ClientMessageID == key) || (out.Error != nil && out.Error.ClientMessageID == key)) {
			return out, nil
		}
	}
	return realtime.Frame{}, fmt.Errorf("WS frame not found")
}
func send(conn *ws.Conn, sid, receiver, key, content string, kind, sessionType int) error {
	session, err := id(sid)
	if err != nil {
		return err
	}
	request := messaging.Request{SessionID: messaging.ID(session), ClientMessageID: key, SessionType: sessionType, Type: kind, Body: messaging.Body{Content: content}}
	if receiver != "" {
		target, err := id(receiver)
		if err != nil {
			return err
		}
		value := messaging.ID(target)
		request.ReceiverID = &value
	}
	return conn.WriteJSON(request)
}
