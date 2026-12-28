package itemparse

import (
	"math"
	"regexp"
	"strconv"
)

type dmgRange struct {
	lo float64
	hi float64
}

type weaponDamageRaw struct {
	physRanges  []dmgRange
	eleRanges   []dmgRange
	chaosRanges []dmgRange
}

var rangePairRe = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*-\s*(\d+(?:\.\d+)?)`)

func parseDamageRanges(line string) []dmgRange {
	matches := rangePairRe.FindAllStringSubmatch(line, -1)
	out := make([]dmgRange, 0, len(matches))
	for _, m := range matches {
		lo, err1 := strconv.ParseFloat(m[1], 64)
		hi, err2 := strconv.ParseFloat(m[2], 64)
		if err1 == nil && err2 == nil {
			out = append(out, dmgRange{lo: lo, hi: hi})
		}
	}
	return out
}

func sumAvg(rs []dmgRange) float64 {
	var total float64
	for _, r := range rs {
		total += (r.lo + r.hi) / 2.0
	}
	return total
}

func computeWeaponDPS(it *ParsedItem, raw weaponDamageRaw) {
	if it.APS <= 0 {
		return
	}
	pAvg := sumAvg(raw.physRanges)
	eAvg := sumAvg(raw.eleRanges)
	cAvg := sumAvg(raw.chaosRanges)
	if pAvg+eAvg+cAvg <= 0 {
		return
	}
	it.PDPS = round1(pAvg * it.APS)
	it.EDPS = round1(eAvg * it.APS)
	it.CDPS = round1(cAvg * it.APS)
	it.TotalDPS = round1((pAvg + eAvg + cAvg) * it.APS)
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
