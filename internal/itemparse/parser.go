// Package itemparse parses Path of Exile 2 clipboard text (both standard Ctrl+C
// and advanced Ctrl+Alt+C descriptions) into a rich structured ParsedItem with
// mod tiers, roll ranges, open prefix/suffix counts, weapon DPS, defenses, and
// waystone/crafting intelligence.
package itemparse

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// ParsedMod is one modifier line extracted from clipboard text, enriched with
// Ctrl+Alt+C tier/affix/range metadata when present.
type ParsedMod struct {
	RawText      string    `json:"rawText"`
	Text         string    `json:"text"`     // clean display text (no inline roll ranges or "(implicit)" tags)
	Category     string    `json:"category"` // explicit, implicit, fractured, desecrated, rune, enchant, crafted, sanctified
	AffixType    string    `json:"affixType,omitempty"` // "prefix", "suffix", "implicit", "enchant", "rune", ""
	AffixName    string    `json:"affixName,omitempty"`
	Tier         int       `json:"tier,omitempty"` // 1 = T1 (best in PoE2 1.0), 0 = unknown
	TierLabel    string    `json:"tierLabel,omitempty"` // e.g. "P1", "S2", "Imp", "Des", "Frac"
	Tags         []string  `json:"tags,omitempty"`
	AffixGroup   int       `json:"affixGroup,omitempty"` // groups multi-line hybrid mods under one affix slot
	Values       []float64 `json:"values,omitempty"`
	Value        float64   `json:"value,omitempty"`
	HasValue     bool      `json:"hasValue"`
	RollMin      float64   `json:"rollMin,omitempty"`
	RollMax      float64   `json:"rollMax,omitempty"`
	HasRollRange bool      `json:"hasRollRange"`
	RollPct      int       `json:"rollPct"` // 0..100 position within tier bracket
	Fractured    bool      `json:"fractured,omitempty"`
	Desecrated   bool      `json:"desecrated,omitempty"`
	Crafted      bool      `json:"crafted,omitempty"`
	Mutated      bool      `json:"mutated,omitempty"`
	Corrupted    bool      `json:"corrupted,omitempty"`
}

// AffixSummary tracks used vs. open prefix and suffix slots (populated when
// Ctrl+Alt+C advanced modifier headers are present on a craftable item).
type AffixSummary struct {
	Known        bool `json:"known"`
	Prefixes     int  `json:"prefixes"`
	Suffixes     int  `json:"suffixes"`
	MaxPrefixes  int  `json:"maxPrefixes"`
	MaxSuffixes  int  `json:"maxSuffixes"`
	OpenPrefixes int  `json:"openPrefixes"`
	OpenSuffixes int  `json:"openSuffixes"`
}

// Label renders a compact human badge such as "2P / 3S · 1 Open Prefix".
func (a AffixSummary) Label() string {
	if !a.Known {
		return ""
	}
	base := fmt.Sprintf("%dP / %dS", a.Prefixes, a.Suffixes)
	var open []string
	if a.OpenPrefixes > 0 {
		open = append(open, fmt.Sprintf("%d Open P", a.OpenPrefixes))
	}
	if a.OpenSuffixes > 0 {
		open = append(open, fmt.Sprintf("%d Open S", a.OpenSuffixes))
	}
	if len(open) == 0 {
		return base + " · Full"
	}
	return base + " · " + strings.Join(open, ", ")
}

// DangerTag highlights notable/dangerous Waystone or Tablet mods.
type DangerTag struct {
	Label    string `json:"label"`
	Severity string `json:"severity"` // "high", "med", "good"
}

