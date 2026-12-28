package tradedata

import (
	"math"
	"strings"
)

// PseudoStat represents a computed aggregate stat across multiple mods on an
// item (e.g. Total Elemental Resistance, Total Resistance, Total Life, Total
// Attributes). When GGG defines a native pseudo.* stat ID in /api/trade/data/stats,
// StatID is populated; otherwise Components carries a weighted-sum fallback that
// the query builder emits as a GGG "weight" stat group!
type PseudoStat struct {
	Key        string            `json:"key"`
	Label      string            `json:"label"`
	Value      float64           `json:"value"`
	StatID     string            `json:"statId,omitempty"`
	Components []WeightedStatRef `json:"components,omitempty"`
}

// WeightedStatRef is one weighted contributor in a GGG trade "weight" filter group.
type WeightedStatRef struct {
	StatID string  `json:"statId"`
	Weight float64 `json:"weight"`
}

// ModInput is a minimal view of one parsed item mod for pseudo calculation.
type ModInput struct {
	Text     string
	Category string
}

// ComputePseudos aggregates common PoE2 pseudo totals (Total Elemental Res,
// Total Res, Total Maximum Life, Total Attributes) from an item's mods and
// resolves either native GGG pseudo stat IDs or exact weighted-sum stat groups.
func (idx *Index) ComputePseudos(mods []ModInput) []PseudoStat {
	var (
		fireRes, coldRes, lightRes, chaosRes, allEleRes float64
		flatLife, str, dex, intel, allAttr              float64
		tabletUses                                      float64
		eleCount, resCount, attrCount                   int
	)

	for _, m := range mods {
		tpl, vals := NormalizeMod(m.Text)
		if len(vals) == 0 {
			continue
		}
		v := vals[0]
		switch {
		case strings.Contains(tpl, "to all elemental resistances"):
			allEleRes += v
			eleCount += 3
			resCount += 3
		case strings.Contains(tpl, "to fire resistance"):
			fireRes += v
			eleCount++
			resCount++
		case strings.Contains(tpl, "to cold resistance"):
			coldRes += v
			eleCount++
			resCount++
		case strings.Contains(tpl, "to lightning resistance"):
			lightRes += v
			eleCount++
			resCount++
		case strings.Contains(tpl, "to chaos resistance"):
			chaosRes += v
			resCount++
		case strings.Contains(tpl, "to fire and cold resistances"):
			fireRes += v
			coldRes += v
			eleCount += 2
			resCount += 2
		case strings.Contains(tpl, "to fire and lightning resistances"):
			fireRes += v
			lightRes += v
			eleCount += 2
			resCount += 2
		case strings.Contains(tpl, "to cold and lightning resistances"):
			coldRes += v
			lightRes += v
			eleCount += 2
			resCount += 2
		case tpl == "+# to maximum life" || tpl == "# to maximum life":
			flatLife += v
		case tpl == "+# to all attributes" || tpl == "# to all attributes":
			allAttr += v
			attrCount += 3
		case tpl == "+# to strength" || tpl == "# to strength":
			str += v
			attrCount++
		case tpl == "+# to dexterity" || tpl == "# to dexterity":
			dex += v
			attrCount++
		case tpl == "+# to intelligence" || tpl == "# to intelligence":
			intel += v
			attrCount++
		case strings.HasSuffix(tpl, "# uses remaining") || strings.HasSuffix(tpl, "# use remaining"):
			tabletUses = vals[len(vals)-1]
		}
	}

	var out []PseudoStat

	totalEle := fireRes + coldRes + lightRes + 3*allEleRes
	if totalEle > 0 && eleCount >= 1 {
		ps := PseudoStat{
			Key:    "total_ele_res",
			Label:  "+#% total Elemental Resistance",
			Value:  math.Round(totalEle),
			StatID: idx.findPseudoID("pseudo.pseudo_total_elemental_resistance", "total elemental resistance"),
		}
		if ps.StatID == "" {
			ps.Components = idx.eleResComponents(false)
		}
		out = append(out, ps)
	}

	totalRes := totalEle + chaosRes
	if chaosRes > 0 && totalEle > 0 && resCount >= 2 {
		ps := PseudoStat{
			Key:    "total_res",
			Label:  "+#% total Resistance (incl. Chaos)",
			Value:  math.Round(totalRes),
			StatID: idx.findPseudoID("pseudo.pseudo_total_resistance", "total resistance"),
		}
		if ps.StatID == "" {
			ps.Components = idx.eleResComponents(true)
		}
		out = append(out, ps)
	}

	// PoE2 grants +2 maximum Life per Strength.
	totalLife := flatLife + (str+allAttr)*2
	if flatLife > 0 && (str+allAttr) > 0 {
		ps := PseudoStat{
			Key:    "total_life",
			Label:  "+# total maximum Life (incl. Str)",
			Value:  math.Round(totalLife),
			StatID: idx.findPseudoID("pseudo.pseudo_total_life", "total maximum life"),
		}
		if ps.StatID == "" {
			ps.Components = idx.lifeComponents()
		}
		out = append(out, ps)
	}

	totalAttr := str + dex + intel + 3*allAttr
	if totalAttr > 0 && attrCount >= 2 {
		ps := PseudoStat{
			Key:    "total_attr",
			Label:  "+# total Attributes",
			Value:  math.Round(totalAttr),
			StatID: idx.findPseudoID("pseudo.pseudo_total_attributes", "total to attributes"),
		}
		if ps.StatID == "" {
			ps.Components = idx.attrComponents()
		}
		out = append(out, ps)
	}

	if tabletUses > 0 {
		if id := idx.findPseudoID("pseudo.pseudo_number_of_uses_remaining", "uses remaining (tablets)"); id != "" {
			out = append(out, PseudoStat{
				Key:    "tablet_uses_remaining",
				Label:  "# uses remaining (Tablets)",
				Value:  math.Round(tabletUses),
				StatID: id,
			})
		}
	}

	return out
}

