package tradebrowser

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestValidateTargetURL(t *testing.T) {
	cases := []struct {
		raw     string
		wantRel string
		wantErr bool
	}{
		{"https://pathofexile2.com/api/trade/data/stats", "/api/trade/data/stats", false},
		{"https://pathofexile2.com/api/trade/fetch/abc,def?query=xyz&realm=poe2", "/api/trade/fetch/abc,def?query=xyz&realm=poe2", false},
		{"http://pathofexile2.com/api/trade/data/stats", "", true},
		{"https://example.com/api/trade/data/stats", "", true},
		{"https://evil-pathofexile2.com/api/trade/data/stats", "", true},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.raw, err)
		}
		got, err := validateTargetURL(u)
		if tc.wantErr {
			if err == nil {
				t.Errorf("validateTargetURL(%q) = %q, want error", tc.raw, got)
			}
			continue
		}
		if err != nil || got != tc.wantRel {
			t.Errorf("validateTargetURL(%q) = (%q, %v), want (%q, nil)", tc.raw, got, err, tc.wantRel)
		}
	}
}

func TestSafeForwardHeaders(t *testing.T) {
	in := http.Header{}
	in.Set("Accept", "application/json")
	in.Set("Content-Type", "application/json")
	in.Set("X-Requested-With", "XMLHttpRequest")
	in.Set("Cookie", "should_not_be_forwarded")
	in.Set("User-Agent", "custom-ua")
	in.Set("Origin", "https://pathofexile2.com")

	got := safeForwardHeaders(in)
	if got["Accept"] != "application/json" || got["Content-Type"] != "application/json" || got["X-Requested-With"] != "XMLHttpRequest" {
		t.Fatalf("missing expected headers: %+v", got)
	}
	for _, forbidden := range []string{"Cookie", "User-Agent", "Origin"} {
		if _, ok := got[forbidden]; ok {
			t.Errorf("forbidden header %q was forwarded", forbidden)
		}
	}
}

func TestBuildFetchScript(t *testing.T) {
	js, err := buildFetchScript("42", "POST", "/api/trade/search/poe2/Standard", map[string]string{
		"Content-Type": "application/json",
	}, `{"query":{"name":"Headhunter"}}`)
	if err != nil {
		t.Fatalf("buildFetchScript: %v", err)
	}
	for _, want := range []string{
		`const id = "42";`,
		`window.location.origin !== "https://pathofexile2.com"`,
		`credentials: "include"`,
		`"/api/trade/search/poe2/Standard"`,
		`Headhunter`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("generated script missing %q:\n%s", want, js)
		}
	}
}

func TestDetectSignedInFromHeaders(t *testing.T) {
	h1 := http.Header{}
	h1.Set("X-Rate-Limit-Rules", "Account,Ip")
	if signedIn, known := detectSignedInFromHeaders(h1); !known || !signedIn {
		t.Errorf("Account,Ip => (%v, %v), want (true, true)", signedIn, known)
	}

	h2 := http.Header{}
	h2.Set("X-Rate-Limit-Rules", "Ip")
	if signedIn, known := detectSignedInFromHeaders(h2); !known || signedIn {
		t.Errorf("Ip => (%v, %v), want (false, true)", signedIn, known)
	}

	h3 := http.Header{}
	if signedIn, known := detectSignedInFromHeaders(h3); known || signedIn {
		t.Errorf("empty => (%v, %v), want (false, false)", signedIn, known)
	}
}

func TestResponseToHTTP(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://pathofexile2.com/api/trade/data/stats", nil)
	resp := responseToHTTP(req, bridgeMessage{
		Type:   "fetch",
		ID:     "1",
		Status: 200,
		Headers: map[string][]string{
			"x-rate-limit-policy":   {"trade-data-request-limit"},
			"x-rate-limit-rules":    {"Ip"},
			"x-rate-limit-ip":       {"10:10:60"},
			"x-rate-limit-ip-state": {"1:10:0"},
		},
		Body: `{"result":[]}`,
	})
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("StatusCode = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("X-Rate-Limit-Policy"); got != "trade-data-request-limit" {
		t.Errorf("X-Rate-Limit-Policy = %q", got)
	}
	if got := resp.Header.Get("X-Rate-Limit-Ip"); got != "10:10:60" {
		t.Errorf("X-Rate-Limit-Ip = %q", got)
	}
	raw, _ := io.ReadAll(resp.Body)
	if string(raw) != `{"result":[]}` {
		t.Errorf("body = %q", string(raw))
	}
}

func TestFormatWindowTitle(t *testing.T) {
	if got := formatWindowTitle("https://www.pathofexile.com/login"); got != "Vaalue Trade Browser — https://www.pathofexile.com/login" {
		t.Errorf("got %q", got)
	}
	if got := formatWindowTitle("http://insecure.example"); got != baseWindowTitle {
		t.Errorf("expected base title for non-HTTPS, got %q", got)
	}
	if got := formatWindowTitle(""); got != baseWindowTitle {
		t.Errorf("expected base title for empty, got %q", got)
	}
}