// ParsedItem is the complete structured representation of a PoE2 clipboard item.
type ParsedItem struct {
	Raw          string `json:"raw"`
	Advanced     bool   `json:"advanced"` // true when Ctrl+Alt+C headers were present
	ItemClass    string `json:"itemClass"`
	Rarity       string `json:"rarity"` // Normal, Magic, Rare, Unique, Currency, Gem
	Name         string `json:"name"`
	BaseType     string `json:"baseType"`
	DisplayName  string `json:"displayName"`
	ItemLevel    int    `json:"itemLevel"`
	Quality      int    `json:"quality"`
	Sockets      int    `json:"sockets"`
	RuneSockets  int    `json:"runeSockets"`
	StackSize    int    `json:"stackSize,omitempty"`
	GemLevel     int    `json:"gemLevel,omitempty"`
	WaystoneTier int    `json:"waystoneTier,omitempty"`
	AreaLevel    int    `json:"areaLevel,omitempty"`
	Corrupted    bool   `json:"corrupted"`
	Mirrored     bool   `json:"mirrored"`
	Unidentified bool   `json:"unidentified"`
	Sanctified   bool   `json:"sanctified"`

	// Weapon & Defence stats
	TotalDPS     float64 `json:"totalDps,omitempty"`
	PDPS         float64 `json:"pdps,omitempty"`
	EDPS         float64 `json:"edps,omitempty"`
	CDPS         float64 `json:"cdps,omitempty"`
	APS          float64 `json:"aps,omitempty"`
	CritChance   float64 `json:"critChance,omitempty"`
	Armour       int     `json:"armour,omitempty"`
	Evasion      int     `json:"evasion,omitempty"`
	EnergyShield int     `json:"energyShield,omitempty"`
	Spirit       int     `json:"spirit,omitempty"`
	BlockChance  int     `json:"blockChance,omitempty"`

	Properties   []string     `json:"properties,omitempty"`
	Mods         []ParsedMod  `json:"mods"`
	Affixes      AffixSummary `json:"affixes"`
	CraftingNote string       `json:"craftingNote,omitempty"`
	WaystoneTags []DangerTag  `json:"waystoneTags,omitempty"`
}

var (
	advHeaderRe = regexp.MustCompile(`^\{\s*(.+?)\s*\}$`)
	tierRe      = regexp.MustCompile(`(?i)\(Tier:\s*(\d+)\)`)
	affixNameRe = regexp.MustCompile(`"([^"]+)"`)
	// Matches inline Ctrl+Alt+C roll ranges like "156(155-169)" or "-5(-8--3)" or "1.45(1.40-1.55)".
	inlineRangeRe = regexp.MustCompile(`([+-]?\d+(?:\.\d+)?)\(([+-]?\d+(?:\.\d+)?)\s*-\s*([+-]?\d+(?:\.\d+)?)\)`)
	modTagRe      = regexp.MustCompile(`\s*(?:\((implicit|enchant|fractured|desecrated|crafted|mutated|forgemarked|bloodforged|rune|sanctified|unscalable)\)|[—–-]\s*Unscalable Value)\s*$`)
	numExtractRe  = regexp.MustCompile(`[+-]?\d+(?:\.\d+)?`)
	intRe         = regexp.MustCompile(`(\d+)`)
)

// IsPoE2ItemText performs a fast check to verify whether clipboard text looks
// like a Path of Exile 2 item copy.
func IsPoE2ItemText(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	return strings.HasPrefix(s, "Item Class:") || strings.HasPrefix(s, "Rarity:")
}

