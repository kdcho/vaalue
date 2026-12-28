package market

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"
)

// BasePreset describes a curated PoE2 1.0 crafting / magic-base trade search
// template that opens pre-filled on pathofexile2.com.
type BasePreset struct {
	ID          string         `json:"id"`
	Group       string         `json:"group"` // "Weapons", "Armour", "Accessories"
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Tags        []string       `json:"tags"`
	Query       map[string]any `json:"-"`
}

// EncodeTradeURL compresses a PoE2 1.0 trade query object into the official
// browser URL format: https://pathofexile2.com/trade/search/poe2/<league>/<H4sI...>.
func EncodeTradeURL(league string, query map[string]any) (string, error) {
	if strings.TrimSpace(league) == "" {
		return "", fmt.Errorf("league is required")
	}
	raw, err := json.Marshal(query)
	if err != nil {
		return "", fmt.Errorf("marshaling trade query: %w", err)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(raw); err != nil {
		_ = gz.Close()
		return "", fmt.Errorf("gzipping trade query: %w", err)
	}
	if err := gz.Close(); err != nil {
		return "", fmt.Errorf("closing gzip writer: %w", err)
	}
	hash := base64.RawURLEncoding.EncodeToString(buf.Bytes())
	return fmt.Sprintf("https://pathofexile2.com/trade/search/poe2/%s/%s", url.PathEscape(league), hash), nil
}

// UniqueTradeURL builds a pre-filled Instant Buyout trade search URL for a
// unique item, optionally capped at (100 - discountPct)% of priceDiv.
func UniqueTradeURL(league, name, baseType string, priceDiv float64, discountPct int, chaosPerDiv float64) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("unique name is required")
	}

	q := map[string]any{
		"status": map[string]any{"option": "securable"},
		"name":   name,
		"stats": []any{
			map[string]any{"type": "and", "filters": []any{}},
		},
	}
	if bt := strings.TrimSpace(baseType); bt != "" && !strings.EqualFold(bt, name) {
		q["type"] = bt
	}

	if priceDiv > 0 && discountPct > 0 && discountPct < 100 {
		targetDiv := priceDiv * float64(100-discountPct) / 100.0
		priceFilter := buildPriceFilter(targetDiv, chaosPerDiv)
		if priceFilter != nil {
			q["filters"] = map[string]any{
				"trade_filters": map[string]any{
					"disabled": false,
					"filters": map[string]any{
						"price": priceFilter,
					},
				},
			}
		}
	}

	return EncodeTradeURL(league, q)
}

func buildPriceFilter(targetDiv, chaosPerDiv float64) map[string]any {
	if targetDiv <= 0 {
		return nil
	}
	// Above 1 divine, cap cleanly in Divines (whole number >= 10, 1 decimal below).
	if targetDiv >= 1.0 {
		maxVal := math.Floor(targetDiv*10) / 10
		if targetDiv >= 10 {
			maxVal = math.Floor(targetDiv)
		}
		if maxVal < 1 {
			maxVal = 1
		}
		return map[string]any{
			"option": "divine",
			"max":    maxVal,
		}
	}
	// Sub-divine items: convert to Chaos Orbs when we know the league ratio.
	if chaosPerDiv > 0 {
		chaos := math.Floor(targetDiv * chaosPerDiv)
		if chaos < 1 {
			chaos = 1
		}
		return map[string]any{
			"option": "chaos",
			"max":    int(chaos),
		}
	}
	return nil
}

// PresetTradeURL builds the trade search URL for a curated base preset ID,
// optionally adding a maximum buyout price in Divines (0 = no price cap).
func PresetTradeURL(league, presetID string, maxPriceDiv float64) (string, error) {
	var found *BasePreset
	for _, p := range BasePresets() {
		if p.ID == presetID {
			cp := p
			found = &cp
			break
		}
	}
	if found == nil {
		return "", fmt.Errorf("unknown preset %q", presetID)
	}

	// Shallow-copy top-level query & filters map so we can attach an optional price cap.
	q := make(map[string]any, len(found.Query))
	for k, v := range found.Query {
		q[k] = v
	}
	if maxPriceDiv > 0 {
		filters := make(map[string]any)
		if existing, ok := q["filters"].(map[string]any); ok {
			for k, v := range existing {
				filters[k] = v
			}
		}
		filters["trade_filters"] = map[string]any{
			"disabled": false,
			"filters": map[string]any{
				"price": map[string]any{
					"option": "divine",
					"max":    maxPriceDiv,
				},
			},
		}
		q["filters"] = filters
	}
	return EncodeTradeURL(league, q)
}

