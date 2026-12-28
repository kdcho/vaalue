// Package tradedata synchronizes, disk-caches, and indexes GGG's official PoE2
// trade metadata endpoints (/api/trade/data/stats, /items, /static) so clipboard
// item text maps cleanly to live Trade API stat IDs across game patches.
package tradedata

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const defaultCacheTTL = 24 * time.Hour

// Fetcher is satisfied by *api.Client.GetTradeData.
type Fetcher interface {
	GetTradeData(ctx context.Context, resource string) ([]byte, error)
}

// StatOption represents one selectable option on an option-valued stat (e.g.
// Anoint "Allocates #").
type StatOption struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
}

// StatEntry is a single GGG stat filter definition.
type StatEntry struct {
	ID      string       `json:"id"`
	Text    string       `json:"text"`
	Type    string       `json:"type"`
	Options []StatOption `json:"options,omitempty"`
}

// ItemEntry is one item record from /api/trade/data/items.
type ItemEntry struct {
	Name     string `json:"name,omitempty"`
	Type     string `json:"type"`
	Text     string `json:"text"`
	Category string `json:"category"`
	Unique   bool   `json:"unique,omitempty"`
}

// StaticEntry is one icon/currency entry from /api/trade/data/static.
type StaticEntry struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Image string `json:"image,omitempty"`
}

type diskCache struct {
	Version   int           `json:"version"`
	FetchedAt int64         `json:"fetchedAtMs"`
	Stats     []StatEntry   `json:"stats"`
	Items     []ItemEntry   `json:"items"`
	Static    []StaticEntry `json:"static"`
}

const cacheVersion = 1

// Store owns the synchronized GGG trade metadata and its fast lookup indexes.
type Store struct {
	cachePath string
	ttl       time.Duration

	mu        sync.RWMutex
	idx       *Index
	fetchedAt time.Time
	source    string // "builtin", "cache", or "live"
	lastErr   string
}

// NewStore creates a Store backed by cachePath (may be empty for memory-only).
// It immediately loads any existing disk cache, falling back to a built-in core
// PoE2 stat index until Sync completes.
func NewStore(cachePath string) *Store {
	s := &Store{
		cachePath: cachePath,
		ttl:       defaultCacheTTL,
		idx:       BuildIndex(builtinStats(), nil, nil),
		source:    "builtin",
	}
	if cachePath != "" {
		if dc, err := loadDiskCache(cachePath); err == nil && len(dc.Stats) > 0 {
			s.idx = BuildIndex(dc.Stats, dc.Items, dc.Static)
			s.fetchedAt = time.UnixMilli(dc.FetchedAt)
			s.source = "cache"
		}
	}
	return s
}

// Status returns a lightweight snapshot of the store's sync health.
type Status struct {
	Source      string `json:"source"`
	StatCount   int    `json:"statCount"`
	ItemCount   int    `json:"itemCount"`
	FetchedAtMs int64  `json:"fetchedAtMs"`
	LastError   string `json:"lastError,omitempty"`
}

// Status reports current metadata counts and freshness.
func (s *Store) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var ts int64
	if !s.fetchedAt.IsZero() {
		ts = s.fetchedAt.UnixMilli()
	}
	return Status{
		Source:      s.source,
		StatCount:   s.idx.StatCount(),
		ItemCount:   s.idx.ItemCount(),
		FetchedAtMs: ts,
		LastError:   s.lastErr,
	}
}

// Index returns the current immutable lookup index (safe for concurrent reads).
func (s *Store) Index() *Index {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.idx
}

// Sync refreshes stats, items, and static data from GGG if the cache is missing,
// expired, or force is true. Errors are non-fatal (existing cache/builtin stays active).
func (s *Store) Sync(ctx context.Context, fetcher Fetcher, force bool) error {
	if fetcher == nil {
		return fmt.Errorf("trade data fetcher is nil")
	}
	s.mu.RLock()
	fresh := !force && s.source != "builtin" && !s.fetchedAt.IsZero() && time.Since(s.fetchedAt) < s.ttl
	s.mu.RUnlock()
	if fresh {
		return nil
	}

	statsRaw, err := fetcher.GetTradeData(ctx, "stats")
	if err != nil {
		s.recordErr(err)
		return fmt.Errorf("fetching trade stats: %w", err)
	}
	stats, err := parseStatsPayload(statsRaw)
	if err != nil {
		s.recordErr(err)
		return fmt.Errorf("parsing trade stats: %w", err)
	}

	var items []ItemEntry
	if itemsRaw, err := fetcher.GetTradeData(ctx, "items"); err == nil {
		if parsed, perr := parseItemsPayload(itemsRaw); perr == nil {
			items = parsed
		}
	}

	var statics []StaticEntry
	if staticRaw, err := fetcher.GetTradeData(ctx, "static"); err == nil {
		if parsed, perr := parseStaticPayload(staticRaw); perr == nil {
			statics = parsed
		}
	}

	now := time.Now()
	newIdx := BuildIndex(stats, items, statics)

	s.mu.Lock()
	s.idx = newIdx
	s.fetchedAt = now
	s.source = "live"
	s.lastErr = ""
	s.mu.Unlock()

	if s.cachePath != "" {
		_ = saveDiskCache(s.cachePath, diskCache{
			Version:   cacheVersion,
			FetchedAt: now.UnixMilli(),
			Stats:     stats,
			Items:     items,
			Static:    statics,
		})
	}
	return nil
}

