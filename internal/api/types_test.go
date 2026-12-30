package api

import (
	"encoding/json"
	"testing"
)

func TestCleanMarkup(t *testing.T) {
	cases := map[string]string{
		"Adds 48 to 70 [Cold|Cold] Damage":                                                      "Adds 48 to 70 Cold Damage",
		"[Physical] Damage":                                                                     "Physical Damage",
		"[ElementalDamage|Elemental] Damage":                                                    "Elemental Damage",
		"[Critical|Critical Hit] Chance":                                                        "Critical Hit Chance",
		"+4 to Level of all [Melee|Melee] Skills":                                               "+4 to Level of all Melee Skills",
		"[ManaLeech|Leeches] 8.03% of [Physical|Physical] Damage as Mana":                       "Leeches 8.03% of Physical Damage as Mana",
		"[ShamanOnlyMods|Bonded]: 30% increased [BuffMagnitude|Magnitude] of [Shock|Shock]":     "Bonded: 30% increased Magnitude of Shock",
		"[Ambushing] [Strike|Strikes] are [LunarisBoost|Lunaris Boosted]":                       "Ambushing Strikes are Lunaris Boosted",
		"no markup here":                                                                        "no markup here",
	}
	for in, want := range cases {
		if got := CleanMarkup(in); got != want {
			t.Errorf("CleanMarkup(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPropertyFormat(t *testing.T) {
	p := Property{Name: "[Physical] Damage", Values: [][]interface{}{{"55-91", float64(0)}}}
	if got, want := p.Format(), "Physical Damage: 55-91"; got != want {
		t.Errorf("Format() = %q, want %q", got, want)
	}
	// Value-less category header is skipped.
	if got := (Property{Name: "[Quarterstaff]"}).Format(); got != "" {
		t.Errorf("expected empty for category header, got %q", got)
	}
}

func TestExtendedAndFlagsTolerateEmptyJSONArray(t *testing.T) {
	// GGG's PHP trade backend encodes empty extended/flags objects as [] on gems & currency.
	const raw = `{"typeLine":"Viper Strike","rarity":"Gem","extended":[],"explicitMods":[{"description":"Hits inflict Poison","flags":[]}]}`
	var it Item
	if err := json.Unmarshal([]byte(raw), &it); err != nil {
		t.Fatalf("Item unmarshal failed on PHP empty arrays: %v", err)
	}
	if it.TypeLine != "Viper Strike" || it.Extended.DPS != 0 {
		t.Fatalf("unexpected decoded item: %+v", it)
	}
}
