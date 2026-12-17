// Package etcd provides leased registrations and revision-safe discovery.
package etcd

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	clientv3 "go.etcd.io/etcd/client/v3"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Config struct {
	Endpoints    []string `json:",optional"`
	Prefix       string   `json:",default=/infinitechat/services"`
	NodeID       string   `json:",optional"`
	AdvertiseURL string   `json:",optional"`
	LeaseTTL     int64    `json:",default=10"`
	Username     string   `json:",optional"`
	Password     string   `json:",optional"`
	TLS          bool     `json:",default=false"`
}
type Endpoint struct {
	ID      string `json:"id"`
	Service string `json:"service"`
	HTTPURL string `json:"httpUrl"`
	WSURL   string `json:"wsUrl,omitempty"`
}

var identityPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

func (e Endpoint) Validate() error {
	if !identityPattern.MatchString(e.ID) || !identityPattern.MatchString(e.Service) {
		return fmt.Errorf("invalid service identity")
	}
	if err := validateURL(e.HTTPURL, false); err != nil {
		return err
	}
	if e.WSURL != "" {
		return validateURL(e.WSURL, true)
	}
	return nil
}
func validateURL(value string, ws bool) error {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("invalid advertised URL")
	}
	if ws {
		if (u.Scheme != "ws" && u.Scheme != "wss") || u.Path != "/ws/chat" {
			return fmt.Errorf("invalid advertised WebSocket URL")
		}
	} else if (u.Scheme != "http" && u.Scheme != "https") || (u.Path != "" && u.Path != "/") {
		return fmt.Errorf("invalid advertised HTTP URL")
	}
	return nil
}
func prefix(value string) (string, error) {
	if value == "" {
		value = "/infinitechat/services"
	}
	value = strings.TrimRight(value, "/")
	if !strings.HasPrefix(value, "/") || strings.Contains(value, "..") || strings.Contains(value, "//") {
		return "", fmt.Errorf("invalid registry prefix")
	}
	return value, nil
}
func NewClient(c Config) (*clientv3.Client, error) {
	if len(c.Endpoints) == 0 {
		return nil, fmt.Errorf("etcd endpoints required")
	}
	if (c.Username != "" || c.Password != "") && !c.TLS {
		return nil, fmt.Errorf("etcd credentials require TLS")
	}
	var security *tls.Config
	if c.TLS {
		security = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return clientv3.New(clientv3.Config{Endpoints: c.Endpoints, DialTimeout: 5 * time.Second, Username: c.Username, Password: c.Password, TLS: security})
}

type Registration struct {
	Client *clientv3.Client
	Key    string
	mu     sync.Mutex
	lease  clientv3.LeaseID
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

func Start(ctx context.Context, c Config, e Endpoint) (*Registration, error) {
	if len(c.Endpoints) == 0 {
		return nil, nil
	}
	if e.ID == "" {
		e.ID = c.NodeID
	}
	if e.ID == "" {
		e.ID, _ = os.Hostname()
	}
	if e.HTTPURL == "" {
		e.HTTPURL = c.AdvertiseURL
	}
	if err := e.Validate(); err != nil {
		return nil, err
	}
	root, err := prefix(c.Prefix)
	if err != nil {
		return nil, err
	}
	ttl := c.LeaseTTL
	if ttl == 0 {
		ttl = 10
	}
	if ttl < 3 || ttl > 60 {
		return nil, fmt.Errorf("registry lease TTL must be 3–60 seconds")
	}
	client, err := NewClient(c)
	if err != nil {
		return nil, err
	}
	life, cancel := context.WithCancel(ctx)
	r := &Registration{Client: client, Key: root + "/" + e.Service + "/" + e.ID, cancel: cancel, done: make(chan struct{})}
	value, err := json.Marshal(e)
	if err != nil {
		cancel()
		client.Close()
		return nil, err
	}
	ready := make(chan struct{})
	go r.run(life, ttl, string(value), ready)
	startup, timer := context.WithTimeout(ctx, 25*time.Second)
	defer timer()
	select {
	case <-ready:
		return r, nil
	case <-startup.Done():
		r.Close()
		return nil, fmt.Errorf("service registration unavailable or node ID already active: %w", startup.Err())
	}
}
func (r *Registration) run(ctx context.Context, ttl int64, value string, ready chan struct{}) {
	defer close(r.done)
	announced := false
	for ctx.Err() == nil {
		if r.acquire(ctx, ttl, value) {
			if !announced {
				close(ready)
				announced = true
			}
			r.mu.Lock()
			lease := r.lease
			r.mu.Unlock()
			keep, err := r.Client.KeepAlive(ctx, lease)
			if err == nil {
				for response := range keep {
					if response == nil || ctx.Err() != nil {
						break
					}
				}
			}
		}
		if ctx.Err() != nil {
			return
		}
		timer := time.NewTimer(200 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
func (r *Registration) acquire(ctx context.Context, ttl int64, value string) bool {
	call, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	lease, err := r.Client.Grant(call, ttl)
	if err != nil {
		return false
	}
	response, err := r.Client.Txn(call).If(clientv3.Compare(clientv3.CreateRevision(r.Key), "=", 0)).Then(clientv3.OpPut(r.Key, value, clientv3.WithLease(lease.ID))).Commit()
	if err != nil || !response.Succeeded {
		r.Client.Revoke(call, lease.ID)
		return false
	}
	r.mu.Lock()
	r.lease = lease.ID
	r.mu.Unlock()
	return true
}
func (r *Registration) Close() {
	if r == nil {
		return
	}
	r.once.Do(func() {
		r.cancel()
		<-r.done
		r.mu.Lock()
		lease := r.lease
		r.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		r.Client.Revoke(ctx, lease)
		r.Client.Close()
	})
}