func (s *Store) recordErr(err error) {
	s.mu.Lock()
	s.lastErr = err.Error()
	s.mu.Unlock()
}

// --- GGG JSON wire decoders ----------------------------------------------

type rawStatsResponse struct {
	Result []struct {
		ID      string `json:"id"`
		Label   string `json:"label"`
		Entries []struct {
			ID     string `json:"id"`
			Text   string `json:"text"`
			Type   string `json:"type"`
			Option *struct {
				Options []struct {
					ID   any    `json:"id"`
					Text string `json:"text"`
				} `json:"options"`
			} `json:"option"`
		} `json:"entries"`
	} `json:"result"`
}

func parseStatsPayload(raw []byte) ([]StatEntry, error) {
	var resp rawStatsResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	var out []StatEntry
	for _, grp := range resp.Result {
		grpType := strings.ToLower(strings.TrimSpace(grp.ID))
		for _, e := range grp.Entries {
			if e.ID == "" || e.Text == "" {
				continue
			}
			typ := strings.ToLower(strings.TrimSpace(e.Type))
			if typ == "" {
				typ = grpType
			}
			se := StatEntry{
				ID:   e.ID,
				Text: e.Text,
				Type: typ,
			}
			if e.Option != nil && len(e.Option.Options) > 0 {
				se.Options = make([]StatOption, 0, len(e.Option.Options))
				for _, opt := range e.Option.Options {
					if opt.Text == "" {
						continue
					}
					var id int
					switch v := opt.ID.(type) {
					case float64:
						id = int(v)
					}
					se.Options = append(se.Options, StatOption{ID: id, Text: opt.Text})
				}
			}
			out = append(out, se)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty stats payload")
	}
	return out, nil
}

type rawItemsResponse struct {
	Result []struct {
		ID      string `json:"id"`
		Label   string `json:"label"`
		Entries []struct {
			Name  string `json:"name"`
			Type  string `json:"type"`
			Text  string `json:"text"`
			Flags struct {
				Unique bool `json:"unique"`
			} `json:"flags"`
		} `json:"entries"`
	} `json:"result"`
}

func parseItemsPayload(raw []byte) ([]ItemEntry, error) {
	var resp rawItemsResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	var out []ItemEntry
	for _, grp := range resp.Result {
		cat := strings.ToLower(strings.TrimSpace(grp.ID))
		for _, e := range grp.Entries {
			if e.Type == "" && e.Name == "" {
				continue
			}
			out = append(out, ItemEntry{
				Name:     e.Name,
				Type:     e.Type,
				Text:     e.Text,
				Category: cat,
				Unique:   e.Flags.Unique,
			})
		}
	}
	return out, nil
}

type rawStaticResponse struct {
	Result []struct {
		ID      string `json:"id"`
		Entries []struct {
			ID    string `json:"id"`
			Text  string `json:"text"`
			Image string `json:"image"`
		} `json:"entries"`
	} `json:"result"`
}

func parseStaticPayload(raw []byte) ([]StaticEntry, error) {
	var resp rawStaticResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	var out []StaticEntry
	for _, grp := range resp.Result {
		for _, e := range grp.Entries {
			if e.ID == "" {
				continue
			}
			img := strings.TrimSpace(e.Image)
			if strings.HasPrefix(img, "/") {
				img = "https://web.poecdn.com" + img
			}
			out = append(out, StaticEntry{
				ID:    e.ID,
				Text:  e.Text,
				Image: img,
			})
		}
	}
	return out, nil
}

func loadDiskCache(path string) (diskCache, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return diskCache{}, err
	}
	var dc diskCache
	if err := json.Unmarshal(raw, &dc); err != nil {
		return diskCache{}, err
	}
	if dc.Version != cacheVersion {
		return diskCache{}, fmt.Errorf("cache version mismatch")
	}
	return dc, nil
}

func saveDiskCache(path string, dc diskCache) error {
	raw, err := json.Marshal(dc)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0755)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// builtinStats provides a baseline set of common PoE2 trade stat definitions
