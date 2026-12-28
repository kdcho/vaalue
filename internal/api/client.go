package api

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http2"
)

const (
	baseHost = "https://pathofexile2.com"
	origin   = "https://pathofexile2.com"

	policySearch   = "trade-search-request-limit"
	policyFetch    = "trade-fetch-request-limit"
	policyExchange = "trade-exchange-request-limit"
	policyData     = "trade-data-request-limit"
)

// ErrAuth marks an HTTP 401/403 response requiring trade site verification or sign-in.
var ErrAuth = errors.New("authentication required")

// ErrRejected marks a definitive 400/404/410 response that should not be retried.
var ErrRejected = errors.New("request rejected")

// RateLimitWindow describes one sliding-window rule reported by GGG headers
// (e.g. "8 / 30 over 302s").
type RateLimitWindow struct {
	Rule          string `json:"rule"`
	Hits          int    `json:"hits"`
	Max           int    `json:"max"`
	PeriodSec     int    `json:"periodSec"`
	PenaltySec    int    `json:"penaltySec"`
	ActivePenalty int    `json:"activePenalty"`
}

// PolicySnapshot is the live telemetry for one GGG rate-limit policy.
type PolicySnapshot struct {
	Policy         string            `json:"policy"`
	UpdatedAtMs    int64             `json:"updatedAtMs"`
	BlockedUntilMs int64             `json:"blockedUntilMs"`
	Windows        []RateLimitWindow `json:"windows"`
}

// Client is a PoE2 trade API client that obeys per-policy rate-limit headers
// and supports routing through the built-in WebView2 trade browser transport.
type Client struct {
	http       *http.Client
	dialer     *cachedDialer
	baseURL    string
	queryCache *QueryCache

	credMu           sync.RWMutex
	userAgent        string
	browserTransport bool

	mu           sync.Mutex
	policies     map[string]*policyState
	authCallback func(authFailed bool)
}

func newH2Client(dialer *cachedDialer, sessionCache tls.ClientSessionCache) *http.Client {
	httpTLS := &tls.Config{
		ClientSessionCache: sessionCache,
	}
	t1 := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         dialer.DialContext,
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     0,
		ForceAttemptHTTP2:   true,
		TLSClientConfig:     httpTLS,
	}
	if t2, err := http2.ConfigureTransports(t1); err == nil && t2 != nil {
		t2.ReadIdleTimeout = 35 * time.Second
		t2.PingTimeout = 5 * time.Second
	}
	return &http.Client{Transport: t1, Timeout: 30 * time.Second}
}

// NewClient builds a PoE2 trade API Client. When paired with SetHTTPTransport
// (the built-in Edge WebView2 trade browser), requests flow through WebView2's
// native session in Public Guest Mode or optional signed-in account mode.
func NewClient(userAgent string) *Client {
	dialer := newCachedDialer()
	tlsCache := tls.NewLRUClientSessionCache(32)
	return &Client{
		http:      newH2Client(dialer, tlsCache),
		dialer:    dialer,
		userAgent: userAgent,
		baseURL:   baseHost,
		policies:  make(map[string]*policyState),
	}
}

// SetQueryCache attaches an optional disk-backed cache for canonical search IDs.
func (c *Client) SetQueryCache(qc *QueryCache) { c.queryCache = qc }

// SetBaseURL overrides the API base (scheme+host). Intended for tests pointing
// at a local httptest server.
func (c *Client) SetBaseURL(base string) { c.baseURL = strings.TrimRight(base, "/") }

// SetHTTPTransport replaces the underlying HTTP transport used for trade
// requests (search, fetch, trade data). Passing a WebView2-backed RoundTripper
// routes requests through the embedded browser's native session.
func (c *Client) SetHTTPTransport(rt http.RoundTripper) {
	c.credMu.Lock()
	defer c.credMu.Unlock()
	if rt == nil {
		c.browserTransport = false
		return
	}
	c.http = &http.Client{Transport: rt, Timeout: 45 * time.Second}
	c.browserTransport = true
}

// SetAuthCallback registers a notification hook called with true on 401/403
// responses and false when a subsequent 200 OK succeeds.
func (c *Client) SetAuthCallback(fn func(authFailed bool)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.authCallback = fn
}

// SearchURL builds the trade search endpoint.
func (c *Client) SearchURL(ref SearchRef) string {
	league := url.PathEscape(ref.League)
	return fmt.Sprintf("%s/api/trade/search/%s/%s", c.baseURL, ref.Realm, league)
}