func (idx *Index) findPseudoID(exactID, substr string) string {
	if idx == nil {
		return ""
	}
	if exactID != "" {
		if se, ok := idx.statsByID[exactID]; ok && se.Type == "pseudo" {
			return exactID
		}
	}
	sub := strings.ToLower(substr)
	for id, se := range idx.statsByID {
		if se.Type == "pseudo" && strings.Contains(strings.ToLower(se.Text), sub) {
			return id
		}
	}
	return ""
}

func (idx *Index) resolveExplicitID(tpl string) string {
	if idx == nil {
		return ""
	}
	if m, ok := idx.MatchMod(strings.ReplaceAll(tpl, "#", "10"), "explicit", "Rings"); ok {
		return m.StatID
	}
	return ""
}

func (idx *Index) eleResComponents(includeChaos bool) []WeightedStatRef {
	pairs := []struct {
		tpl string
		w   float64
	}{
		{"+#% to Fire Resistance", 1},
		{"+#% to Cold Resistance", 1},
		{"+#% to Lightning Resistance", 1},
		{"+#% to all Elemental Resistances", 3},
	}
	if includeChaos {
		pairs = append(pairs, struct {
			tpl string
			w   float64
		}{"+#% to Chaos Resistance", 1})
	}
	var out []WeightedStatRef
	for _, p := range pairs {
		if id := idx.resolveExplicitID(p.tpl); id != "" {
			out = append(out, WeightedStatRef{StatID: id, Weight: p.w})
		}
	}
	return out
}

func (idx *Index) lifeComponents() []WeightedStatRef {
	var out []WeightedStatRef
	if id := idx.resolveExplicitID("+# to maximum Life"); id != "" {
		out = append(out, WeightedStatRef{StatID: id, Weight: 1})
	}
	if id := idx.resolveExplicitID("+# to Strength"); id != "" {
		out = append(out, WeightedStatRef{StatID: id, Weight: 2})
	}
	if id := idx.resolveExplicitID("+# to all Attributes"); id != "" {
		out = append(out, WeightedStatRef{StatID: id, Weight: 2})
	}
	return out
}

func (idx *Index) attrComponents() []WeightedStatRef {
	pairs := []struct {
		tpl string
		w   float64
	}{
		{"+# to Strength", 1},
		{"+# to Dexterity", 1},
		{"+# to Intelligence", 1},
		{"+# to all Attributes", 3},
	}
	var out []WeightedStatRef
	for _, p := range pairs {
		if id := idx.resolveExplicitID(p.tpl); id != "" {
			out = append(out, WeightedStatRef{StatID: id, Weight: p.w})
		}
	}
	return out
}
