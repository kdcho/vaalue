package tradedata

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/kdcho/vaalue/internal/api"
)

// StatMatch is a resolved GGG trade stat filter ready for query construction.
type StatMatch struct {
	StatID     string
	Text       string
	Type       string
	Values     []float64
	Value      float64 // primary scalar (mean for "X to Y" damage ranges)
	HasValue   bool
	OptionID   int
	OptionText string
	Inverted   bool // true if clipboard "reduced" matched GGG "increased"
}

type indexedStat struct {
	Entry    StatEntry
	Template string // normalized lowercase template with '#' placeholders
	IsLocal  bool
	IsGlobal bool
	// For option-valued stats (e.g. "Allocates #"), prefix/suffix around '#'.
	OptPrefix string
	OptSuffix string
	OptByName map[string]StatOption
}

// Index holds read-only, lock-free lookup maps built from GGG trade metadata.
type Index struct {
	statsByTpl   map[string][]indexedStat
	statsByID    map[string]StatEntry
	optionStats  []indexedStat
	itemsByBase  map[string]ItemEntry
	itemsByName  map[string]ItemEntry
	baseTypesLen []ItemEntry // non-unique base items sorted longest-Type first
	staticByID   map[string]StaticEntry
	staticByText map[string]StaticEntry
	statCount    int
	itemCount    int
}

var (
	numTokenRe    = regexp.MustCompile(`[+-]?\d+(?:\.\d+)?`)
	parenLocalRe  = regexp.MustCompile(`(?i)\s*\(local\)\s*$`)
	parenGlobalRe = regexp.MustCompile(`(?i)\s*\(global\)\s*$`)
	multiSpaceRe  = regexp.MustCompile(`\s+`)
)

// BuildIndex compiles fast lookup maps from raw GGG stat, item, and static entries.
func BuildIndex(stats []StatEntry, items []ItemEntry, statics []StaticEntry) *Index {
	idx := &Index{
		statsByTpl:   make(map[string][]indexedStat, len(stats)),
		statsByID:    make(map[string]StatEntry, len(stats)),
		itemsByBase:  make(map[string]ItemEntry, len(items)),
		itemsByName:  make(map[string]ItemEntry, len(items)),
		staticByID:   make(map[string]StaticEntry, len(statics)),
		staticByText: make(map[string]StaticEntry, len(statics)),
		statCount:    len(stats),
		itemCount:    len(items),
	}

	for _, se := range stats {
		idx.statsByID[se.ID] = se
		clean := api.CleanMarkup(se.Text)
		isLocal := parenLocalRe.MatchString(clean)
		isGlobal := parenGlobalRe.MatchString(clean)
		stripped := parenLocalRe.ReplaceAllString(clean, "")
		stripped = parenGlobalRe.ReplaceAllString(stripped, "")

		tpl := normalizeStatTemplate(stripped)
		is := indexedStat{
			Entry:    se,
			Template: tpl,
			IsLocal:  isLocal,
			IsGlobal: isGlobal,
		}
		if len(se.Options) > 0 && strings.Contains(tpl, "#") {
			parts := strings.SplitN(tpl, "#", 2)
			is.OptPrefix = parts[0]
			is.OptSuffix = parts[1]
			is.OptByName = make(map[string]StatOption, len(se.Options))
			for _, o := range se.Options {
				is.OptByName[strings.ToLower(strings.TrimSpace(api.CleanMarkup(o.Text)))] = o
			}
			idx.optionStats = append(idx.optionStats, is)
		}
		idx.statsByTpl[tpl] = append(idx.statsByTpl[tpl], is)
		// Also register sign-agnostic form ("+#" -> "#") so "+80 to Life" matches
		// whether GGG writes "+# to Life" or "# to Life".
		alt := stripLeadingPlusBeforeHash(tpl)
		if alt != tpl {
			idx.statsByTpl[alt] = append(idx.statsByTpl[alt], is)
		}
	}

	for _, it := range items {
		if it.Unique && it.Name != "" {
			idx.itemsByName[strings.ToLower(strings.TrimSpace(it.Name))] = it
		}
		if !it.Unique && it.Type != "" {
			k := strings.ToLower(strings.TrimSpace(it.Type))
			if _, exists := idx.itemsByBase[k]; !exists {
				idx.itemsByBase[k] = it
				idx.baseTypesLen = append(idx.baseTypesLen, it)
			}
		}
	}
	sort.Slice(idx.baseTypesLen, func(i, j int) bool {
		if len(idx.baseTypesLen[i].Type) != len(idx.baseTypesLen[j].Type) {
			return len(idx.baseTypesLen[i].Type) > len(idx.baseTypesLen[j].Type)
		}
		return idx.baseTypesLen[i].Type < idx.baseTypesLen[j].Type
	})

	for _, st := range statics {
		idx.staticByID[strings.ToLower(strings.TrimSpace(st.ID))] = st
		if st.Text != "" {
			idx.staticByText[strings.ToLower(strings.TrimSpace(st.Text))] = st
		}
	}

	return idx
}

