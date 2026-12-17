// Package gateway routes authenticated HTTP and WS through leased discovery.
package gateway

import (
	"backend/common/account"
	"backend/common/authhttp"
	registry "backend/common/etcd"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

type Discovery interface {
	Pick(string) (registry.Endpoint, bool)
	List(string) []registry.Endpoint
	Ready() bool
}
type Gateway struct {
	Accounts       *account.Service
	Discovery      Discovery
	AllowedOrigins []string
	ProxySecret    string
	Transport      *http.Transport
	trustedProxies []netip.Prefix
}

// SetTrustedProxies trusts X-Real-IP only from explicitly configured ingress
// addresses. The ingress must overwrite this header with its TCP client's IP.
func (g *Gateway) SetTrustedProxies(cidrs []string) error {
	prefixes := make([]netip.Prefix, 0, len(cidrs))
	for _, value := range cidrs {
		prefix, err := netip.ParsePrefix(value)
		if err != nil || prefix.Bits() == 0 {
			return fmt.Errorf("invalid trusted ingress CIDR")
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	g.trustedProxies = prefixes
	return nil
}
func (g *Gateway) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	peer = peer.Unmap()
	for _, prefix := range g.trustedProxies {
		if prefix.Contains(peer) {
			values := r.Header.Values("X-Real-IP")
			if len(values) == 1 {
				ip, err := netip.ParseAddr(values[0])
				if err == nil && ip.Zone() == "" {
					return ip.Unmap().String()
				}
			}
			break
		}
	}
	return peer.String()
}

func New(accounts *account.Service, discovery Discovery, origins []string, secret string) *Gateway {
	return &Gateway{Accounts: accounts, Discovery: discovery, AllowedOrigins: origins, ProxySecret: secret, Transport: &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext, ForceAttemptHTTP2: false, MaxIdleConns: 100, IdleConnTimeout: 90 * time.Second, ResponseHeaderTimeout: 15 * time.Second}}
}
func (g *Gateway) Close() { g.Transport.CloseIdleConnections() }
func respond(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(authhttp.ErrorResponse{Code: status, Message: message})
}
func (g *Gateway) originAllowed(origin string) bool {
	if origin == "" {
		return true
	}
	for _, allowed := range g.AllowedOrigins {
		if allowed == origin {
			return true
		}
	}
	return false
}
func serviceFor(path string) string {
	for _, route := range []struct{ prefix, service string }{{"/api/chat/redPacket", "redpacket.api"}, {"/api/offline", "offline.api"}, {"/api/system", "offline.api"}, {"/api/user", "user.api"}, {"/api/contact", "user.api"}, {"/api/group", "user.api"}, {"/api/media", "user.api"}} {
		if path == route.prefix || strings.HasPrefix(path, route.prefix+"/") {
			return route.service
		}
	}
	if path == "/ws/chat" {
		return "realtime"
	}
	return ""
}
func public(path string) bool {
	switch path {
	case "/api/user/sendCaptcha", "/api/user/register", "/api/user/loginPassword", "/api/user/loginCode", "/api/user/updatePassword", "/api/user/auth/refresh":
		return true
	}
	return strings.HasPrefix(path, "/api/media/")
}
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	origin := r.Header.Get("Origin")
	if !g.originAllowed(origin) {
		respond(w, 403, "来源不被允许")
		return
	}
	if origin != "" {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Add("Vary", "Origin")
	}
	if r.Method == http.MethodOptions {
		if origin == "" || serviceFor(r.URL.Path) == "" {
			respond(w, 400, "无效跨域预检")
			return
		}
		method := r.Header.Get("Access-Control-Request-Method")
		if method != "GET" && method != "POST" && method != "DELETE" {
			respond(w, 403, "方法不被允许")
			return
		}
		for _, header := range strings.Split(r.Header.Get("Access-Control-Request-Headers"), ",") {
			switch strings.ToLower(strings.TrimSpace(header)) {
			case "", "authorization", "content-type", "accept":
			default:
				respond(w, 403, "请求头不被允许")
				return
			}
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept")
		w.Header().Set("Access-Control-Max-Age", "600")
		w.WriteHeader(204)
		return
	}
	if r.URL.Path == "/healthz" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"service": "gateway", "status": "ok"})
		return
	}
	if r.URL.Path == "/readyz" {
		check, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if !g.Discovery.Ready() || g.Accounts.DB.PingContext(check) != nil {
			respond(w, 503, "服务尚未就绪")
			return
		}
		for _, name := range []string{"user.api", "offline.api", "redpacket.api", "realtime"} {
			if len(g.Discovery.List(name)) == 0 {
				respond(w, 503, "服务节点尚未就绪")
				return
			}
		}
		w.WriteHeader(200)
		return
	}
	service := serviceFor(r.URL.Path)
	if service == "" {
		respond(w, 404, "接口不存在")
		return
	}
	r.Header.Del("X-User-Id")
	r.Header.Del("UserId")
	authhttp.ClearPeer(r)
	if service != "realtime" && !public(r.URL.Path) {
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			respond(w, 401, account.Unauthorized.Message)
			return
		}
		if _, err := g.Accounts.Authenticate(r.Context(), parts[1]); err != nil {
			status := 500
			message := "认证服务暂时不可用"
			if problem, ok := err.(*account.Error); ok {
				status = problem.Status
				message = problem.Message
			}
			respond(w, status, message)
			return
		}
	}
	endpoint, ok := g.Discovery.Pick(service)
	if !ok {
		respond(w, 503, "服务节点暂时不可用")
		return
	}
	address := endpoint.HTTPURL
	if service == "realtime" {
		address = endpoint.WSURL
		if address == "" {
			respond(w, 503, "实时节点暂时不可用")
			return
		}
	}
	target, err := url.Parse(address)
	if err != nil {
		respond(w, 503, "服务节点配置无效")
		return
	}
	target.Path = ""
	if target.Scheme == "ws" {
		target.Scheme = "http"
	}
	if target.Scheme == "wss" {
		target.Scheme = "https"
	}
	actual := g.clientIP(r)
	proxy := &httputil.ReverseProxy{Transport: g.Transport, FlushInterval: -1, Rewrite: func(request *httputil.ProxyRequest) {
		request.SetURL(target)
		request.SetXForwarded()
		request.Out.Header.Del("X-Real-IP")
		authhttp.SignPeer(request.Out, g.ProxySecret, actual)
	}, ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
		respond(w, 502, "后端连接暂时不可用")
	}}
	proxy.ServeHTTP(w, r)
}
