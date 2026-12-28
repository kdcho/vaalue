package api

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	dnsCacheTTL        = 5 * time.Minute
	dnsCacheRefreshAge = 2 * time.Minute
)

type dnsCacheEntry struct {
	ips       []string
	fetchedAt time.Time
	rr        atomic.Uint64
}

// cachedDialer wraps net.Dialer with an in-memory IPv4 DNS cache so cold
// TCP/WebSocket dials to pathofexile2.com skip the 20-100ms OS DNS lookup and
// Happy Eyeballs IPv6 probing (pathofexile2.com is IPv4-only).
type cachedDialer struct {
	dialer *net.Dialer

	mu         sync.RWMutex
	entries    map[string]*dnsCacheEntry
	refreshing map[string]bool
}

func newCachedDialer() *cachedDialer {
	return &cachedDialer{
		dialer: &net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		},
		entries:    make(map[string]*dnsCacheEntry),
		refreshing: make(map[string]bool),
	}
}

func (d *cachedDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return d.dialer.DialContext(ctx, network, addr)
	}
	// IP literals (including 127.0.0.1 / [::1] in httptest) bypass DNS caching.
	if net.ParseIP(host) != nil {
		return d.dialer.DialContext(ctx, network, addr)
	}

	ips, ok := d.lookupCached(ctx, host)
	if !ok || len(ips) == 0 {
		return d.dialer.DialContext(ctx, network, addr)
	}

	// Pick round-robin IPv4; if it fails, try the remaining cached IPs before
	// invalidating the cache and falling back to a direct dial.
	start := 0
	if e := d.getEntry(host); e != nil && len(ips) > 1 {
		start = int(e.rr.Add(1)-1) % len(ips)
	}
	var lastErr error
	for i := 0; i < len(ips); i++ {
		ip := ips[(start+i)%len(ips)]
		conn, err := d.dialer.DialContext(ctx, "tcp4", net.JoinHostPort(ip, port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, err
		}
	}

	d.invalidate(host)
	conn, err := d.dialer.DialContext(ctx, network, addr)
	if err != nil && lastErr != nil {
		return nil, lastErr
	}
	return conn, err
}

func (d *cachedDialer) getEntry(host string) *dnsCacheEntry {
	d.mu.RLock()
	e := d.entries[host]
	d.mu.RUnlock()
	return e
}

func (d *cachedDialer) invalidate(host string) {
	d.mu.Lock()
	delete(d.entries, host)
	d.mu.Unlock()
}

func (d *cachedDialer) lookupCached(ctx context.Context, host string) ([]string, bool) {
	now := time.Now()
	d.mu.RLock()
	e := d.entries[host]
	d.mu.RUnlock()

	if e != nil && len(e.ips) > 0 {
		age := now.Sub(e.fetchedAt)
		if age < dnsCacheTTL {
			if age >= dnsCacheRefreshAge {
				d.refreshAsync(host)
			}
			return e.ips, true
		}
	}

	ips := d.resolveIPv4(ctx, host)
	if len(ips) == 0 {
		if e != nil && len(e.ips) > 0 {
			return e.ips, true // serve stale over failing completely
		}
		return nil, false
	}

	d.mu.Lock()
	d.entries[host] = &dnsCacheEntry{ips: ips, fetchedAt: time.Now()}
	d.mu.Unlock()
	return ips, true
}

func (d *cachedDialer) refreshAsync(host string) {
	d.mu.Lock()
	if d.refreshing[host] {
		d.mu.Unlock()
		return
	}
	d.refreshing[host] = true
	d.mu.Unlock()

	go func() {
		defer func() {
			d.mu.Lock()
			delete(d.refreshing, host)
			d.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if ips := d.resolveIPv4(ctx, host); len(ips) > 0 {
			d.mu.Lock()
			d.entries[host] = &dnsCacheEntry{ips: ips, fetchedAt: time.Now()}
			d.mu.Unlock()
		}
	}()
}

func (d *cachedDialer) resolveIPv4(ctx context.Context, host string) []string {
	addrs, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil || len(addrs) == 0 {
		return nil
	}
	out := make([]string, 0, len(addrs))
	for _, ip := range addrs {
		if v4 := ip.To4(); v4 != nil {
			out = append(out, v4.String())
		}
	}
	return out
}
