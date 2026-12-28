package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const maxQueryJSONBytes = 1 << 20 // 1 MiB safety cap on gunzipped search queries

// DecodeQueryHash decodes a PoE2 1.0 browser search URL hash (base64url-encoded
// gzipped query JSON, typically starting with "H4sI"). It returns (rawJSON, true)
// when hash is a valid gzipped JSON payload, or (nil, false) for legacy short
// hashes that are not gzip-encoded.
func DecodeQueryHash(hash string) (json.RawMessage, bool) {
	trimmed := strings.TrimRight(strings.TrimSpace(hash), "=")
	if trimmed == "" {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(trimmed)
	if err != nil || len(raw) < 2 || raw[0] != 0x1f || raw[1] != 0x8b {
		return nil, false
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, false
	}
	defer gz.Close()

	plain, err := io.ReadAll(io.LimitReader(gz, maxQueryJSONBytes+1))
	if err != nil || len(plain) == 0 || len(plain) > maxQueryJSONBytes {
		return nil, false
	}
	if !json.Valid(plain) {
		return nil, false
	}
	return json.RawMessage(plain), true
}

// searchRequest is the POST body sent to /api/trade/search/<realm>/<league>.
type searchRequest struct {
	Query json.RawMessage   `json:"query"`
	Sort  map[string]string `json:"sort"`
}

// searchResponse is the subset of the /api/trade/search JSON we need.
type searchResponse struct {
	ID string `json:"id"`
}

// ResolveSearch resolves a browser-encoded PoE2 1.0 search URL hash (gzipped
// query JSON) into the server's canonical query ID by POSTing the decoded query
// to /api/trade/search/<realm>/<league>, matching the browser's startup flow 1:1.
//
// If a QueryCache is attached and holds a cached canonical ID for this ref, it
// returns immediately with no network call. Legacy non-gzipped hashes are
// returned unchanged with no network call.
// The returned SearchRef keeps the original ref.Raw for Referer headers.
func (c *Client) ResolveSearch(ctx context.Context, ref SearchRef) (SearchRef, error) {
	queryJSON, ok := DecodeQueryHash(ref.Hash)
	if !ok {
		return ref, nil
	}
	if cachedID, hit := c.queryCache.Get(ref); hit {
		resolved := ref
		resolved.Hash = cachedID
		return resolved, nil
	}

	payload, err := json.Marshal(searchRequest{
		Query: queryJSON,
		Sort:  map[string]string{"price": "asc"},
	})
	if err != nil {
		return SearchRef{}, fmt.Errorf("marshaling search query: %w", err)
	}

	referer := strings.TrimSuffix(ref.Raw, "/live")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.SearchURL(ref), bytes.NewReader(payload))
	if err != nil {
		return SearchRef{}, err
	}
	for k, vs := range c.Headers(referer) {
		req.Header[k] = vs
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")

	body, err := c.do(req, policySearch)
	if err != nil {
		return SearchRef{}, fmt.Errorf("resolving search query: %w", err)
	}

	var sr searchResponse
	if err := json.Unmarshal(body, &sr); err != nil {
		return SearchRef{}, fmt.Errorf("decoding search response: %w", err)
	}
	if sr.ID == "" {
		return SearchRef{}, fmt.Errorf("search response missing id")
	}

	c.queryCache.Set(ref, sr.ID)

	resolved := ref
	resolved.Hash = sr.ID
	return resolved, nil
}