func (idx *Index) StatCount() int { return idx.statCount }
func (idx *Index) ItemCount() int { return idx.itemCount }

// StatByID retrieves a raw StatEntry by its GGG stat ID.
func (idx *Index) StatByID(id string) (StatEntry, bool) {
	se, ok := idx.statsByID[id]
	return se, ok
}

// CurrencyIcon resolves the CDN icon URL for a currency apiID or display name.
func (idx *Index) CurrencyIcon(idOrName string) string {
	k := strings.ToLower(strings.TrimSpace(idOrName))
	if st, ok := idx.staticByID[k]; ok && st.Image != "" {
		return st.Image
	}
	if st, ok := idx.staticByText[k]; ok && st.Image != "" {
		return st.Image
	}
	return ""
}

// LookupUnique finds a unique entry by name.
func (idx *Index) LookupUnique(name string) (ItemEntry, bool) {
	it, ok := idx.itemsByName[strings.ToLower(strings.TrimSpace(name))]
	return it, ok
}

// LookupBase finds a base item entry by base type line.
func (idx *Index) LookupBase(baseType string) (ItemEntry, bool) {
	if idx == nil {
		return ItemEntry{}, false
	}
	it, ok := idx.itemsByBase[strings.ToLower(strings.TrimSpace(baseType))]
	return it, ok
}

// ResolveMagicBaseType extracts the canonical GGG base type from a Magic item's
// full type line (e.g. "Chilling Sapphire of Ailing" -> "Sapphire", or
// "Sinister Quarterstaff of War" -> "Sinister Quarterstaff") using longest
// word-boundary matching against GGG's synced /api/trade/data/items table.
func (idx *Index) ResolveMagicBaseType(typeLine string) (string, bool) {
	if idx == nil {
		return "", false
	}
	s := strings.TrimSpace(typeLine)
	if s == "" {
		return "", false
	}
	low := strings.ToLower(s)
	if it, ok := idx.itemsByBase[low]; ok {
		return it.Type, true
	}
	for _, it := range idx.baseTypesLen {
		cand := strings.ToLower(strings.TrimSpace(it.Type))
		if cand == "" || len(cand) > len(low) {
			continue
		}
		pos := strings.Index(low, cand)
		for pos >= 0 {
			leftOK := pos == 0 || low[pos-1] == ' '
			end := pos + len(cand)
			rightOK := end == len(low) || low[end] == ' '
			if leftOK && rightOK {
				return it.Type, true
			}
			next := strings.Index(low[pos+1:], cand)
			if next < 0 {
				break
			}
			pos = pos + 1 + next
		}
	}
	return "", false
}

// NormalizeMod converts a concrete item mod line (e.g. "+84 to maximum Life")
// into its normalized lowercase template ("+# to maximum life") and extracts
// its rolled numeric values.
func NormalizeMod(modText string) (template string, values []float64) {
	clean := strings.TrimSpace(api.CleanMarkup(modText))
	clean = strings.ReplaceAll(clean, "\r\n", "\n")
	clean = parenLocalRe.ReplaceAllString(clean, "")
	clean = parenGlobalRe.ReplaceAllString(clean, "")

	var b strings.Builder
	last := 0
	for _, loc := range numTokenRe.FindAllStringIndex(clean, -1) {
		b.WriteString(clean[last:loc[0]])
		tok := clean[loc[0]:loc[1]]
		v, err := strconv.ParseFloat(tok, 64)
		if err == nil {
			values = append(values, v)
		}
		if strings.HasPrefix(tok, "+") {
			b.WriteString("+#")
		} else if strings.HasPrefix(tok, "-") {
			b.WriteString("-#")
		} else {
			b.WriteByte('#')
		}
		last = loc[1]
	}
	b.WriteString(clean[last:])
	return normalizeWhitespace(strings.ToLower(b.String())), values
}

