package authhttp

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProxyPeerRequiresAuthenticFreshSignature(t *testing.T) {
	secret := strings.Repeat("p", 32)
	r := httptest.NewRequest("GET", "http://example.test/api/user/sendCaptcha", nil)
	r.RemoteAddr = "203.0.113.10:1234"
	r.Header.Set("X-Forwarded-For", "198.51.100.5")
	r.Header.Set(peerHeader, "198.51.100.5")
	if peerIP(r, secret) != "203.0.113.10" {
		t.Fatal("unsigned peer trusted")
	}
	SignPeer(r, secret, "198.51.100.5")
	if peerIP(r, secret) != "198.51.100.5" {
		t.Fatal("signed peer lost")
	}
	r.Header.Set(peerHeader, "198.51.100.6")
	if peerIP(r, secret) != "203.0.113.10" {
		t.Fatal("tampered IP trusted")
	}
	SignPeer(r, secret, "198.51.100.5")
	r.Header.Set(peerTimeHeader, "1")
	if peerIP(r, secret) != "203.0.113.10" {
		t.Fatal("expired signature trusted")
	}
	ClearPeer(r)
	if r.Header.Get(peerMACHeader) != "" {
		t.Fatal("peer secret header not removed")
	}
}