// FetchURL builds the batch-fetch endpoint for up to 10 item IDs.
func (c *Client) FetchURL(ref SearchRef, ids []string) string {
	q := url.Values{}
	q.Set("query", ref.Hash)
	q.Set("realm", ref.Realm)
	return fmt.Sprintf("%s/api/trade/fetch/%s?%s", c.baseURL, strings.Join(ids, ","), q.Encode())
}

// Headers returns the common request headers for trade API calls.
func (c *Client) Headers(referer string) http.Header {
	c.credMu.RLock()
	ua := c.userAgent
	c.credMu.RUnlock()
	h := http.Header{}
	if strings.TrimSpace(ua) != "" {
		h.Set("User-Agent", ua)
	}
	h.Set("Accept", "*/*")
	h.Set("Origin", origin)
	if referer != "" {
		h.Set("Referer", referer)
	}
	return h
}

func applyXHRHeaders(req *http.Request) {
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "en-US")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
}

func (c *Client) get(ctx context.Context, rawURL, referer, policy string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	for k, vs := range c.Headers(referer) {
		req.Header[k] = vs
	}
	applyXHRHeaders(req)
	return c.do(req, policy)
}

type reqTrace struct {
	reused bool
	dns    time.Duration
	tcp    time.Duration
	tls    time.Duration
	ttfb   time.Duration
}

func attachTrace(req *http.Request) (*http.Request, *reqTrace) {
	tr := &reqTrace{}
	var dnsStart, connStart, tlsStart, reqWritten time.Time
	ct := &httptrace.ClientTrace{
		DNSStart:             func(httptrace.DNSStartInfo) { dnsStart = time.Now() },
		DNSDone:              func(httptrace.DNSDoneInfo) { tr.dns = time.Since(dnsStart) },
		ConnectStart:         func(_, _ string) { connStart = time.Now() },
		ConnectDone:          func(_, _ string, _ error) { tr.tcp = time.Since(connStart) },
		TLSHandshakeStart:    func() { tlsStart = time.Now() },
		TLSHandshakeDone:     func(tls.ConnectionState, error) { tr.tls = time.Since(tlsStart) },
		GotConn:              func(info httptrace.GotConnInfo) { tr.reused = info.Reused },
		WroteRequest:         func(httptrace.WroteRequestInfo) { reqWritten = time.Now() },
		GotFirstResponseByte: func() {
			if !reqWritten.IsZero() {
				tr.ttfb = time.Since(reqWritten)
			}
		},
	}
	return req.WithContext(httptrace.WithClientTrace(req.Context(), ct)), tr
}

func (tr *reqTrace) summary() string {
	if tr.reused {
		if tr.ttfb > 0 {
			return fmt.Sprintf("reused ttfb=%s", tr.ttfb.Round(time.Millisecond))
		}
		return "reused"
	}
	var parts []string
	parts = append(parts, "COLD")
	if tr.dns > 0 {
		parts = append(parts, "dns="+tr.dns.Round(time.Millisecond).String())
	}
	if tr.tcp > 0 {
		parts = append(parts, "tcp="+tr.tcp.Round(time.Millisecond).String())
	}
	if tr.tls > 0 {
		parts = append(parts, "tls="+tr.tls.Round(time.Millisecond).String())
	}
	if tr.ttfb > 0 {
		parts = append(parts, "ttfb="+tr.ttfb.Round(time.Millisecond).String())
	}
	return strings.Join(parts, " ")
}

