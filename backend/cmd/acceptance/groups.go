package main

import (
	"fmt"
	ws "github.com/gorilla/websocket"
	"strconv"
	"time"
)

func (r *runner) groupsAndFunds(connA, connB *ws.Conn, a, b, c login) error {
	var group struct {
		ID string `json:"sessionId"`
	}
	if err := r.json("POST", "/api/group", a.Token, map[string]any{"memberIds": []string{b.ID, c.ID}, "name": "Container acceptance", "clientRequestId": "acceptance-group"}, &group); err != nil {
		return err
	}
	if _, err := id(group.ID); err != nil {
		return err
	}
	connC, err := r.dial(c, false)
	if err != nil {
		return err
	}
	defer connC.Close()
	if err := send(connA, group.ID, "", "acceptance-group-before", "before kick", 0, 1); err != nil {
		return err
	}
	if _, err := frame(connA, "ack", "acceptance-group-before"); err != nil {
		return err
	}
	if _, err := frame(connB, "message", "acceptance-group-before"); err != nil {
		return err
	}
	if _, err := frame(connC, "message", "acceptance-group-before"); err != nil {
		return err
	}
	if err := r.json("POST", "/api/group/kick", a.Token, map[string]any{"sessionId": group.ID, "memberIds": []string{c.ID}}, nil); err != nil {
		return err
	}
	if _, err := r.call("POST", "/api/offline/historical/messages", c.Token, map[string]any{"sessionId": group.ID, "limit": 100}, 403); err != nil {
		return err
	}
	if err := r.json("POST", "/api/group/invite", a.Token, map[string]any{"sessionId": group.ID, "inviteeIds": []string{c.ID}}, nil); err != nil {
		return err
	}
	if err := send(connA, group.ID, "", "acceptance-group-after", "after rejoin", 0, 1); err != nil {
		return err
	}
	if _, err := frame(connA, "ack", "acceptance-group-after"); err != nil {
		return err
	}
	if _, err := frame(connC, "message", "acceptance-group-after"); err != nil {
		return err
	}
	var history struct {
		List []struct {
			Key string `json:"clientMessageId"`
		}
	}
	if err := r.json("POST", "/api/offline/historical/messages", c.Token, map[string]any{"sessionId": group.ID, "limit": 100}, &history); err != nil {
		return err
	}
	if len(history.List) != 1 || history.List[0].Key != "acceptance-group-after" {
		return fmt.Errorf("group rejoin exposed old history")
	}
	r.step("group push, kick authorization and rejoin history boundary")
	sendPacket := func(key, amount string, count int) (string, error) {
		var sent struct {
			ID      string `json:"redPacketId"`
			Durable bool   `json:"durable"`
		}
		body := map[string]any{"sessionId": group.ID, "sessionType": 1, "clientMessageId": key, "body": map[string]any{"redPacketType": 1, "totalAmount": amount, "totalCount": count}}
		if err := r.json("POST", "/api/chat/redPacket/send", a.Token, body, &sent); err != nil {
			return "", err
		}
		if sent.ID == "" || !sent.Durable {
			return "", fmt.Errorf("packet send not durable")
		}
		return sent.ID, nil
	}
	claim := func(actor login, packet string) (string, error) {
		var out struct {
			Success bool   `json:"success"`
			Amount  string `json:"amountFen"`
		}
		if err := r.json("POST", "/api/chat/redPacket/receive", actor.Token, map[string]string{"redPacketId": packet}, &out); err != nil {
			return "", err
		}
		if !out.Success {
			return "", fmt.Errorf("packet claim failed")
		}
		return out.Amount, nil
	}
	packet, err := sendPacket("acceptance-claimed", "0.02", 2)
	if err != nil {
		return err
	}
	first, err := claim(b, packet)
	if err != nil {
		return err
	}
	if first != "1" {
		return fmt.Errorf("minimum packet allocation differs")
	}
	again, err := claim(b, packet)
	if err != nil || again != first {
		return fmt.Errorf("claim retry did not return original share")
	}
	if _, err := claim(c, packet); err != nil {
		return err
	}
	var completed struct {
		Status   int    `json:"status"`
		Received string `json:"receivedAmountFen"`
	}
	if err := r.json("GET", "/api/chat/redPacket/basic?redPacketId="+packet, a.Token, nil, &completed); err != nil {
		return err
	}
	if completed.Status != 1 || completed.Received != "2" {
		return fmt.Errorf("fully claimed packet state inconsistent")
	}
	expiring, err := sendPacket("acceptance-expired", "0.03", 3)
	if err != nil {
		return err
	}
	received, err := claim(b, expiring)
	if err != nil {
		return err
	}
	amount, err := strconv.ParseInt(received, 10, 64)
	if err != nil {
		return err
	}
	target := int64(100000-2) - amount
	deadline := time.Now().Add(20 * time.Second)
	refunded := false
	for time.Now().Before(deadline) {
		balance, err := r.balance(a)
		if err != nil {
			return err
		}
		if balance == target {
			refunded = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !refunded {
		return fmt.Errorf("background expiry did not refund the unclaimed balance")
	}
	var expired struct {
		Status int    `json:"status"`
		Refund string `json:"refundedAmountFen"`
	}
	if err := r.json("GET", "/api/chat/redPacket/basic?redPacketId="+expiring, a.Token, nil, &expired); err != nil {
		return err
	}
	if expired.Status != 2 || expired.Refund != "2" {
		return fmt.Errorf("partial expiry refund differs")
	}
	var sum int64
	for _, user := range []login{a, b, c} {
		balance, err := r.balance(user)
		if err != nil {
			return err
		}
		sum += balance
	}
	if sum != 300000 {
		return fmt.Errorf("deployed wallets do not conserve money")
	}
	r.step("group packet claims, retry idempotence, automatic partial refund and conservation")
	if err := r.json("POST", "/api/group/role", a.Token, map[string]any{"sessionId": group.ID, "targetUserId": b.ID, "role": 1}, nil); err != nil {
		return err
	}
	if err := r.json("POST", "/api/group/transfer", a.Token, map[string]string{"sessionId": group.ID, "newOwnerId": b.ID}, nil); err != nil {
		return err
	}
	if err := r.json("POST", "/api/group/rename", b.Token, map[string]string{"sessionId": group.ID, "name": "Transferred acceptance group"}, nil); err != nil {
		return err
	}
	if err := r.json("POST", "/api/group/exit", c.Token, map[string]string{"sessionId": group.ID}, nil); err != nil {
		return err
	}
	if _, err := r.call("POST", "/api/group/dissolve", a.Token, map[string]string{"sessionId": group.ID}, 403); err != nil {
		return err
	}
	if err := r.json("POST", "/api/group/dissolve", b.Token, map[string]string{"sessionId": group.ID}, nil); err != nil {
		return err
	}
	path := "/api/offline/notification/" + c.ID
	if err := r.json("POST", path+"/read/all", c.Token, nil, nil); err != nil {
		return err
	}
	var count struct {
		Count int `json:"count"`
	}
	if err := r.json("GET", path+"/unread/count", c.Token, nil, &count); err != nil {
		return err
	}
	if count.Count != 0 {
		return fmt.Errorf("notification mark-all did not persist")
	}
	r.step("group roles, ownership transfer, dissolution and notification read lifecycle")
	return nil
}
