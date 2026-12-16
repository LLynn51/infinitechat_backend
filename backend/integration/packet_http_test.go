package integration_test

import (
	"backend/common/authhttp"
	"backend/common/packet"
	packetapi "backend/service/redpacket/api/server"
	"bytes"
	"encoding/json"
	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/rest"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestIntegrationPacketHTTP(t *testing.T) {
	f := newFixture(t)
	p := packetService(f)
	fundPacketSender(t, f, 100000)
	a, b, c := f.Users[0], f.Users[1], f.Users[2]
	authhttp.InstallErrorHandler()
	var config rest.RestConf
	if err := conf.FillDefault(&config); err != nil {
		t.Fatal(err)
	}
	config.Name = "packet-http-integration"
	config.Port = 18103
	config.Host = "127.0.0.1"
	handler, err := packetapi.Handler(config, f.Accounts, p)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	client := &http.Client{Timeout: 10 * time.Second}
	call := func(method, path, token string, payload any, want int) []byte {
		t.Helper()
		var input io.Reader
		if payload != nil {
			data, err := json.Marshal(payload)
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
			t.Fatalf("%s %s got %d want %d", method, path, resp.StatusCode, want)
		}
		return data
	}
	prefix := "/api/chat/redPacket"
	aID, bID := strconv.FormatInt(a.ID, 10), strconv.FormatInt(b.ID, 10)
	body := map[string]any{"sessionId": strconv.FormatInt(f.SessionID, 10), "sessionType": 0, "receiverId": bID, "clientMessageId": "http-packet", "body": map[string]any{"redPacketType": 0, "totalAmount": "0.02", "totalCount": 1}}
	call("POST", prefix+"/send", "", body, 401)
	body["senderId"] = bID
	call("POST", prefix+"/send", a.Token, body, 403)
	delete(body, "senderId")
	body["clientMessageId"] = ""
	call("POST", prefix+"/send", a.Token, body, 400)
	body["clientMessageId"] = "http-packet"
	for _, amount := range []string{"0", "1.001", "1e2", "200.01"} {
		body["body"].(map[string]any)["totalAmount"] = amount
		call("POST", prefix+"/send", a.Token, body, 400)
	}
	body["body"].(map[string]any)["totalAmount"] = "0.02"
	data := call("POST", prefix+"/send", a.Token, body, 200)
	var sent packet.SendResult
	if err := json.Unmarshal(data, &sent); err != nil || !sent.Durable || sent.PacketID == "" || sent.MessageID == "" || sent.Seq != "1" {
		t.Fatal("invalid durable send result", err)
	}
	var retry packet.SendResult
	json.Unmarshal(call("POST", prefix+"/send", a.Token, body, 200), &retry)
	if !retry.Duplicate || retry.PacketID != sent.PacketID {
		t.Fatal("HTTP retry duplicated packet")
	}
	baseQuery := prefix + "?redPacketId=" + sent.PacketID
	basicQuery := prefix + "/basic?redPacketId=" + sent.PacketID
	call("GET", basicQuery, "", nil, 401)
	call("GET", basicQuery, c.Token, nil, 403)
	call("GET", baseQuery+"&pageSize=101", a.Token, nil, 400)
	var basic packet.Basic
	json.Unmarshal(call("GET", basicQuery, b.Token, nil, 200), &basic)
	if basic.TotalAmountFen != "2" || basic.Status != packet.Pending {
		t.Fatal("basic packet response", basic)
	}
	claim := map[string]string{"redPacketId": sent.PacketID, "userId": bID}
	call("POST", prefix+"/receive", a.Token, claim, 403)
	delete(claim, "userId")
	call("POST", prefix+"/receive", c.Token, claim, 403)
	var received packet.ClaimResult
	json.Unmarshal(call("POST", prefix+"/receive", b.Token, claim, 200), &received)
	if !received.Success || received.AmountFen != "2" || received.Amount != "0.02" || received.Status != packet.Completed {
		t.Fatal("claim did not reflect credit", received)
	}
	json.Unmarshal(call("POST", prefix+"/receive", b.Token, claim, 200), &received)
	if !received.Duplicate {
		t.Fatal("HTTP claim retry was not idempotent")
	}
	var detail packet.Detail
	json.Unmarshal(call("GET", baseQuery, a.Token, nil, 200), &detail)
	if detail.SenderID != aID || detail.ReceivedCount != 1 || detail.ReceivedAmountFen != "2" || len(detail.ReceiveRecords) != 1 || detail.ReceiveRecords[0].ReceiverID != bID {
		t.Fatal("detail response mismatch", detail)
	}
	body["receiverId"] = aID
	body["clientMessageId"] = "poor-sender"
	body["body"].(map[string]any)["totalAmount"] = "1.00"
	call("POST", prefix+"/send", b.Token, body, 409)
	assertReconciles(t, p)
}