// Parse decodes raw PoE2 clipboard text (Ctrl+C or Ctrl+Alt+C) into a ParsedItem.
func Parse(raw string) (*ParsedItem, error) {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	norm = strings.TrimSpace(norm)
	if !IsPoE2ItemText(norm) {
		return nil, fmt.Errorf("clipboard text is not a Path of Exile 2 item")
	}

	sections := splitSections(norm)
	if len(sections) == 0 {
		return nil, fmt.Errorf("empty item text")
	}

	it := &ParsedItem{Raw: norm}
	parseHeaderSection(it, sections[0])

	// Classify & parse remaining sections.
	var (
		hasModsYet       bool
		currentHeader    *advHeader
		affixGroupSeq    int
		prefixGroups     = map[int]bool{}
		suffixGroups     = map[int]bool{}
		dmgStats         weaponDamageRaw
	)

	for si := 1; si < len(sections); si++ {
		sec := sections[si]
		if len(sec) == 0 {
			continue
		}

		// Single-line flag / metadata sections.
		if len(sec) == 1 {
			line := sec[0]
			switch {
			case line == "Corrupted":
				it.Corrupted = true
				continue
			case line == "Mirrored":
				it.Mirrored = true
				continue
			case line == "Unidentified":
				it.Unidentified = true
				continue
			case line == "Sanctified":
				it.Sanctified = true
				continue
			case strings.HasPrefix(line, "Item Level:"):
				it.ItemLevel = parseFirstInt(line)
				continue
			case strings.HasPrefix(line, "Sockets:"):
				parseSockets(it, line)
				continue
			case strings.HasPrefix(line, "Note:"):
				continue
			}
		}

		// Requirements / granted skill sections — skip for mod parsing.
		if sec[0] == "Requirements:" || strings.HasPrefix(sec[0], "Requires:") || strings.HasPrefix(sec[0], "Requires ") {
			continue
		}
		if len(sec) == 1 && strings.HasPrefix(sec[0], "Grants Skill:") {
			it.Properties = append(it.Properties, sec[0])
			continue
		}

		// Flavor text or instructional footer (e.g., "Place into an empty...", "Right click to...").
		if isDescriptionOrFlavorSection(it, sec, hasModsYet) {
			continue
		}

		// Property section (Weapon damage, Armour/ES/EV, Quality, Waystone Tier, Stack Size, Gem Level).
		if isPropertySection(sec) {
			parsePropertySection(it, sec, &dmgStats)
			continue
		}

		// Gems carry skill descriptions and stats rather than searchable item affixes.
		if isGemItem(it) {
			continue
		}

		// Otherwise this section holds modifiers (implicit, enchant, rune, explicit, fractured, desecrated).
		hasModsYet = true
		currentHeader = nil
		// Determine default section category when standard Ctrl+C has no `{ ... }` headers.
		sectionCat := inferSectionCategory(sec)

		for _, rawLine := range sec {
			if m := advHeaderRe.FindStringSubmatch(rawLine); len(m) == 2 {
				it.Advanced = true
				h := parseAdvHeader(m[1])
				affixGroupSeq++
				h.GroupID = affixGroupSeq
				currentHeader = &h
				if h.AffixType == "prefix" {
					prefixGroups[h.GroupID] = true
				} else if h.AffixType == "suffix" {
					suffixGroups[h.GroupID] = true
				}
				continue
			}
			// Ignore parenthetical explanatory reminder lines in Ctrl+Alt+C (e.g. "(Armour mitigates...)").
			if strings.HasPrefix(rawLine, "(") && strings.HasSuffix(rawLine, ")") {
				continue
			}
			// Ignore standalone requirement or granted-skill lines that can appear in mixed sections.
			if strings.HasPrefix(rawLine, "Requires:") || strings.HasPrefix(rawLine, "Requires ") || strings.HasPrefix(rawLine, "Grants Skill:") {
				it.Properties = append(it.Properties, rawLine)
				continue
			}

			mod := parseModLine(rawLine, currentHeader, sectionCat)
			if mod.Text == "" {
				continue
			}
			it.Mods = append(it.Mods, mod)
		}
	}

	// Compute weapon DPS if weapon properties were present.
	computeWeaponDPS(it, dmgStats)

	// For Magic items, PoE2 puts "<Prefix> <BaseType> <Suffix>" on one line
	// (e.g. "Chilling Sapphire of Ailing"). Preserve the full line as DisplayName
	// and strip known prefix/suffix AffixNames from Ctrl+Alt+C headers so BaseType
	// resolves cleanly to the real base ("Sapphire").
	if strings.EqualFold(it.Rarity, "Magic") && it.BaseType != "" {
		rawMagic := it.BaseType
		if it.Name == "" {
			it.Name = rawMagic
		}
		cleanedBase := stripMagicAffixes(rawMagic, it.Mods)
		if cleanedBase != "" {
			it.BaseType = cleanedBase
		}
	}

	// Populate DisplayName.
	switch {
	case strings.EqualFold(it.Rarity, "Magic") && it.Name != "":
		it.DisplayName = it.Name
	case it.Name != "" && it.BaseType != "" && !strings.EqualFold(it.Name, it.BaseType):
		it.DisplayName = it.Name + " " + it.BaseType
	case it.Name != "":
		it.DisplayName = it.Name
	default:
		it.DisplayName = it.BaseType
	}

	// Compute open prefix/suffix counts when advanced headers were present.
	computeAffixSummary(it, len(prefixGroups), len(suffixGroups))

	// Crafting base & waystone intelligence.
	it.CraftingNote = detectCraftingBase(it)
	it.WaystoneTags = scanWaystoneMods(it)

	return it, nil
}

func splitSections(norm string) [][]string {
	var sections [][]string
	var cur []string
	for _, rawLine := range strings.Split(norm, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "--------" {
			if len(cur) > 0 {
				sections = append(sections, cur)
				cur = nil
			}
			continue
		}
		if line != "" {
			cur = append(cur, line)
		}
	}
	if len(cur) > 0 {
		sections = append(sections, cur)
	}
	return sections
}

