package account

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSMSAdapterAndFailure(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.Header.Get("Authorization") != "Bearer provider-key" {
			t.Error("missing provider authentication")
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload["phone"] != "13800000000" || payload["purpose"] != "register" || payload["code"] != "654321" {
			t.Error("invalid SMS payload")
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()
	delivery := &Delivery{Config: DeliveryConfig{SMSURL: server.URL, SMSKey: "provider-key"}}
	if err := delivery.Send(context.Background(), "13800000000", "register", "654321"); err != nil || !called {
		t.Fatal("SMS delivery not performed", err)
	}
	delivery.Config.SMSURL = "http://example.com/sms"
	if err := delivery.Send(context.Background(), "13800000000", "register", "654321"); err == nil {
		t.Fatal("insecure remote SMS provider accepted")
	}
	delivery.Config.SMTPHost = "example.com"
	delivery.Config.SMTPFrom = "noreply@example.com"
	if err := delivery.Send(context.Background(), "alice@example.com", "register", "654321"); err == nil {
		t.Fatal("remote SMTP without TLS accepted")
	}
	delivery.Config.SMTPInsecureLocal = true
	delivery.Config.SMTPPassword = "must-not-travel-in-plaintext"
	if err := delivery.Send(context.Background(), "alice@example.com", "register", "654321"); err == nil || err.Error() != "remote SMTP requires TLS" {
		t.Fatal("development SMTP exception allowed remote credentials", err)
	}
}
