package etcd

import (
	"context"
	"encoding/json"
	clientv3 "go.etcd.io/etcd/client/v3"
	"sort"
	"strings"
	"sync"
	"time"
)

type Resolver struct {
	Client *clientv3.Client
	prefix string
	mu     sync.RWMutex
	nodes  map[string]Endpoint
	next   map[string]uint64
	ready  bool
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

func NewResolver(ctx context.Context, client *clientv3.Client, root string) (*Resolver, error) {
	root, err := prefix(root)
	if err != nil {
		return nil, err
	}
	life, cancel := context.WithCancel(ctx)
	r := &Resolver{Client: client, prefix: root + "/", nodes: map[string]Endpoint{}, next: map[string]uint64{}, cancel: cancel, done: make(chan struct{})}
	revision, err := r.snapshot(life)
	if err != nil {
		cancel()
		return nil, err
	}
	go r.watch(life, revision)
	return r, nil
}
func (r *Resolver) decode(key string, value []byte) (Endpoint, bool) {
	suffix := strings.TrimPrefix(key, r.prefix)
	parts := strings.Split(suffix, "/")
	if len(parts) != 2 {
		return Endpoint{}, false
	}
	var e Endpoint
	if json.Unmarshal(value, &e) != nil || e.Service != parts[0] || e.ID != parts[1] || e.Validate() != nil {
		return Endpoint{}, false
	}
	return e, true
}
func (r *Resolver) snapshot(ctx context.Context) (int64, error) {
	call, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	response, err := r.Client.Get(call, r.prefix, clientv3.WithPrefix())
	if err != nil {
		return 0, err
	}
	nodes := map[string]Endpoint{}
	for _, kv := range response.Kvs {
		if e, ok := r.decode(string(kv.Key), kv.Value); ok {
			nodes[string(kv.Key)] = e
		}
	}
	r.mu.Lock()
	r.nodes = nodes
	r.ready = true
	r.mu.Unlock()
	return response.Header.Revision, nil
}
func (r *Resolver) watch(ctx context.Context, revision int64) {
	defer close(r.done)
	for ctx.Err() == nil {
		watchCtx, stopWatch := context.WithCancel(ctx)
		watch := r.Client.Watch(watchCtx, r.prefix, clientv3.WithPrefix(), clientv3.WithRev(revision+1), clientv3.WithProgressNotify())
		ticker := time.NewTicker(time.Second)
		observing := true
		for observing {
			select {
			case <-ctx.Done():
				observing = false
			case response, ok := <-watch:
				if !ok || response.Err() != nil {
					observing = false
					break
				}
				r.mu.Lock()
				for _, event := range response.Events {
					key := string(event.Kv.Key)
					delete(r.nodes, key)
					if event.Type == clientv3.EventTypePut {
						if endpoint, ok := r.decode(key, event.Kv.Value); ok {
							r.nodes[key] = endpoint
						}
					}
				}
				r.mu.Unlock()
				revision = response.Header.Revision
			case <-ticker.C:
				// The client may silently reconnect a watch during a partition.
				// A bounded linearizable probe prevents serving an unbounded stale
				// node cache while lease deletions cannot be observed.
				probe, cancel := context.WithTimeout(ctx, 2*time.Second)
				_, err := r.Client.Get(probe, r.prefix, clientv3.WithPrefix(), clientv3.WithLimit(1))
				cancel()
				if err != nil {
					observing = false
				}
			}
		}
		ticker.Stop()
		stopWatch()
		r.mu.Lock()
		r.ready = false
		r.nodes = map[string]Endpoint{}
		r.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		for ctx.Err() == nil {
			var err error
			revision, err = r.snapshot(ctx)
			if err == nil {
				break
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
}
func (r *Resolver) List(service string) []Endpoint {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := []Endpoint{}
	if !r.ready {
		return out
	}
	for _, endpoint := range r.nodes {
		if endpoint.Service == service {
			out = append(out, endpoint)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
func (r *Resolver) Pick(service string) (Endpoint, bool) {
	nodes := r.List(service)
	if len(nodes) == 0 {
		return Endpoint{}, false
	}
	r.mu.Lock()
	index := r.next[service]
	r.next[service]++
	r.mu.Unlock()
	return nodes[index%uint64(len(nodes))], true
}
func (r *Resolver) Ready() bool { r.mu.RLock(); defer r.mu.RUnlock(); return r.ready }
func (r *Resolver) Close()      { r.once.Do(func() { r.cancel(); <-r.done }) }