func parseHeaderSection(it *ParsedItem, lines []string) {
	var titleLines []string
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "Item Class:"):
			it.ItemClass = strings.TrimSpace(strings.TrimPrefix(line, "Item Class:"))
		case strings.HasPrefix(line, "Rarity:"):
			it.Rarity = strings.TrimSpace(strings.TrimPrefix(line, "Rarity:"))
		default:
			titleLines = append(titleLines, line)
		}
	}

	switch len(titleLines) {
	case 0:
	case 1:
		clean := stripNormalPrefixes(titleLines[0], it.Rarity)
		it.BaseType = clean
		if strings.EqualFold(it.Rarity, "Unique") || strings.EqualFold(it.Rarity, "Currency") || strings.EqualFold(it.Rarity, "Gem") {
			it.Name = clean
		}
	default:
		it.Name = titleLines[0]
		it.BaseType = stripNormalPrefixes(titleLines[1], it.Rarity)
	}
}

func stripNormalPrefixes(base, rarity string) string {
	if !strings.EqualFold(rarity, "Normal") && !strings.EqualFold(rarity, "Magic") {
		return base
	}
	for _, p := range []string{"Superior ", "Exceptional "} {
		if strings.HasPrefix(base, p) {
			return strings.TrimPrefix(base, p)
		}
	}
	return base
}

// stripMagicAffixes strips Ctrl+Alt+C prefix/suffix affix names (e.g. "Chilling"
// and "of Ailing") from a Magic item's combined type line ("Chilling Sapphire of Ailing"
// -> "Sapphire").
func stripMagicAffixes(raw string, mods []ParsedMod) string {
	s := strings.TrimSpace(raw)
	for _, p := range []string{"Superior ", "Exceptional "} {
		if strings.HasPrefix(s, p) {
			s = strings.TrimSpace(strings.TrimPrefix(s, p))
		}
	}
	for _, m := range mods {
		name := strings.TrimSpace(m.AffixName)
		if name == "" {
			continue
		}
		if m.AffixType == "prefix" {
			pref := name + " "
			if len(s) > len(pref) && strings.EqualFold(s[:len(pref)], pref) {
				s = strings.TrimSpace(s[len(pref):])
			}
		} else if m.AffixType == "suffix" {
			suf := " " + name
			if len(s) > len(suf) && strings.EqualFold(s[len(s)-len(suf):], suf) {
				s = strings.TrimSpace(s[:len(s)-len(suf)])
			}
		}
	}
	return s
}

func parseSockets(it *ParsedItem, line string) {
	val := strings.TrimSpace(strings.TrimPrefix(line, "Sockets:"))
	if val == "" {
		return
	}
	// PoE2 represents sockets like "S S" (empty) or "S S" / "R" (rune-filled) separated by spaces.
	tokens := strings.Fields(val)
	it.Sockets = len(tokens)
	for _, tok := range tokens {
		if tok != "S" {
			it.RuneSockets++
		}
	}
}

func isGemItem(it *ParsedItem) bool {
	if it == nil {
		return false
	}
	if strings.EqualFold(it.Rarity, "Gem") {
		return true
	}
	return strings.Contains(strings.ToLower(it.ItemClass), "gem")
}

func isPropertySection(sec []string) bool {
	propPrefixes := []string{
		"Quality:", "Physical Damage:", "Elemental Damage:", "Chaos Damage:",
		"Critical Hit Chance:", "Attacks per Second:", "Weapon Range:",
		"Armour:", "Evasion Rating:", "Energy Shield:", "Block chance:",
		"Chance to Block:", "Spirit:", "Stack Size:", "Waystone Tier:",
		"Waystone Drop Chance:", "Area Level:", "Level:", "Reload Time:",
		"Recovers ", "Consumes ", "Lasts ", "Uses Remaining:",
		"Item Quantity:", "Item Rarity:", "Monster Pack Size:",
	}
	matched := 0
	for _, line := range sec {
		if strings.HasPrefix(line, "{") {
			return false
		}
		for _, p := range propPrefixes {
			if strings.HasPrefix(line, p) {
				matched++
				break
			}
		}
	}
	return matched > 0
}

