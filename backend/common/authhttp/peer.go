package authhttp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"time"
)

const peerHeader = "X-Infinitechat-Peer"
const peerTimeHeader = "X-Infinitechat-Peer-Time"
const peerMACHeader = "X-Infinitechat-Peer-Mac"

func ClearPeer(r *http.Request) {
	r.Header.Del(peerHeader)
	r.Header.Del(peerTimeHeader)
	r.Header.Del(peerMACHeader)
}
func SignPeer(r *http.Request, secret, ip string) {
	ClearPeer(r)
	if len(secret) < 32 || net.ParseIP(ip) == nil {
		return
	}
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ip + "\n" + stamp))
	r.Header.Set(peerHeader, ip)
	r.Header.Set(peerTimeHeader, stamp)
	r.Header.Set(peerMACHeader, hex.EncodeToString(mac.Sum(nil)))
}
func peerIP(r *http.Request, secret string) string {
	actual, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		actual = r.RemoteAddr
	}
	if len(secret) < 32 {
		return actual
	}
	ip, stamp := r.Header.Get(peerHeader), r.Header.Get(peerTimeHeader)
	at, err := strconv.ParseInt(stamp, 10, 64)
	now := time.Now().Unix()
	if err != nil || at < now-30 || at > now+30 || net.ParseIP(ip) == nil {
		return actual
	}
	supplied, err := hex.DecodeString(r.Header.Get(peerMACHeader))
	if err != nil {
		return actual
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ip + "\n" + stamp))
	if !hmac.Equal(supplied, mac.Sum(nil)) {
		return actual
	}
	return ip
}
