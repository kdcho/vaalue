package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProbeTradeSiteRates(t *testing.T) {
	// Simulated trade-site equivalence: 1 divine = 312 ex, 1 chaos = 11.4 ex.
	const (
		divValEx   = 312.0
		chaosValEx = 11.4
	)
	type queryPayload struct {
		Query struct {
			Name    string `json:"name"`
			Type    string `json:"type"`
			Filters struct {
				TradeFilters struct {
					Filters struct {
						Account *struct {
							Input string `json:"input"`
						} `json:"account"`
						Price *struct {
							Min    *int   `json:"min"`
							Max    *int   `json:"max"`
							Option string `json:"option"`
						} `json:"price"`
					} `json:"filters"`
				} `json:"trade_filters"`
			} `json:"filters"`
		} `json:"query"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/trade/search/"):
			var qp queryPayload
			if err := json.NewDecoder(r.Body).Decode(&qp); err != nil {
				t.Errorf("decode query: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			pf := qp.Query.Filters.TradeFilters.Filters.Price
			acc := qp.Query.Filters.TradeFilters.Filters.Account

			// Seed queries (no account filter).
			if acc == nil && pf != nil && pf.Option != "" {
				switch pf.Option {
				case "divine":
					_, _ = w.Write([]byte(`{"id":"q-div","total":1,"result":["div1"]}`))
				case "chaos":
					_, _ = w.Write([]byte(`{"id":"q-ch","total":1,"result":["ch1"]}`))
				default:
					_, _ = w.Write([]byte(`{"id":"q-none","total":0,"result":[]}`))
				}
				return
			}

			// Price-bound queries must omit "option" (Exalted Orb Equivalent).
			if pf != nil && pf.Option != "" {
				t.Errorf("expected omitted price option for equivalence probe, got %q", pf.Option)
			}

			var itemVal float64
			switch qp.Query.Name {
			case "Tabula Rasa":
				itemVal = divValEx
			case "Goldrim":
				itemVal = chaosValEx * 10
			default:
				_, _ = w.Write([]byte(`{"id":"q-unk","total":0,"result":[]}`))
				return
			}

			if pf == nil || pf.Max == nil || float64(*pf.Max) >= itemVal {
				_, _ = w.Write([]byte(`{"id":"q-hit","total":1,"result":["x"]}`))
			} else {
				_, _ = w.Write([]byte(`{"id":"q-miss","total":0,"result":[]}`))
			}

		case strings.HasPrefix(r.URL.Path, "/api/trade/fetch/div1"):
			_, _ = w.Write([]byte(`{"result":[{"id":"div1","listing":{"account":{"name":"SellerDiv#1"},"price":{"type":"~b/o","amount":1,"currency":"divine"}},"item":{"name":"Tabula Rasa","typeLine":"Simple Robe"}}]}`))

		case strings.HasPrefix(r.URL.Path, "/api/trade/fetch/ch1"):
			_, _ = w.Write([]byte(`{"result":[{"id":"ch1","listing":{"account":{"name":"SellerCh#2"},"price":{"type":"~b/o","amount":10,"currency":"chaos"}},"item":{"name":"Goldrim","typeLine":"Leather Cap"}}]}`))

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	c := NewClient("test-ua")
	c.SetBaseURL(srv.URL)

	got, err := c.ProbeTradeSiteRates(context.Background(), "Conquerors of Wraeclast", 330, 13.5, nil)
	if err != nil {
		t.Fatalf("ProbeTradeSiteRates: %v", err)
	}
	if got.Divine == nil || got.Divine.Low > divValEx || got.Divine.High < divValEx {
		t.Fatalf("divine bracket does not contain %.1f: %+v", divValEx, got.Divine)
	}
	if got.Chaos == nil || got.Chaos.Low > chaosValEx || got.Chaos.High < chaosValEx {
		t.Fatalf("chaos bracket does not contain %.1f: %+v", chaosValEx, got.Chaos)
	}
	if got.Divine.High-got.Divine.Low > 2.01 {
		t.Fatalf("divine bracket too wide: %+v", got.Divine)
	}
	if got.Chaos.High-got.Chaos.Low > 0.25 {
		t.Fatalf("chaos bracket too wide: %+v", got.Chaos)
	}
}