func parsePropertySection(it *ParsedItem, sec []string, dmg *weaponDamageRaw) {
	for _, line := range sec {
		clean := strings.TrimSpace(strings.ReplaceAll(line, "(augmented)", ""))
		clean = strings.TrimSpace(strings.ReplaceAll(clean, "(unmet)", ""))

		switch {
		case strings.HasPrefix(line, "Item Level:"):
			it.ItemLevel = parseFirstInt(line)
			continue
		case strings.HasPrefix(line, "Sockets:"):
			parseSockets(it, line)
			continue
		case strings.HasPrefix(line, "Quality:"):
			it.Quality = parseFirstInt(line)
		case strings.HasPrefix(line, "Stack Size:"):
			it.StackSize = parseFirstInt(line)
		case strings.HasPrefix(line, "Waystone Tier:"):
			it.WaystoneTier = parseFirstInt(line)
		case strings.HasPrefix(line, "Area Level:"):
			it.AreaLevel = parseFirstInt(line)
		case strings.HasPrefix(line, "Level:") && isGemItem(it):
			it.GemLevel = parseFirstInt(line)
		case strings.HasPrefix(line, "Physical Damage:"):
			dmg.physRanges = append(dmg.physRanges, parseDamageRanges(clean)...)
		case strings.HasPrefix(line, "Elemental Damage:"):
			dmg.eleRanges = append(dmg.eleRanges, parseDamageRanges(clean)...)
		case strings.HasPrefix(line, "Chaos Damage:"):
			dmg.chaosRanges = append(dmg.chaosRanges, parseDamageRanges(clean)...)
		case strings.HasPrefix(line, "Attacks per Second:"):
			if v, ok := parseFirstFloat(clean); ok {
				it.APS = v
			}
		case strings.HasPrefix(line, "Critical Hit Chance:"):
			if v, ok := parseFirstFloat(clean); ok {
				it.CritChance = v
			}
		case strings.HasPrefix(line, "Armour:"):
			it.Armour = parseFirstInt(clean)
		case strings.HasPrefix(line, "Evasion Rating:"):
			it.Evasion = parseFirstInt(clean)
		case strings.HasPrefix(line, "Energy Shield:"):
			it.EnergyShield = parseFirstInt(clean)
		case strings.HasPrefix(line, "Spirit:"):
			it.Spirit = parseFirstInt(clean)
		case strings.HasPrefix(line, "Block chance:") || strings.HasPrefix(line, "Chance to Block:"):
			it.BlockChance = parseFirstInt(clean)
		}
		it.Properties = append(it.Properties, clean)
	}
}

func isDescriptionOrFlavorSection(it *ParsedItem, sec []string, hasModsYet bool) bool {
	joined := strings.ToLower(strings.Join(sec, " "))
	// Common instructional lines in PoE2 (currency, runes, waystones, flasks, jewels).
	instructionPhrases := []string{
		"right click this item",
		"right click to ",
		"place into an allocated",
		"place into an empty",
		"can be used in a map device",
		"can be used in a tower",
		"shift click to unstack",
		"hold alt to view",
	}
	for _, p := range instructionPhrases {
		if strings.Contains(joined, p) {
			return true
		}
	}
	// Unique flavor text appears as the last section after mods, with no digits,
	// no '{' headers, and no mod keywords.
	if hasModsYet && strings.EqualFold(it.Rarity, "Unique") {
		hasDigitOrBrace := false
		for _, l := range sec {
			if strings.HasPrefix(l, "{") || numExtractRe.MatchString(l) || strings.Contains(l, "(") {
				hasDigitOrBrace = true
				break
			}
		}
		if !hasDigitOrBrace {
			return true
		}
	}
	return false
}

type advHeader struct {
	Category   string
	AffixType  string
	AffixName  string
	Tier       int
	Tags       []string
	Fractured  bool
	Desecrated bool
	Crafted    bool
	Mutated    bool
	Corrupted  bool
	GroupID    int
}

