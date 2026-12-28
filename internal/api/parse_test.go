package api

import "testing"

func TestParseSearchURL(t *testing.T) {
	tests := []struct {
		name                string
		raw                 string
		realm, league, hash string
		wantErr             bool
	}{
		{
			name:   "standard poe2 1.0",
			raw:    "https://pathofexile2.com/trade/search/poe2/Conquerors%20of%20Wraeclast/H4sIAAAAAAAAClWOsQrDMAxE_-XmULJ08a-UUNRaCQbHdmWFEoz_vcRdbC3S6Q7eFWQlPTJMQUzqYoABhRN1ak6GeRTombj9LSaszivLZSx16eQ_9ux0d75JeYtyDpwvU4rhZmnbWC6ikDgdM0LCqLVO4M_h0s5Be4R1mV6eLcxKPvNQx6a2dhdg7vNcr_kBfwipavAAAAA",
			realm:  "poe2", league: "Conquerors of Wraeclast", hash: "H4sIAAAAAAAAClWOsQrDMAxE_-XmULJ08a-UUNRaCQbHdmWFEoz_vcRdbC3S6Q7eFWQlPTJMQUzqYoABhRN1ak6GeRTombj9LSaszivLZSx16eQ_9ux0d75JeYtyDpwvU4rhZmnbWC6ikDgdM0LCqLVO4M_h0s5Be4R1mV6eLcxKPvNQx6a2dhdg7vNcr_kBfwipavAAAAA",
		},
		{
			name:   "legacy trade2 standard",
			raw:    "https://www.pathofexile.com/trade2/search/poe2/Standard/abc123XYZ",
			realm:  "poe2", league: "Standard", hash: "abc123XYZ",
		},
		{
			name:   "encoded league",
			raw:    "https://pathofexile2.com/trade/search/poe2/Conquerors%20of%20Wraeclast/PPZOgkGJIL",
			realm:  "poe2", league: "Conquerors of Wraeclast", hash: "PPZOgkGJIL",
		},
		{
			name:    "not a search url",
			raw:     "https://www.pathofexile.com/account",
			wantErr: true,
		},
		{
			name:    "missing hash",
			raw:     "https://www.pathofexile.com/trade2/search/poe2/Standard",
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ref, err := ParseSearchURL(tt.raw)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", ref)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ref.Realm != tt.realm || ref.League != tt.league || ref.Hash != tt.hash {
				t.Fatalf("got realm=%q league=%q hash=%q, want %q/%q/%q",
					ref.Realm, ref.League, ref.Hash, tt.realm, tt.league, tt.hash)
			}
		})
	}
}

func TestHeadersAndUserAgent(t *testing.T) {
	c := NewClient("Vaalue/1.0.0")
	h := c.Headers("https://pathofexile2.com/trade/search/poe2/Standard/x")

	if got := h.Get("User-Agent"); got != "Vaalue/1.0.0" {
		t.Errorf("User-Agent = %q", got)
	}
	if got := h.Get("Origin"); got != "https://pathofexile2.com" {
		t.Errorf("Origin = %q", got)
	}
	if h.Get("Referer") == "" {
		t.Error("Referer not set")
	}
}

func TestDefaultEndpointURLs(t *testing.T) {
	c := NewClient("ua")
	ref := SearchRef{Realm: "poe2", League: "Conquerors of Wraeclast", Hash: "abc"}
	if got, want := c.SearchURL(ref), "https://pathofexile2.com/api/trade/search/poe2/Conquerors%20of%20Wraeclast"; got != want {
		t.Errorf("SearchURL = %q, want %q", got, want)
	}
	if got, want := c.FetchURL(ref, []string{"tok1"}), "https://pathofexile2.com/api/trade/fetch/tok1?query=abc&realm=poe2"; got != want {
		t.Errorf("FetchURL = %q, want %q", got, want)
	}
}

func TestComputeBackoff(t *testing.T) {
	limit := "15:60:60,75:600:120,300:3600:900,900:21600:3600"
	if d := computeBackoff(limit, "1:60:0,4:600:0,4:3600:0,13:21600:0"); d != 0 {
		t.Errorf("expected no backoff, got %v", d)
	}
	if d := computeBackoff(limit, "15:60:0,20:600:0,20:3600:0,20:21600:0"); d <= 0 {
		t.Errorf("expected backoff when at cap, got %v", d)
	}
	if d := computeBackoff(limit, "0:60:30,0:600:0,0:3600:0,0:21600:0"); d <= 0 {
		t.Errorf("expected backoff from active penalty, got %v", d)
	}
}
