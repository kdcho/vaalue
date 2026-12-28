package api

import (
	"fmt"
	"net/url"
	"strings"
)

// SearchRef identifies a parsed trade search URL.
type SearchRef struct {
	Realm  string // e.g. "poe2"
	League string // decoded, e.g. "Conquerors of Wraeclast"
	Hash   string // e.g. "H4sI..." (gzipped query JSON) or legacy short ID
	Raw    string // original URL (used as the Referer header)
}

// ParseSearchURL extracts the realm, league and query hash from a trade URL of
// the form:
//
//	https://pathofexile2.com/trade/search/<realm>/<League>/<hash>
//
// League segments may be percent-encoded (e.g. "Conquerors%20of%20Wraeclast").
func ParseSearchURL(raw string) (SearchRef, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return SearchRef{}, fmt.Errorf("invalid URL %q: %w", raw, err)
	}

	parts := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
	idx := -1
	for i, p := range parts {
		if p == "search" {
			idx = i
			break
		}
	}
	if idx < 0 || len(parts) < idx+4 {
		return SearchRef{}, fmt.Errorf("URL is not a trade search link: %q", raw)
	}

	realm := parts[idx+1]
	leagueEnc := parts[idx+2]
	hash := parts[idx+3]

	league, err := url.PathUnescape(leagueEnc)
	if err != nil {
		return SearchRef{}, fmt.Errorf("decoding league %q: %w", leagueEnc, err)
	}
	if realm == "" || league == "" || hash == "" {
		return SearchRef{}, fmt.Errorf("URL missing realm/league/hash: %q", raw)
	}

	return SearchRef{Realm: realm, League: league, Hash: hash, Raw: raw}, nil
}