func parseAdvHeader(body string) advHeader {
	h := advHeader{Category: "explicit"}
	lower := strings.ToLower(body)

	switch {
	case strings.Contains(lower, "implicit modifier"):
		h.Category = "implicit"
		h.AffixType = "implicit"
		if strings.Contains(lower, "corrupted") {
			h.Corrupted = true
		}
	case strings.Contains(lower, "enchant modifier"):
		h.Category = "enchant"
		h.AffixType = "enchant"
	case strings.Contains(lower, "rune modifier"):
		h.Category = "rune"
		h.AffixType = "rune"
	case strings.Contains(lower, "sanctified"):
		h.Category = "sanctified"
		h.AffixType = "sanctified"
	case strings.Contains(lower, "prefix modifier"):
		h.AffixType = "prefix"
	case strings.Contains(lower, "suffix modifier"):
		h.AffixType = "suffix"
	}

	if strings.Contains(lower, "fractured") {
		h.Fractured = true
		h.Category = "fractured"
	}
	if strings.Contains(lower, "desecrated") {
		h.Desecrated = true
		h.Category = "desecrated"
	}
	if strings.Contains(lower, "crafted") {
		h.Crafted = true
		h.Category = "crafted"
	}
	if strings.Contains(lower, "mutated") || strings.Contains(lower, "bloodforged") || strings.Contains(lower, "forgemarked") {
		h.Mutated = true
		h.Category = "mutated"
	}

	if m := tierRe.FindStringSubmatch(body); len(m) == 2 {
		h.Tier, _ = strconv.Atoi(m[1])
	}
	if m := affixNameRe.FindStringSubmatch(body); len(m) == 2 {
		h.AffixName = m[1]
	}

	// Extract tags after em-dash ("—") or " - ".
	tagPart := ""
	if idx := strings.Index(body, "—"); idx >= 0 {
		tagPart = body[idx+len("—"):]
	} else if idx := strings.Index(body, " - "); idx >= 0 {
		tagPart = body[idx+3:]
	}
	if tagPart != "" {
		for _, t := range strings.Split(tagPart, ",") {
			if tt := strings.TrimSpace(t); tt != "" {
				h.Tags = append(h.Tags, tt)
			}
		}
	}
	return h
}

func inferSectionCategory(sec []string) string {
	for _, line := range sec {
		if m := modTagRe.FindStringSubmatch(line); len(m) == 2 && m[1] != "" {
			tag := strings.ToLower(m[1])
			if tag != "unscalable" {
				return tag
			}
		}
	}
	return "explicit"
}

func parseModLine(rawLine string, header *advHeader, defaultCat string) ParsedMod {
	pm := ParsedMod{
		RawText:  rawLine,
		Category: defaultCat,
	}

	line := strings.TrimSpace(rawLine)
	// Strip trailing tags like "(implicit)", "(rune)", "(fractured)", "(desecrated)", "(unscalable)", "— Unscalable Value".
	for {
		m := modTagRe.FindStringSubmatchIndex(line)
		if m == nil {
			break
		}
		if m[2] >= 0 && m[3] >= 0 {
			tag := strings.ToLower(line[m[2]:m[3]])
			switch tag {
			case "implicit", "enchant", "rune", "sanctified":
				pm.Category = tag
			case "crafted":
				pm.Category = "crafted"
				pm.Crafted = true
			case "mutated", "forgemarked", "bloodforged":
				pm.Category = "mutated"
				pm.Mutated = true
			case "fractured":
				pm.Category = "fractured"
				pm.Fractured = true
			case "desecrated":
				pm.Category = "desecrated"
				pm.Desecrated = true
			}
		}
		line = strings.TrimSpace(line[:m[0]])
	}

	if header != nil {
		if header.Category != "" {
			pm.Category = header.Category
		}
		pm.AffixType = header.AffixType
		pm.AffixName = header.AffixName
		pm.Tier = header.Tier
		pm.Tags = append([]string(nil), header.Tags...)
		pm.AffixGroup = header.GroupID
		pm.Fractured = pm.Fractured || header.Fractured
		pm.Desecrated = pm.Desecrated || header.Desecrated
		pm.Crafted = pm.Crafted || header.Crafted
		pm.Mutated = pm.Mutated || header.Mutated
		pm.Corrupted = pm.Corrupted || header.Corrupted
	}

	// Strip inline Ctrl+Alt+C roll ranges ("156(155-169)" -> "156") while recording
	// tier roll min/max & percentile.
	var (
		mins, maxs, rolls []float64
	)
	cleaned := inlineRangeRe.ReplaceAllStringFunc(line, func(seg string) string {
		sm := inlineRangeRe.FindStringSubmatch(seg)
		if len(sm) != 4 {
			return seg
		}
		v, err1 := strconv.ParseFloat(sm[1], 64)
		lo, err2 := strconv.ParseFloat(sm[2], 64)
		hi, err3 := strconv.ParseFloat(sm[3], 64)
		if err1 == nil && err2 == nil && err3 == nil {
			rolls = append(rolls, v)
			mins = append(mins, math.Min(lo, hi))
			maxs = append(maxs, math.Max(lo, hi))
		}
		return sm[1]
	})
	pm.Text = strings.TrimSpace(cleaned)

	// Extract numeric values from the clean text.
	for _, tok := range numExtractRe.FindAllString(pm.Text, -1) {
		if v, err := strconv.ParseFloat(tok, 64); err == nil {
			pm.Values = append(pm.Values, v)
		}
	}
	if len(pm.Values) == 1 {
		pm.Value = pm.Values[0]
		pm.HasValue = true
	} else if len(pm.Values) == 2 {
		pm.Value = (pm.Values[0] + pm.Values[1]) / 2.0
		pm.HasValue = true
	} else if len(pm.Values) > 2 {
		pm.Value = pm.Values[0]
		pm.HasValue = true
	}

	if len(rolls) > 0 {
		avgRoll := mean(rolls)
		avgMin := mean(mins)
		avgMax := mean(maxs)
		pm.RollMin = avgMin
		pm.RollMax = avgMax
		pm.HasRollRange = true
		if avgMax > avgMin {
			pct := int(math.Round(((avgRoll - avgMin) / (avgMax - avgMin)) * 100))
			if pct < 0 {
				pct = 0
			}
			if pct > 100 {
				pct = 100
			}
			pm.RollPct = pct
		} else {
			pm.RollPct = 100
		}
	}

	pm.TierLabel = buildTierLabel(pm)
	return pm
}

