package itemparse

import "strings"

// scanWaystoneMods inspects Waystones and Precursor Tablets for rippy or
// high-value mods and emits compact tags for the overlay header.
func scanWaystoneMods(it *ParsedItem) []DangerTag {
	cls := strings.ToLower(it.ItemClass)
	if !strings.Contains(cls, "waystone") && !strings.Contains(cls, "tablet") {
		return nil
	}

	rules := []struct {
		needle   string
		label    string
		severity string
	}{
		{"penetrate", "Ele Pen", "high"},
		{"critical strike chance", "Monster Crit", "high"},
		{"critical hit chance", "Monster Crit", "high"},
		{"minus maximum", "-Max Res", "high"},
		{"less recovery rate", "Less Recovery", "high"},
		{"elemental weakness", "Ele Weakness", "high"},
		{"temporal chains", "Temp Chains", "med"},
		{"burning ground", "Burning Ground", "med"},
		{"chilled ground", "Chilled Ground", "med"},
		{"shocked ground", "Shocked Ground", "med"},
		{"extra damage as", "Extra Ele Dmg", "med"},
		{"additional projectiles", "+Projectiles", "med"},
		{"rarity of items found", "+Rarity", "good"},
		{"quantity of items found", "+Quantity", "good"},
		{"monster pack size", "+Pack Size", "good"},
	}

	seen := map[string]bool{}
	var out []DangerTag
	for _, m := range it.Mods {
		low := strings.ToLower(m.Text)
		for _, r := range rules {
			if strings.Contains(low, r.needle) && !seen[r.label] {
				seen[r.label] = true
				out = append(out, DangerTag{Label: r.label, Severity: r.severity})
			}
		}
	}
	return out
}
