package gateway

import (
	"net/http/httptest"
	"testing"
)

func TestIngressPeerTrustBoundary(t *testing.T) {
	g := &Gateway{}
	if err := g.SetTrustedProxies([]string{"10.2.0.7/32", "2001:db8:1::7/128"}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ peer, header, want string }{
		{"10.2.0.7:1234", "198.51.100.9", "198.51.100.9"},
		{"10.2.0.8:1234", "198.51.100.9", "10.2.0.8"},
		{"10.2.0.7:1234", "198.51.100.9, 10.2.0.7", "10.2.0.7"},
		{"10.2.0.7:1234", "bad", "10.2.0.7"},
		{"[2001:db8:1::7]:1234", "2001:db8:2::1", "2001:db8:2::1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = test.peer
		r.Header.Set("X-Real-IP", test.header)
		r.Header.Set("X-Forwarded-For", "192.0.2.33")
		if got := g.clientIP(r); got != test.want {
			t.Fatalf("peer %s: got %s, want %s", test.peer, got, test.want)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.2.0.7:1234"
	r.Header.Add("X-Real-IP", "198.51.100.9")
	r.Header.Add("X-Real-IP", "198.51.100.10")
	if got := g.clientIP(r); got != "10.2.0.7" {
		t.Fatal("ambiguous ingress headers trusted")
	}
	if g.SetTrustedProxies([]string{"0.0.0.0/0"}) == nil {
		t.Fatal("universal proxy trust accepted")
	}
}