func buildTierLabel(pm ParsedMod) string {
	switch pm.Category {
	case "implicit":
		if pm.Corrupted {
			return "Corr"
		}
		return "Imp"
	case "enchant":
		return "Ench"
	case "rune":
		return "Rune"
	case "sanctified":
		return "Sanc"
	}
	prefix := ""
	switch pm.AffixType {
	case "prefix":
		prefix = "P"
	case "suffix":
		prefix = "S"
	}
	if prefix != "" && pm.Tier > 0 {
		return fmt.Sprintf("%s%d", prefix, pm.Tier)
	}
	if pm.Tier > 0 {
		return fmt.Sprintf("T%d", pm.Tier)
	}
	if pm.Fractured {
		return "Frac"
	}
	if pm.Desecrated {
		return "Des"
	}
	if pm.Crafted || pm.Category == "crafted" {
		return "Crft"
	}
	if pm.Mutated || pm.Category == "mutated" {
		return "Mut"
	}
	if prefix != "" {
		return prefix
	}
	return ""
}

func computeAffixSummary(it *ParsedItem, prefixes, suffixes int) {
	if !it.Advanced {
		return
	}
	rarity := strings.ToLower(it.Rarity)
	if rarity != "rare" && rarity != "magic" {
		return
	}
	maxP, maxS := 3, 3
	cls := strings.ToLower(it.ItemClass)
	if strings.Contains(cls, "jewel") {
		maxP, maxS = 2, 2
	}
	if rarity == "magic" {
		maxP, maxS = 1, 1
	}
	openP := maxP - prefixes
	if openP < 0 {
		openP = 0
	}
	openS := maxS - suffixes
	if openS < 0 {
		openS = 0
	}
	it.Affixes = AffixSummary{
		Known:        true,
		Prefixes:     prefixes,
		Suffixes:     suffixes,
		MaxPrefixes:  maxP,
		MaxSuffixes:  maxS,
		OpenPrefixes: openP,
		OpenSuffixes: openS,
	}
}

func detectCraftingBase(it *ParsedItem) string {
	rarity := strings.ToLower(it.Rarity)
	if rarity != "normal" && rarity != "magic" && rarity != "rare" {
		return ""
	}
	if it.Corrupted || it.Mirrored {
		return ""
	}
	cls := strings.ToLower(it.ItemClass)
	if strings.Contains(cls, "waystone") || strings.Contains(cls, "tablet") || strings.Contains(cls, "currency") || strings.Contains(cls, "gem") {
		return ""
	}
	if it.ItemLevel >= 82 {
		return fmt.Sprintf("High-tier ilvl %d crafting base", it.ItemLevel)
	}
	if it.ItemLevel == 81 {
		return "ilvl 81 crafting base"
	}
	return ""
}

func parseFirstInt(s string) int {
	m := intRe.FindStringSubmatch(s)
	if len(m) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

func parseFirstFloat(s string) (float64, bool) {
	m := numExtractRe.FindString(s)
	if m == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(m, 64)
	return v, err == nil
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}
