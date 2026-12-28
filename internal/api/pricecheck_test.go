package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRateLimitSnapshotAndLongWindow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Rate-Limit-Policy", policySearch)
		w.Header().Set("X-Rate-Limit-Rules", "Account")
		w.Header().Set("X-Rate-Limit-Account", "5:12:60,15:62:60,30:302:120,600:21602:300")
		w.Header().Set("X-Rate-Limit-Account-State", "1:12:0,2:62:0,8:302:0,69:21602:0")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"q123","total":42,"result":["id1","id2"]}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient("ua")
	c.SetBaseURL(srv.URL)

	res, err := c.SearchQuery(context.Background(), "poe2", "Standard", json.RawMessage(`{"status":{"option":"securable"}}`), nil)
	if err != nil {
		t.Fatalf("SearchQuery: %v", err)
	}
	if res.ID != "q123" || res.Total != 42 || len(res.Result) != 2 {
		t.Fatalf("unexpected SearchQueryResult: %+v", res)
	}

	snaps := c.RateLimitSnapshot()
	if len(snaps) != 1 || snaps[0].Policy != policySearch {
		t.Fatalf("unexpected snapshots: %+v", snaps)
	}
	if len(snaps[0].Windows) != 4 {
		t.Fatalf("expected 4 windows (incl 21602s), got %d: %+v", len(snaps[0].Windows), snaps[0].Windows)
	}
	last := snaps[0].Windows[3]
	if last.Hits != 69 || last.Max != 600 || last.PeriodSec != 21602 {
		t.Errorf("6h window = %+v, want 69/600 over 21602s", last)
	}
}

func TestFetchBatchCapsTo10(t *testing.T) {
	var fetchedPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetchedPath = r.URL.Path
		w.Header().Set("X-Rate-Limit-Policy", policyFetch)
		w.Header().Set("X-Rate-Limit-Rules", "Account")
		w.Header().Set("X-Rate-Limit-Account", "12:6:60,16:14:60,50:302:120,1000:21602:300")
		w.Header().Set("X-Rate-Limit-Account-State", "2:6:0,2:14:0,10:302:0,20:21602:0")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":[{"id":"a1","listing":{"method":"psapi","fee":500,"price":{"type":"~b/o","amount":2,"currency":"divine"},"account":{"name":"S1"}},"item":{"name":"Test","typeLine":"Ring","rarity":"Rare","ilvl":82,"corrupted":true,"sockets":[{"group":0,"type":"R"}],"explicitMods":[{"description":"+80 to maximum [Life|Life]","hash":"explicit.stat_3299347043","mods":[{"name":"Vigorous","tier":"P1"}]}]}}]}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient("ua")
	c.SetBaseURL(srv.URL)

	ref := SearchRef{Realm: "poe2", League: "Standard", Hash: "q123"}
	ids := []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9", "a10", "a11", "a12"}

	got, err := c.FetchBatch(context.Background(), ref, ids)
	if err != nil {
		t.Fatalf("FetchBatch failed: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 result, got %d", len(got))
	}
	if !strings.HasSuffix(fetchedPath, "/a1,a2,a3,a4,a5,a6,a7,a8,a9,a10") {
		t.Errorf("FetchBatch did not cap to 10 IDs: path=%q", fetchedPath)
	}
	if got[0].Item.Corrupted != true || len(got[0].Item.Sockets) != 1 {
		t.Errorf("extended item fields not decoded: %+v", got[0].Item)
	}
	if len(got[0].Item.ExplicitMods) != 1 || got[0].Item.ExplicitMods[0].Hash != "explicit.stat_3299347043" || len(got[0].Item.ExplicitMods[0].Mods) != 1 || got[0].Item.ExplicitMods[0].Mods[0].Tier != "P1" {
		t.Errorf("mod metadata not preserved: %+v", got[0].Item.ExplicitMods)
	}
}