// MatchMod resolves a concrete clipboard mod line to the best GGG Trade API stat ID.
// category is one of "explicit", "implicit", "fractured", "desecrated", "rune",
// "enchant", "crafted", "sanctified". itemClass is the PoE2 Item Class (e.g.
// "Quarterstaves", "Body Armours", "Rings") used for local vs. global selection.
func (idx *Index) MatchMod(modText, category, itemClass string) (StatMatch, bool) {
	if idx == nil {
		return StatMatch{}, false
	}
	tpl, vals := NormalizeMod(modText)
	if tpl == "" {
		return StatMatch{}, false
	}

	// 1. Direct template lookup.
	if m, ok := idx.pickBestCandidate(tpl, vals, category, itemClass, false); ok {
		return m, true
	}

	// 2. Sign-normalized lookup (e.g. "-12% to Fire Resistance" -> "+#% to fire resistance").
	if strings.Contains(tpl, "-#") {
		plusTpl := strings.ReplaceAll(tpl, "-#", "+#")
		if m, ok := idx.pickBestCandidate(plusTpl, vals, category, itemClass, false); ok {
			return m, true
		}
	}
	if alt := stripLeadingPlusBeforeHash(tpl); alt != tpl {
		if m, ok := idx.pickBestCandidate(alt, vals, category, itemClass, false); ok {
			return m, true
		}
	}

	// 2b. Singular/plural normalization (e.g. clipboard "10 uses remaining" vs GGG "# use remaining").
	if altTpl, ok := normalizeSingularPlural(tpl); ok {
		if m, ok := idx.pickBestCandidate(altTpl, vals, category, itemClass, false); ok {
			return m, true
		}
	}

	// 3. Inverted wording ("reduced" <-> "increased", "less" <-> "more").
	if invTpl, ok := invertModWording(tpl); ok {
		invVals := make([]float64, len(vals))
		for i, v := range vals {
			invVals[i] = -v
		}
		if m, ok := idx.pickBestCandidate(invTpl, invVals, category, itemClass, true); ok {
			return m, true
		}
	}

	// 4. Option-valued stat lookup (e.g. "Allocates Wild Storm").
	if m, ok := idx.matchOptionStat(tpl, category); ok {
		return m, true
	}

	return StatMatch{}, false
}

func (idx *Index) pickBestCandidate(tpl string, vals []float64, category, itemClass string, inverted bool) (StatMatch, bool) {
	cands := idx.statsByTpl[tpl]
	if len(cands) == 0 {
		return StatMatch{}, false
	}

	catOrder := categoryPriority(category)
	preferLocal := shouldPreferLocal(tpl, itemClass)

	var best indexedStat
	bestScore := -1
	for _, c := range cands {
		score := 0
		for i, wantCat := range catOrder {
			if c.Entry.Type == wantCat {
				score += (len(catOrder) - i) * 100
				break
			}
		}
		if score == 0 {
			// Still allow fallback if it's at least a searchable non-pseudo stat.
			if c.Entry.Type == "pseudo" {
				continue
			}
			score = 10
		}
		if preferLocal {
			if c.IsLocal {
				score += 40
			} else if !c.IsGlobal {
				score += 15
			}
		} else {
			if c.IsGlobal {
				score += 40
			} else if !c.IsLocal {
				score += 20
			}
		}
		if score > bestScore {
			bestScore = score
			best = c
		}
	}
	if bestScore < 0 {
		return StatMatch{}, false
	}

	val, hasVal := primaryValue(vals)
	return StatMatch{
		StatID:   best.Entry.ID,
		Text:     api.CleanMarkup(best.Entry.Text),
		Type:     best.Entry.Type,
		Values:   vals,
		Value:    val,
		HasValue: hasVal,
		Inverted: inverted,
	}, true
}

func (idx *Index) matchOptionStat(tpl, category string) (StatMatch, bool) {
	catOrder := categoryPriority(category)
	var bestMatch StatMatch
	bestScore := -1
	for _, os := range idx.optionStats {
		if !strings.HasPrefix(tpl, os.OptPrefix) || !strings.HasSuffix(tpl, os.OptSuffix) {
			continue
		}
		mid := strings.TrimSpace(tpl[len(os.OptPrefix) : len(tpl)-len(os.OptSuffix)])
		if mid == "" {
			continue
		}
		opt, ok := os.OptByName[mid]
		if !ok {
			continue
		}
		score := 10
		for i, wantCat := range catOrder {
			if os.Entry.Type == wantCat {
				score = (len(catOrder) - i) * 100
				break
			}
		}
		if score > bestScore {
			bestScore = score
			bestMatch = StatMatch{
				StatID:     os.Entry.ID,
				Text:       api.CleanMarkup(os.Entry.Text),
				Type:       os.Entry.Type,
				OptionID:   opt.ID,
				OptionText: opt.Text,
			}
		}
	}
	return bestMatch, bestScore >= 0
}

