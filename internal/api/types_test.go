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
	cases := []struct {
		name string
		prop Property
		want string
	}{
		{
			name: "no placeholders single value",
			prop: Property{Name: "[Physical] Damage", Values: [][]interface{}{{"55-91", float64(0)}}},
			want: "Physical Damage: 55-91",
		},
		{
			name: "no placeholders multiple values",
			prop: Property{Name: "Elemental Damage", Values: [][]interface{}{{"10-20", float64(4)}, {"5-15", float64(5)}}},
			want: "Elemental Damage: 10-20, 5-15",
		},
		{
			name: "category header without values",
			prop: Property{Name: "[Quarterstaff]"},
			want: "",
		},
		{
			name: "one placeholder",
			prop: Property{Name: "Lasts {0} Second", Values: [][]interface{}{{"1", float64(0)}}},
			want: "Lasts 1 Second",
		},
		{
			name: "one placeholder zero value",
			prop: Property{Name: "Currently has {0} Charges", Values: [][]interface{}{{"0", float64(0)}}},
			want: "Currently has 0 Charges",
		},
		{
			name: "two placeholders",
			prop: Property{Name: "Consumes {0} of {1} Charges on use", Values: [][]interface{}{{"80", float64(0)}, {"80", float64(0)}}},
			want: "Consumes 80 of 80 Charges on use",
		},
		{
			name: "two placeholders distinct order and markup",
			prop: Property{Name: "Uses {1} of {0} [Charges]", Values: [][]interface{}{{"80", float64(0)}, {"20", float64(0)}}},
			want: "Uses 20 of 80 Charges",
		},
		{
			name: "placeholder with no values",
			prop: Property{Name: "Lasts {0} Second"},
			want: "",
		},
		{
			name: "placeholder with missing second value",
			prop: Property{Name: "Consumes {0} of {1} Charges on use", Values: [][]interface{}{{"80", float64(0)}}},
			want: "Consumes 80 of {1} Charges on use",
		},
		{
			name: "placeholder with empty first value preserves index",
			prop: Property{Name: "Consumes {0} of {1} Charges on use", Values: [][]interface{}{{"", float64(0)}, {"80", float64(0)}}},
			want: "Consumes {0} of 80 Charges on use",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.prop.Format(); got != tc.want {
				t.Errorf("Format() = %q, want %q", got, tc.want)
			}
		})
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