func (c *Client) do(req *http.Request, policy string) ([]byte, error) {
	if err := c.waitForRateLimit(req.Context(), policy); err != nil {
		return nil, err
	}

	req, tr := attachTrace(req)
	start := time.Now()

	c.credMu.RLock()
	cl := c.http
	c.credMu.RUnlock()

	resp, err := cl.Do(req)
	if err != nil {
		log.Printf("→ %s %s  ERROR after %s (%s): %v", req.Method, trimURL(req.URL.String()), time.Since(start).Round(time.Millisecond), tr.summary(), err)
		return nil, err
	}
	defer resp.Body.Close()

	c.recordRateLimit(resp.Header, policy, start)
	body, _ := io.ReadAll(resp.Body)
	elapsed := time.Since(start).Round(time.Millisecond)
	log.Printf("→ %s %s  ← %d (%s, %s)", req.Method, trimURL(req.URL.String()), resp.StatusCode, elapsed, tr.summary())

	switch resp.StatusCode {
	case http.StatusOK:
		c.notifyAuthState(false)
		return body, nil
	case http.StatusTooManyRequests:
		c.applyRetryAfter(resp.Header, policy)
		return nil, fmt.Errorf("rate limited (429): %s", strings.TrimSpace(string(body)))
	case http.StatusForbidden, http.StatusUnauthorized:
		log.Printf("   body: %s", trimStr(string(body), 200))
		c.notifyAuthState(true)
		return nil, fmt.Errorf("%w (%d) — open the built-in Trade Browser to sign in or complete a site check", ErrAuth, resp.StatusCode)
	case http.StatusBadRequest, http.StatusNotFound, http.StatusGone:
		log.Printf("   body: %s", trimStr(string(body), 200))
		return nil, fmt.Errorf("%w: status %d: %s", ErrRejected, resp.StatusCode, strings.TrimSpace(string(body)))
	default:
		log.Printf("   body: %s", trimStr(string(body), 200))
		return nil, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
}

func (c *Client) notifyAuthState(failed bool) {
	c.mu.Lock()
	cb := c.authCallback
	c.mu.Unlock()
	if cb != nil {
		cb(failed)
	}
}

func trimURL(u string) string { return trimStr(u, 140) }

func trimStr(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

type policyState struct {
	nextOK    time.Time
	updatedAt time.Time
	windows   []RateLimitWindow
	history   []time.Time
}

const (
	maxHistoryAge   = 6*time.Hour + 5*time.Minute
	rateLimitSafety = 50 * time.Millisecond
)

// RateLimitSnapshot returns the latest GGG rate-limit window states across all
// observed policies for the live Rate-Limit HUD.
func (c *Client) RateLimitSnapshot() []PolicySnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()

	order := []string{
		policySearch,
		policyFetch,
		policyExchange,
		policyData,
	}
	seen := make(map[string]bool, len(c.policies))
	now := time.Now()
	build := func(name string, ps *policyState) PolicySnapshot {
		snap := PolicySnapshot{
			Policy:      name,
			UpdatedAtMs: ps.updatedAt.UnixMilli(),
		}
		if ps.nextOK.After(now) {
			snap.BlockedUntilMs = ps.nextOK.UnixMilli()
		}
		age := now.Sub(ps.updatedAt)
		snap.Windows = make([]RateLimitWindow, 0, len(ps.windows))
		for _, w := range ps.windows {
			cw := w
			if cw.PeriodSec > 0 && age >= time.Duration(cw.PeriodSec)*time.Second {
				cw.Hits = 0
				cw.ActivePenalty = 0
			}
			snap.Windows = append(snap.Windows, cw)
		}
		return snap
	}

	out := make([]PolicySnapshot, 0, len(c.policies))
	for _, name := range order {
		if ps := c.policies[name]; ps != nil && len(ps.windows) > 0 {
			out = append(out, build(name, ps))
			seen[name] = true
		}
	}
	for name, ps := range c.policies {
		if seen[name] || ps == nil || len(ps.windows) == 0 {
			continue
		}
		out = append(out, build(name, ps))
	}
	return out
}

func (c *Client) waitForRateLimit(ctx context.Context, policy string) error {
	for {
		c.mu.Lock()
		var wait time.Duration
		now := time.Now()
		check := func(key string) {
			if p := c.policies[key]; p != nil {
				if d := p.nextOK.Sub(now); d > wait {
					wait = d
				}
			}
		}
		if policy != "" {
			check(policy)
		} else {
			for _, p := range c.policies {
				if d := p.nextOK.Sub(now); d > wait {
					wait = d
				}
			}
		}
		check("default")
		c.mu.Unlock()
		if wait <= 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (c *Client) recordRateLimit(h http.Header, fallbackPolicy string, reqAt time.Time) {
	policy := h.Get("X-Rate-Limit-Policy")
	if policy == "" {
		policy = fallbackPolicy
	}
	if policy == "" {
		return
	}
	now := time.Now()
	if reqAt.IsZero() {
		reqAt = now
	}

	c.mu.Lock()
	ps := c.policies[policy]
	if ps == nil {
		ps = &policyState{}
		c.policies[policy] = ps
	}
	ps.history = append(ps.history, reqAt)
	cutoff := now.Add(-maxHistoryAge)
	trim := 0
	for trim < len(ps.history) && ps.history[trim].Before(cutoff) {
		trim++
	}
	if trim > 0 {
		ps.history = append([]time.Time(nil), ps.history[trim:]...)
	}
	histCopy := append([]time.Time(nil), ps.history...)
	c.mu.Unlock()

	rules := strings.Split(h.Get("X-Rate-Limit-Rules"), ",")

	var (
		backoff time.Duration
		windows []RateLimitWindow
	)
	for _, rule := range rules {
		rule = strings.TrimSpace(rule)
		if rule == "" {
			continue
		}
		limit := h.Get("X-Rate-Limit-" + rule)
		state := h.Get("X-Rate-Limit-" + rule + "-State")
		if d := computeBackoffWithHistory(limit, state, histCopy, now); d > backoff {
			backoff = d
		}
		windows = append(windows, parseRuleWindows(rule, limit, state)...)
	}

	c.mu.Lock()
	if ps := c.policies[policy]; ps != nil {
		if len(windows) > 0 {
			ps.windows = windows
			ps.updatedAt = now
		}
		if backoff > 0 {
			target := now.Add(backoff)
			if target.After(ps.nextOK) {
				ps.nextOK = target
			}
		}
	}
	c.mu.Unlock()
}

func parseRuleWindows(rule, limit, state string) []RateLimitWindow {
	if strings.TrimSpace(limit) == "" && strings.TrimSpace(state) == "" {
		return nil
	}
	limParts := strings.Split(limit, ",")
	stParts := strings.Split(state, ",")
	n := len(limParts)
	if len(stParts) > n {
		n = len(stParts)
	}
	out := make([]RateLimitWindow, 0, n)
	for i := 0; i < n; i++ {
		var max, period, penalty int
		if i < len(limParts) {
			max, period, penalty = parseTriple3(limParts[i])
		}
		var hits, stPeriod, active int
		if i < len(stParts) {
			hits, stPeriod, active = parseTriple3(stParts[i])
		}
		if period <= 0 {
			period = stPeriod
		}
		if max <= 0 && hits <= 0 && period <= 0 {
			continue
		}
		out = append(out, RateLimitWindow{
			Rule:          rule,
			Hits:          hits,
			Max:           max,
			PeriodSec:     period,
			PenaltySec:    penalty,
			ActivePenalty: active,
		})
	}
	return out
}

func computeBackoff(limit, state string) time.Duration {
	return computeBackoffWithHistory(limit, state, nil, time.Now())
}

func computeBackoffWithHistory(limit, state string, history []time.Time, now time.Time) time.Duration {
	limWindows := strings.Split(limit, ",")
	stWindows := strings.Split(state, ",")
	var backoff time.Duration
	for i := range stWindows {
		hits, period, active := parseTriple3(stWindows[i])
		var max int
		if i < len(limWindows) {
			max, _, _ = parseTriple3(limWindows[i])
		}
		if active > 0 {
			if d := time.Duration(active) * time.Second; d > backoff {
				backoff = d
			}
		}
		if max > 0 && hits >= max && period > 0 {
			full := time.Duration(period) * time.Second
			d := full
			if len(history) >= max {
				oldestInWindow := history[len(history)-max]
				if rem := oldestInWindow.Add(full).Sub(now) + rateLimitSafety; rem > 0 && rem < full {
					d = rem
				} else if rem <= 0 {
					d = rateLimitSafety
				}
			}
			if d > backoff {
				backoff = d
			}
		}
	}
	return backoff
}

func parseTriple3(s string) (int, int, int) {
	f := strings.Split(strings.TrimSpace(s), ":")
	get := func(i int) int {
		if i >= len(f) {
			return 0
		}
		n, _ := strconv.Atoi(strings.TrimSpace(f[i]))
		return n
	}
	return get(0), get(1), get(2)
}

func (c *Client) applyRetryAfter(h http.Header, fallbackPolicy string) {
	ra := h.Get("Retry-After")
	if ra == "" {
		return
	}
	secs, err := strconv.Atoi(strings.TrimSpace(ra))
	if err != nil || secs <= 0 {
		return
	}
	policy := h.Get("X-Rate-Limit-Policy")
	if policy == "" {
		policy = fallbackPolicy
	}
	if policy == "" {
		policy = "default"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ps := c.policies[policy]
	if ps == nil {
		ps = &policyState{}
		c.policies[policy] = ps
	}
	ps.nextOK = time.Now().Add(time.Duration(secs) * time.Second)
}