// used before the first live /api/trade/data/stats sync completes (and in offline tests).
func builtinStats() []StatEntry {
	return []StatEntry{
		{ID: "explicit.stat_3299347043", Text: "+# to maximum Life", Type: "explicit"},
		{ID: "explicit.stat_1050105434", Text: "+# to maximum Mana", Type: "explicit"},
		{ID: "explicit.stat_3489782002", Text: "+# to maximum Energy Shield", Type: "explicit"},
		{ID: "explicit.stat_4052037485", Text: "+# to maximum Energy Shield (Local)", Type: "explicit"},
		{ID: "explicit.stat_4015621042", Text: "#% increased Energy Shield (Local)", Type: "explicit"},
		{ID: "explicit.stat_3484657501", Text: "+# to Armour (Local)", Type: "explicit"},
		{ID: "explicit.stat_1062208444", Text: "#% increased Armour (Local)", Type: "explicit"},
		{ID: "explicit.stat_53045048", Text: "+# to Evasion Rating (Local)", Type: "explicit"},
		{ID: "explicit.stat_124859000", Text: "#% increased Evasion Rating (Local)", Type: "explicit"},
		{ID: "explicit.stat_3981240776", Text: "+# to Spirit", Type: "explicit"},
		{ID: "explicit.stat_3372524247", Text: "+#% to Fire Resistance", Type: "explicit"},
		{ID: "explicit.stat_4220027924", Text: "+#% to Cold Resistance", Type: "explicit"},
		{ID: "explicit.stat_1671376347", Text: "+#% to Lightning Resistance", Type: "explicit"},
		{ID: "explicit.stat_2923486259", Text: "+#% to Chaos Resistance", Type: "explicit"},
		{ID: "explicit.stat_2901986750", Text: "+#% to all Elemental Resistances", Type: "explicit"},
		{ID: "explicit.stat_4080418644", Text: "+# to Strength", Type: "explicit"},
		{ID: "explicit.stat_3261801346", Text: "+# to Dexterity", Type: "explicit"},
		{ID: "explicit.stat_328541901", Text: "+# to Intelligence", Type: "explicit"},
		{ID: "explicit.stat_1379411836", Text: "+# to all Attributes", Type: "explicit"},
		{ID: "explicit.stat_2250533757", Text: "#% increased Movement Speed", Type: "explicit"},
		{ID: "explicit.stat_3917489142", Text: "#% increased Rarity of Items found", Type: "explicit"},
		{ID: "explicit.stat_1509134228", Text: "#% increased Physical Damage (Local)", Type: "explicit"},
		{ID: "explicit.stat_293638271", Text: "#% increased Physical Damage", Type: "explicit"},
		{ID: "explicit.stat_1940865751", Text: "Adds # to # Physical Damage (Local)", Type: "explicit"},
		{ID: "explicit.stat_3032590688", Text: "Adds # to # Physical Damage to Attacks", Type: "explicit"},
		{ID: "explicit.stat_709508406", Text: "Adds # to # Fire Damage (Local)", Type: "explicit"},
		{ID: "explicit.stat_1573130764", Text: "Adds # to # Fire Damage to Attacks", Type: "explicit"},
		{ID: "explicit.stat_1037193709", Text: "Adds # to # Cold Damage (Local)", Type: "explicit"},
		{ID: "explicit.stat_4067062424", Text: "Adds # to # Cold Damage to Attacks", Type: "explicit"},
		{ID: "explicit.stat_3336890334", Text: "Adds # to # Lightning Damage (Local)", Type: "explicit"},
		{ID: "explicit.stat_1754445556", Text: "Adds # to # Lightning Damage to Attacks", Type: "explicit"},
		{ID: "explicit.stat_210067635", Text: "#% increased Attack Speed (Local)", Type: "explicit"},
		{ID: "explicit.stat_681332047", Text: "#% increased Attack Speed", Type: "explicit"},
		{ID: "explicit.stat_2891184298", Text: "#% increased Cast Speed", Type: "explicit"},
		{ID: "explicit.stat_2375316951", Text: "#% increased Critical Hit Chance (Local)", Type: "explicit"},
		{ID: "explicit.stat_587431675", Text: "#% increased Critical Hit Chance", Type: "explicit"},
		{ID: "explicit.stat_3556824919", Text: "#% increased Critical Damage Bonus", Type: "explicit"},
		{ID: "explicit.stat_9187492", Text: "+# to Level of all Melee Skills", Type: "explicit"},
		{ID: "explicit.stat_124131830", Text: "+# to Level of all Spell Skills", Type: "explicit"},
		{ID: "explicit.stat_2422708892", Text: "+# to Level of all Projectile Skills", Type: "explicit"},
		{ID: "explicit.stat_3885634897", Text: "+# to Level of all Minion Skills", Type: "explicit"},
		{ID: "explicit.stat_2974417149", Text: "#% increased Spell Damage", Type: "explicit"},
		{ID: "explicit.stat_3141070085", Text: "#% increased Elemental Damage with Attacks", Type: "explicit"},
		{ID: "explicit.stat_3325883026", Text: "# Life Regenerated per second", Type: "explicit"},
		{ID: "explicit.stat_789117908", Text: "#% increased Mana Regeneration Rate", Type: "explicit"},
		{ID: "explicit.stat_691932474", Text: "+# to Accuracy Rating", Type: "explicit"},
	}
}
