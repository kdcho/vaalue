package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// MaxFetchBatch is the maximum number of listing IDs GGG accepts in a single
// GET /api/trade/fetch/<id1,id2,...> request. Batching 10 IDs into 1 HTTP call
// preserves 10x as much trade-fetch-request-limit budget.
const MaxFetchBatch = 10

// SearchQueryResult is the full JSON response from POST /api/trade/search/<realm>/<league>.
type SearchQueryResult struct {
	ID         string   `json:"id"`
	Complexity int      `json:"complexity"`
	Total      int      `json:"total"`
	Result     []string `json:"result"`
}

// SearchQuery runs an authenticated PoE2 trade search query and returns the
// canonical query ID, total hit count, and up to 100 matching listing IDs.
func (c *Client) SearchQuery(ctx context.Context, realm, league string, query json.RawMessage, sortOrder map[string]string) (SearchQueryResult, error) {
	if strings.TrimSpace(realm) == "" {
		realm = "poe2"
	}
	if strings.TrimSpace(league) == "" {
		return SearchQueryResult{}, fmt.Errorf("league is required")
	}
	if len(sortOrder) == 0 {
		sortOrder = map[string]string{"price": "asc"}
	}

	payload, err := json.Marshal(searchRequest{
		Query: query,
		Sort:  sortOrder,
	})
	if err != nil {
		return SearchQueryResult{}, fmt.Errorf("marshaling search query: %w", err)
	}

	ref := SearchRef{Realm: realm, League: league}
	referer := fmt.Sprintf("%s/trade/search/%s/%s", c.baseURL, realm, url.PathEscape(league))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.SearchURL(ref), bytes.NewReader(payload))
	if err != nil {
		return SearchQueryResult{}, err
	}
	for k, vs := range c.Headers(referer) {
		req.Header[k] = vs
	}
	applyXHRHeaders(req)
	req.Header.Set("Content-Type", "application/json")

	body, err := c.do(req, policySearch)
	if err != nil {
		return SearchQueryResult{}, fmt.Errorf("trade search failed: %w", err)
	}

	var out SearchQueryResult
	if err := json.Unmarshal(body, &out); err != nil {
		return SearchQueryResult{}, fmt.Errorf("decoding trade search response: %w", err)
	}
	return out, nil
}

// FetchBatch fetches up to MaxFetchBatch (10) listings in a single HTTP request.
// If len(ids) > MaxFetchBatch, only the first MaxFetchBatch IDs are fetched per
// call so callers control pagination explicitly.
func (c *Client) FetchBatch(ctx context.Context, ref SearchRef, ids []string) ([]Result, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > MaxFetchBatch {
		ids = ids[:MaxFetchBatch]
	}
	referer := ref.Raw
	if referer == "" {
		referer = fmt.Sprintf("%s/trade/search/%s/%s/%s", c.baseURL, ref.Realm, url.PathEscape(ref.League), ref.Hash)
	}
	body, err := c.get(ctx, c.FetchURL(ref, ids), referer, policyFetch)
	if err != nil {
		return nil, fmt.Errorf("batch fetch (%d items): %w", len(ids), err)
	}
	var fr FetchResponse
	if err := json.Unmarshal(body, &fr); err != nil {
		return nil, fmt.Errorf("decoding batch fetch response: %w", err)
	}
	return fr.Result, nil
}

// GetTradeData fetches one of GGG's static trade metadata endpoints
// (e.g. "stats", "items", "static") using the authenticated HTTP/2 pool.
func (c *Client) GetTradeData(ctx context.Context, resource string) ([]byte, error) {
	resource = strings.TrimLeft(strings.TrimSpace(resource), "/")
	if resource == "" {
		return nil, fmt.Errorf("trade data resource is required")
	}
	u := fmt.Sprintf("%s/api/trade/data/%s", c.baseURL, resource)
	referer := fmt.Sprintf("%s/trade/search/poe2", c.baseURL)
	return c.get(ctx, u, referer, policyData)
}