func statFilter(id string, minVal float64) map[string]any {
	return map[string]any{
		"id":       id,
		"value":    map[string]any{"min": minVal},
		"disabled": false,
	}
}

func baseQuery(category, rarity string, minIlvl int, equipFilters map[string]any, stats ...map[string]any) map[string]any {
	typeF := map[string]any{}
	if category != "" {
		typeF["category"] = map[string]any{"option": category}
	}
	if rarity != "" {
		typeF["rarity"] = map[string]any{"option": rarity}
	}
	if minIlvl > 0 {
		typeF["ilvl"] = map[string]any{"min": minIlvl}
	}

	filters := map[string]any{
		"type_filters": map[string]any{
			"disabled": false,
			"filters":  typeF,
		},
	}
	if len(equipFilters) > 0 {
		filters["equipment_filters"] = map[string]any{
			"disabled": false,
			"filters":  equipFilters,
		}
	}

	statList := make([]any, 0, len(stats))
	for _, st := range stats {
		statList = append(statList, st)
	}

	return map[string]any{
		"status": map[string]any{"option": "securable"},
		"stats": []any{
			map[string]any{
				"type":    "and",
				"filters": statList,
			},
		},
		"filters": filters,
	}
}

// BasePresets returns the curated PoE2 1.0 crafting & magic-base snipe presets.
// Every category, equipment filter, and explicit stat ID matches the official
// PoE2 1.0 /api/trade/data/{filters,stats} schema.
func BasePresets() []BasePreset {
	return []BasePreset{
		// --- Weapons ---
		{
			ID:          "qstaff-magic-5-melee",
			Group:       "Weapons",
			Title:       "Quarterstaff — Magic +5 Melee Skills",
			Description: "Prime blue crafting base (ilvl 81+) for essence/recombinator endgame melee staffs.",
			Tags:        []string{"Magic", "ilvl 81+", "+5 Melee"},
			Query:       baseQuery("weapon.warstaff", "magic", 81, nil, statFilter("explicit.stat_9187492", 5)),
		},
		{
			ID:          "wand-magic-4-lightning",
			Group:       "Weapons",
			Title:       "Wand — Magic +4 Lightning Spell Skills",
			Description: "High-demand blue caster base (ilvl 78+) for Spark / Archmage crafts.",
			Tags:        []string{"Magic", "ilvl 78+", "+4 Lightning"},
			Query:       baseQuery("weapon.wand", "magic", 78, nil, statFilter("explicit.stat_1545858329", 4)),
		},
		{
			ID:          "wand-magic-4-cold",
			Group:       "Weapons",
			Title:       "Wand — Magic +4 Cold Spell Skills",
			Description: "Blue caster crafting base (ilvl 78+) for Cold spell builds.",
			Tags:        []string{"Magic", "ilvl 78+", "+4 Cold"},
			Query:       baseQuery("weapon.wand", "magic", 78, nil, statFilter("explicit.stat_2254480358", 4)),
		},
		{
			ID:          "wand-magic-4-fire",
			Group:       "Weapons",
			Title:       "Wand — Magic +4 Fire Spell Skills",
			Description: "Blue caster crafting base (ilvl 78+) for Fire / Ignite spell builds.",
			Tags:        []string{"Magic", "ilvl 78+", "+4 Fire"},
			Query:       baseQuery("weapon.wand", "magic", 78, nil, statFilter("explicit.stat_591105508", 4)),
		},
		{
			ID:          "wand-magic-4-chaos",
			Group:       "Weapons",
			Title:       "Wand — Magic +4 Chaos Spell Skills",
			Description: "Blue caster crafting base (ilvl 78+) for Chaos / DoT spell builds.",
			Tags:        []string{"Magic", "ilvl 78+", "+4 Chaos"},
			Query:       baseQuery("weapon.wand", "magic", 78, nil, statFilter("explicit.stat_4226189338", 4)),
		},
		{
			ID:          "sceptre-magic-4-minion",
			Group:       "Weapons",
			Title:       "Sceptre — Magic +4 Minion Skills",
			Description: "Blue minion crafting base (ilvl 78+) for endgame summoner sceptres.",
			Tags:        []string{"Magic", "ilvl 78+", "+4 Minion"},
			Query:       baseQuery("weapon.sceptre", "magic", 78, nil, statFilter("explicit.stat_2162097452", 4)),
		},
		{
			ID:          "dagger-rare-500-dps",
			Group:       "Weapons",
			Title:       "Dagger — Rare 500+ Total DPS",
			Description: "Underpriced endgame rare daggers with 500+ total DPS.",
			Tags:        []string{"Rare", "500+ DPS"},
			Query:       baseQuery("weapon.dagger", "rare", 0, map[string]any{"dps": map[string]any{"min": 500}}),
		},
		{
			ID:          "bow-rare-500-pdps",
			Group:       "Weapons",
			Title:       "Bow — Rare 500+ Physical DPS",
			Description: "High-pDPS rare bows often mispriced by casual sellers.",
			Tags:        []string{"Rare", "500+ pDPS"},
			Query:       baseQuery("weapon.bow", "rare", 0, map[string]any{"pdps": map[string]any{"min": 500}}),
		},

		// --- Accessories ---
		{
			ID:          "amulet-magic-3-proj",
			Group:       "Accessories",
			Title:       "Amulet — Magic +3 Projectile Skills",
			Description: "Top-tier blue amulet base for bow, crossbow, and projectile crafts.",
			Tags:        []string{"Magic", "+3 Projectile"},
			Query:       baseQuery("accessory.amulet", "magic", 0, nil, statFilter("explicit.stat_1202301673", 3)),
		},
		{
			ID:          "amulet-magic-3-melee",
			Group:       "Accessories",
			Title:       "Amulet — Magic +3 Melee Skills",
			Description: "Blue amulet base for quarterstaff, sword, and mace crafts.",
			Tags:        []string{"Magic", "+3 Melee"},
			Query:       baseQuery("accessory.amulet", "magic", 0, nil, statFilter("explicit.stat_9187492", 3)),
		},
		{
			ID:          "amulet-magic-3-spell",
			Group:       "Accessories",
			Title:       "Amulet — Magic +3 Spell Skills",
			Description: "Universal caster blue amulet base — high liquidity and steady demand.",
			Tags:        []string{"Magic", "+3 Spell"},
			Query:       baseQuery("accessory.amulet", "magic", 0, nil, statFilter("explicit.stat_124131830", 3)),
		},
		{
			ID:          "amulet-magic-3-minion",
			Group:       "Accessories",
			Title:       "Amulet — Magic +3 Minion Skills",
			Description: "Blue amulet crafting base for endgame minion builds.",
			Tags:        []string{"Magic", "+3 Minion"},
			Query:       baseQuery("accessory.amulet", "magic", 0, nil, statFilter("explicit.stat_2162097452", 3)),
		},

		// --- Armour ---
		{
			ID:          "boots-35ms-2soc",
			Group:       "Armour",
			Title:       "Boots — 35% Move Speed + 2 Sockets",
			Description: "Endgame ilvl 82+ boots with T1 movement speed and 2 rune sockets.",
			Tags:        []string{"ilvl 82+", "35% MS", "2 Sockets"},
			Query:       baseQuery("armour.boots", "", 82, map[string]any{"rune_sockets": map[string]any{"min": 2}}, statFilter("explicit.stat_2250533757", 35)),
		},
		{
			ID:          "helmet-es-2soc",
			Group:       "Armour",
			Title:       "Helmet — 350+ ES + 2 Sockets",
			Description: "High Energy Shield ilvl 80+ helmets with 2 rune sockets.",
			Tags:        []string{"ilvl 80+", "350+ ES", "2 Sockets"},
			Query:       baseQuery("armour.helmet", "", 80, map[string]any{"es": map[string]any{"min": 350}, "rune_sockets": map[string]any{"min": 2}}),
		},
		{
			ID:          "chest-es-2soc",
			Group:       "Armour",
			Title:       "Body Armour — 750+ ES + 2 Sockets",
			Description: "High Energy Shield ilvl 82+ body armours with 2 rune sockets.",
			Tags:        []string{"ilvl 82+", "750+ ES", "2 Sockets"},
			Query:       baseQuery("armour.chest", "", 82, map[string]any{"es": map[string]any{"min": 750}, "rune_sockets": map[string]any{"min": 2}}),
		},
		{
			ID:          "quiver-1-proj",
			Group:       "Armour",
			Title:       "Quiver — +1 Projectile Skills (ilvl 80+)",
			Description: "High-ilvl +1 Projectile Skills quivers for bow builds.",
			Tags:        []string{"ilvl 80+", "+1 Projectile"},
			Query:       baseQuery("armour.quiver", "", 80, nil, statFilter("explicit.stat_1202301673", 1)),
		},
		{
			ID:          "focus-2-spell-es",
			Group:       "Armour",
			Title:       "Focus — +2 Spell Skills + 200+ ES",
			Description: "Caster offhand Focus (ilvl 80+) combining +2 Spell Skills and strong ES.",
			Tags:        []string{"ilvl 80+", "+2 Spell", "200+ ES"},
			Query:       baseQuery("armour.focus", "", 80, map[string]any{"es": map[string]any{"min": 200}}, statFilter("explicit.stat_124131830", 2)),
		},
	}
}