func categoryPriority(cat string) []string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "implicit":
		return []string{"implicit", "explicit"}
	case "fractured":
		return []string{"fractured", "explicit"}
	case "desecrated":
		return []string{"desecrated", "explicit"}
	case "enchant":
		return []string{"enchant", "implicit", "explicit"}
	case "rune", "augment":
		return []string{"augment", "rune", "enchant", "explicit"}
	case "crafted":
		return []string{"crafted", "explicit"}
	case "mutated":
		return []string{"mutated", "crafted", "explicit"}
	case "sanctified":
		return []string{"sanctified", "implicit", "explicit"}
	default:
		return []string{"explicit", "desecrated", "fractured", "crafted", "mutated", "implicit"}
	}
}

func shouldPreferLocal(tpl, itemClass string) bool {
	cls := strings.ToLower(strings.TrimSpace(itemClass))
	isWeapon := isWeaponClass(cls)
	isArmour := isArmourClass(cls)
	if !isWeapon && !isArmour {
		return false
	}
	if isWeapon {
		if strings.Contains(tpl, "physical damage") ||
			strings.Contains(tpl, "fire damage") ||
			strings.Contains(tpl, "cold damage") ||
			strings.Contains(tpl, "lightning damage") ||
			strings.Contains(tpl, "chaos damage") ||
			strings.Contains(tpl, "attack speed") ||
			strings.Contains(tpl, "critical hit chance") {
			// "to attacks" or "to spells" are global even on weapons.
			if strings.Contains(tpl, "to attacks") || strings.Contains(tpl, "to spells") || strings.Contains(tpl, "with ") {
				return false
			}
			return true
		}
	}
	if isArmour {
		if strings.Contains(tpl, "armour") ||
			strings.Contains(tpl, "evasion") ||
			strings.Contains(tpl, "energy shield") ||
			strings.Contains(tpl, "block chance") {
			return true
		}
	}
	return false
}

func isWeaponClass(cls string) bool {
	weaponKeywords := []string{
		"sword", "axe", "mace", "dagger", "claw", "bow", "crossbow",
		"staff", "staves", "wand", "sceptre", "spear", "flail", "talisman",
	}
	for _, kw := range weaponKeywords {
		if strings.Contains(cls, kw) {
			return true
		}
	}
	return false
}

func isArmourClass(cls string) bool {
	armourKeywords := []string{
		"armour", "helmet", "glove", "boot", "shield", "buckler", "focus",
	}
	for _, kw := range armourKeywords {
		if strings.Contains(cls, kw) {
			return true
		}
	}
	return false
}

func primaryValue(vals []float64) (float64, bool) {
	switch len(vals) {
	case 0:
		return 0, false
	case 1:
		return vals[0], true
	case 2:
		// Damage range "Adds 10 to 20 Fire Damage" -> mean 15.0 (matches GGG API min/max behavior).
		return (vals[0] + vals[1]) / 2.0, true
	default:
		return vals[0], true
	}
}

func normalizeStatTemplate(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ToLower(strings.TrimSpace(s))
	return normalizeWhitespace(s)
}

func normalizeWhitespace(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(multiSpaceRe.ReplaceAllString(lines[i], " "))
	}
	return strings.Join(lines, "\n")
}

func stripLeadingPlusBeforeHash(tpl string) string {
	return strings.ReplaceAll(tpl, "+#", "#")
}

func normalizeSingularPlural(tpl string) (string, bool) {
	if strings.Contains(tpl, "uses remaining") {
		return strings.ReplaceAll(tpl, "uses remaining", "use remaining"), true
	}
	if strings.Contains(tpl, "use remaining") {
		return strings.ReplaceAll(tpl, "use remaining", "uses remaining"), true
	}
	return "", false
}

func invertModWording(tpl string) (string, bool) {
	if strings.Contains(tpl, "reduced ") {
		return strings.ReplaceAll(tpl, "reduced ", "increased "), true
	}
	if strings.Contains(tpl, "increased ") {
		return strings.ReplaceAll(tpl, "increased ", "reduced "), true
	}
	return "", false
}
