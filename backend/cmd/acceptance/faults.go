package main

import (
	"context"
	"fmt"
	ws "github.com/gorilla/websocket"
	"os/exec"
	"strings"
	"time"
)

func docker(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("owned container operation failed")
	}
	return strings.TrimSpace(string(data)), nil
}
func ownedContainer(name string) error {
	if name != "infinitechat-realtime-a" && name != "infinitechat-kafka" {
		return fmt.Errorf("container fault target is not allowed")
	}
	project, err := docker("inspect", name, "--format", `{{ index .Config.Labels "com.docker.compose.project" }}`)
	if err != nil || project != "infinitechat-local" {
		return fmt.Errorf("container does not belong to this task")
	}
	return nil
}
func healthy(name string) error {
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		state, err := docker("inspect", name, "--format", `{{.State.Health.Status}}`)
		if err == nil && state == "healthy" {
			return nil
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf("container did not recover health")
}
func (r *runner) faultRecovery(connA, connB *ws.Conn, a, b login, sid string) (*ws.Conn, error) {
	if err := ownedContainer("infinitechat-realtime-a"); err != nil {
		return nil, err
	}
	if _, err := docker("restart", "infinitechat-realtime-a"); err != nil {
		return nil, err
	}
	if err := healthy("infinitechat-realtime-a"); err != nil {
		return nil, err
	}
	connA.Close()
	var replacement *ws.Conn
	var err error
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		replacement, err = r.dial(a, false)
		if err == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		return nil, fmt.Errorf("WS reconnect after node restart failed")
	}
	if err := send(replacement, sid, b.ID, "acceptance-restart", "after actual node restart", 0, 0); err != nil {
		return nil, err
	}
	if _, err := frame(replacement, "ack", "acceptance-restart"); err != nil {
		return nil, err
	}
	if _, err := frame(connB, "message", "acceptance-restart"); err != nil {
		return nil, err
	}
	r.step("actual Realtime container restart, reconnect and durable delivery")
	if err := ownedContainer("infinitechat-kafka"); err != nil {
		return nil, err
	}
	if _, err := docker("stop", "infinitechat-kafka"); err != nil {
		return nil, err
	}
	started := false
	defer func() {
		if !started {
			docker("start", "infinitechat-kafka")
		}
	}()
	if err := send(replacement, sid, b.ID, "acceptance-broker-down", "durable while Kafka is stopped", 0, 0); err != nil {
		return nil, err
	}
	ack, err := frame(replacement, "ack", "acceptance-broker-down")
	if err != nil || !ack.Ack.Durable {
		return nil, fmt.Errorf("broker outage prevented durable confirmation")
	}
	var offline struct {
		List []struct {
			Key string `json:"clientMessageId"`
		}
	}
	if err := r.json("POST", "/api/offline/messages", b.Token, map[string]any{"sessionId": sid, "afterSeq": "0", "limit": 100}, &offline); err != nil {
		return nil, err
	}
	found := false
	for _, m := range offline.List {
		if m.Key == "acceptance-broker-down" {
			found = true
		}
	}
	if !found {
		return nil, fmt.Errorf("broker outage lost durable offline message")
	}
	if _, err := docker("start", "infinitechat-kafka"); err != nil {
		return nil, err
	}
	started = true
	if err := healthy("infinitechat-kafka"); err != nil {
		return nil, err
	}
	if _, err := frame(connB, "message", "acceptance-broker-down"); err != nil {
		return nil, err
	}
	r.step("actual Kafka outage, durable offline availability and recovered push")
	return replacement, nil
}
