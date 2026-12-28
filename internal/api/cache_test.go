package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestQueryCachePersistsAndSkipsPOST(t *testing.T) {
	dir := t.TempDir()
	cachePath := filepath.Join(dir, "query_cache.json")

	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"` + harAPIID + `","result":[],"total":1}`))
	}))
	t.Cleanup(srv.Close)

	rawURL := "https://pathofexile2.com/trade/search/poe2/Conquerors%20of%20Wraeclast/" + harURLHash
	ref, err := ParseSearchURL(rawURL)
	if err != nil {
		t.Fatal(err)
	}

	c1 := NewClient("ua")
	c1.SetBaseURL(srv.URL)
	c1.SetQueryCache(LoadQueryCache(cachePath))
	res1, err := c1.ResolveSearch(context.Background(), ref)
	if err != nil {
		t.Fatalf("c1.ResolveSearch: %v", err)
	}
	if res1.Hash != harAPIID || posts.Load() != 1 {
		t.Fatalf("res1=%q posts=%d", res1.Hash, posts.Load())
	}

	c2 := NewClient("ua")
	c2.SetBaseURL(srv.URL)
	c2.SetQueryCache(LoadQueryCache(cachePath))
	res2, err := c2.ResolveSearch(context.Background(), ref)
	if err != nil {
		t.Fatalf("c2.ResolveSearch: %v", err)
	}
	if res2.Hash != harAPIID || posts.Load() != 1 {
		t.Fatalf("expected disk cache hit with 0 new POSTs: res2=%q posts=%d", res2.Hash, posts.Load())
	}
}

func TestPerPolicyRateLimitIsolation(t *testing.T) {
	c := NewClient("ua")
	c.mu.Lock()
	c.policies[policySearch] = &policyState{nextOK: time.Now().Add(30 * time.Second)}
	c.mu.Unlock()

	start := time.Now()
	if err := c.waitForRateLimit(context.Background(), policyFetch); err != nil {
		t.Fatalf("waitForRateLimit(fetch): %v", err)
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("fetch blocked for %v due to unrelated search policy backoff", elapsed)
	}
}
