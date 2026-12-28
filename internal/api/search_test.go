package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

const (
	// Real browser URL hash and server canonical ID from the PoE2 1.0 HAR.
	harURLHash = "H4sIAAAAAAAAClWOsQrDMAxE_-XmULJ08a-UUNRaCQbHdmWFEoz_vcRdbC3S6Q7eFWQlPTJMQUzqYoABhRN1ak6GeRTombj9LSaszivLZSx16eQ_9ux0d75JeYtyDpwvU4rhZmnbWC6ikDgdM0LCqLVO4M_h0s5Be4R1mV6eLcxKPvNQx6a2dhdg7vNcr_kBfwipavAAAAA"
	harAPIID   = "H4sIAAAAAAAAA1WOQQoDIQxF75L1UGbTjVcpQ0lrRgKOWs1QRLx71W6cbJKf98lPgSQoZwJVwAdh70ABugx1GaSBRwHJgcZewwI7W6HYwVa3Sf5tz0lP4xuFjI_5kvMlDN7dNBpDsSdGjCxXT1sR1NogfU4OBzmZIzQnfFnSoHa0iS7v6DDawe3OfV1rrx9_CKlq8AAAAA"
)

func TestDecodeQueryHash(t *testing.T) {
	raw, ok := DecodeQueryHash(harURLHash)
	if !ok {
		t.Fatal("expected HAR URL hash to decode as gzipped JSON")
	}
	var q struct {
		Status struct {
			Option string `json:"option"`
		} `json:"status"`
	}
	if err := json.Unmarshal(raw, &q); err != nil {
		t.Fatalf("unmarshaling decoded query: %v", err)
	}
	if q.Status.Option != "any" {
		t.Errorf("status.option = %q, want any", q.Status.Option)
	}

	// Legacy short hashes are not gzipped JSON and must return ok=false.
	if _, ok := DecodeQueryHash("PPZOgkGJIL"); ok {
		t.Error("expected legacy short hash to return ok=false")
	}
}

func TestResolveSearchCanonicalID(t *testing.T) {
	var gotPath, gotMethod, gotXRW, gotCT, gotReferer string
	var gotBody struct {
		Query map[string]any    `json:"query"`
		Sort  map[string]string `json:"sort"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		gotMethod = r.Method
		gotXRW = r.Header.Get("X-Requested-With")
		gotCT = r.Header.Get("Content-Type")
		gotReferer = r.Header.Get("Referer")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"` + harAPIID + `","complexity":10,"result":[],"total":633}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient("ua")
	c.SetBaseURL(srv.URL)
	rawURL := "https://pathofexile2.com/trade/search/poe2/Conquerors%20of%20Wraeclast/" + harURLHash + "/live"
	ref, err := ParseSearchURL(rawURL)
	if err != nil {
		t.Fatalf("ParseSearchURL: %v", err)
	}

	resolved, err := c.ResolveSearch(context.Background(), ref)
	if err != nil {
		t.Fatalf("ResolveSearch: %v", err)
	}
	if resolved.Hash != harAPIID {
		t.Errorf("resolved.Hash = %q, want %q", resolved.Hash, harAPIID)
	}
	if resolved.Raw != rawURL {
		t.Errorf("resolved.Raw = %q, want original %q", resolved.Raw, rawURL)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if gotPath != "/api/trade/search/poe2/Conquerors%20of%20Wraeclast" {
		t.Errorf("path = %q", gotPath)
	}
	if gotXRW != "XMLHttpRequest" || gotCT != "application/json" {
		t.Errorf("headers XRW=%q CT=%q", gotXRW, gotCT)
	}
	wantRef := "https://pathofexile2.com/trade/search/poe2/Conquerors%20of%20Wraeclast/" + harURLHash
	if gotReferer != wantRef {
		t.Errorf("Referer = %q, want %q", gotReferer, wantRef)
	}
	if gotBody.Sort["price"] != "asc" || gotBody.Query == nil {
		t.Errorf("unexpected POST body: %+v", gotBody)
	}
}

func TestResolveSearchSkipsLegacyHash(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	c := NewClient("ua")
	c.SetBaseURL(srv.URL)
	ref := SearchRef{Realm: "poe2", League: "Standard", Hash: "abc123XYZ", Raw: "https://pathofexile2.com/trade/search/poe2/Standard/abc123XYZ/live"}
	got, err := c.ResolveSearch(context.Background(), ref)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if called {
		t.Error("expected no HTTP call for legacy non-gzipped hash")
	}
	if got != ref {
		t.Errorf("got %+v, want %+v", got, ref)
	}
}

func TestResolveSearchAuthError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)

	c := NewClient("ua")
	c.SetBaseURL(srv.URL)
	ref := SearchRef{Realm: "poe2", League: "Conquerors of Wraeclast", Hash: harURLHash, Raw: "https://pathofexile2.com/trade/search/poe2/Conquerors%20of%20Wraeclast/" + harURLHash}
	_, err := c.ResolveSearch(context.Background(), ref)
	if !errors.Is(err, ErrAuth) {
		t.Fatalf("expected ErrAuth on 403, got %v", err)
	}
}
