package itemparse

import "testing"

func TestParseAdvancedRareWeaponWithHybridAndDesecrated(t *testing.T) {
	const raw = `Item Class: Quarterstaves
Rarity: Rare
Fate Spire
Gothic Quarterstaff
--------
Quality: +20% (augmented)
Physical Damage: 120-210 (augmented)
Elemental Damage: 45-89 (augmented), 10-90 (augmented)
Critical Hit Chance: 11.50% (augmented)
Attacks per Second: 1.55 (augmented)
--------
Requirements:
Level: 72
Dex: 89
Int: 89
--------
Sockets: S S
--------
Item Level: 82
--------
{ Implicit Modifier — Critical }
+25(20-30)% to Critical Damage Bonus (implicit)
--------
{ Prefix Modifier "Emperor's" (Tier: 1) — Damage, Physical, Attack }
78(75-79)% increased Physical Damage
+165(150-174) to Accuracy Rating
{ Prefix Modifier "Flaring" (Tier: 1) — Damage, Physical, Attack }
Adds 24(21-29) to 46(42-51) Physical Damage
{ Suffix Modifier "of Celebration" (Tier: 1) — Attack, Speed }
24(23-25)% increased Attack Speed
{ Desecrated Suffix Modifier "of Storms" (Tier: 2) — Elemental, Lightning }
+38(36-41)% to Lightning Resistance (desecrated)
--------
`

	it, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if !it.Advanced {
		t.Errorf("expected Advanced=true")
	}
	if it.ItemClass != "Quarterstaves" || it.Rarity != "Rare" || it.Name != "Fate Spire" || it.BaseType != "Gothic Quarterstaff" {
		t.Fatalf("header mismatch: %+v", it)
	}
	if it.ItemLevel != 82 || it.Quality != 20 || it.Sockets != 2 {
		t.Fatalf("meta mismatch: ilvl=%d q=%d sock=%d", it.ItemLevel, it.Quality, it.Sockets)
	}
	// pDPS = (120+210)/2 * 1.55 = 255.75 -> 255.8
	// eDPS = ((45+89)/2 + (10+90)/2) * 1.55 = (67+50)*1.55 = 181.35 -> 181.4
	if it.PDPS < 255.7 || it.PDPS > 255.8 || it.EDPS < 181.3 || it.EDPS > 181.4 {
		t.Errorf("DPS mismatch: pDPS=%.1f eDPS=%.1f total=%.1f", it.PDPS, it.EDPS, it.TotalDPS)
	}
	// Hybrid prefix counted once: 2 prefixes + 2 suffixes => 1 open prefix, 1 open suffix!
	if !it.Affixes.Known || it.Affixes.Prefixes != 2 || it.Affixes.Suffixes != 2 || it.Affixes.OpenPrefixes != 1 || it.Affixes.OpenSuffixes != 1 {
		t.Fatalf("affix summary wrong: %+v", it.Affixes)
	}
	if got := it.Affixes.Label(); got != "2P / 2S · 1 Open P, 1 Open S" {
		t.Errorf("Affixes.Label() = %q", got)
	}
	if it.CraftingNote == "" {
		t.Errorf("expected CraftingNote for ilvl 82 uncorrupted rare")
	}
	if len(it.Mods) != 6 {
		t.Fatalf("expected 6 mod lines, got %d: %+v", len(it.Mods), it.Mods)
	}
	if it.Mods[0].Category != "implicit" || it.Mods[0].RollPct != 50 {
		t.Errorf("implicit mod wrong: %+v", it.Mods[0])
	}
	if it.Mods[1].Text != "78% increased Physical Damage" || it.Mods[1].Tier != 1 || it.Mods[1].TierLabel != "P1" {
		t.Errorf("first explicit mod wrong: %+v", it.Mods[1])
	}
	if it.Mods[5].Category != "desecrated" || !it.Mods[5].Desecrated || it.Mods[5].TierLabel != "S2" {
		t.Errorf("desecrated mod wrong: %+v", it.Mods[5])
	}
}

func TestParseUniqueAndWaystone(t *testing.T) {
	const uniqueRaw = `Item Class: Belts
Rarity: Unique
Ingenuity
Utility Belt
--------
Item Level: 79
--------
68(40-80)% increased bonuses gained from Equipped Rings
--------
Corrupted
--------
"Genius is the art of making the impossible look easy."
`
	u, err := Parse(uniqueRaw)
	if err != nil {
		t.Fatalf("Parse unique: %v", err)
	}
	if u.Name != "Ingenuity" || u.BaseType != "Utility Belt" || !u.Corrupted {
		t.Fatalf("unique fields wrong: %+v", u)
	}
	if len(u.Mods) != 1 || u.Mods[0].Text != "68% increased bonuses gained from Equipped Rings" || u.Mods[0].RollPct != 70 {
		t.Fatalf("unique mods wrong (flavor text should be excluded): %+v", u.Mods)
	}

	const wsRaw = `Item Class: Waystones
Rarity: Rare
Grim Path
Waystone (Tier 15)
--------
Waystone Tier: 15
Waystone Drop Chance: +220% (augmented)
--------
Item Level: 80
--------
Monsters Penetrate 15% Elemental Resistances
45% increased Rarity of Items found in this Area
Area has patches of Burning Ground
`
	ws, err := Parse(wsRaw)
	if err != nil {
		t.Fatalf("Parse waystone: %v", err)
	}
	if ws.WaystoneTier != 15 {
		t.Errorf("WaystoneTier = %d, want 15", ws.WaystoneTier)
	}
	if len(ws.WaystoneTags) != 3 {
		t.Fatalf("expected 3 waystone tags, got %+v", ws.WaystoneTags)
	}
}

func TestParseSkipsRequiresColonGrantsSkillAndUnscalable(t *testing.T) {
	const raw = `Item Class: Helmets
Rarity: Unique
Black Sun Crest
Wrapped Greathelm
--------
Armour: 151 (augmented)
--------
Requires: Level 16, 25 Str
--------
Item Level: 80
--------
Grants Skill: Level 19 Radiance
--------
53(50-80)% increased Armour
11(5-15)% increased Strength — Unscalable Value
`
	it, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(it.Mods) != 2 {
		t.Fatalf("expected 2 mods (Requires & Grants Skill excluded), got %d: %+v", len(it.Mods), it.Mods)
	}
	if it.Mods[1].Text != "11% increased Strength" {
		t.Errorf("Unscalable Value not stripped: %q", it.Mods[1].Text)
	}
}

func TestParseMagicBaseExtractionAndZeroRollPct(t *testing.T) {
	const raw = `Item Class: Jewels
Rarity: Magic
Chilling Sapphire of Ailing
--------
Item Level: 81
--------
{ Prefix Modifier "Chilling" (Tier: 1) — Damage, Elemental, Cold }
11(8-12)% increased Cold Damage
{ Suffix Modifier "of Ailing" (Tier: 1) — Ailment }
8(8-12)% increased chance to inflict Ailments
`
	it, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse magic jewel: %v", err)
	}
	if it.BaseType != "Sapphire" {
		t.Fatalf("BaseType = %q, want \"Sapphire\"", it.BaseType)
	}
	if it.DisplayName != "Chilling Sapphire of Ailing" {
		t.Errorf("DisplayName = %q, want \"Chilling Sapphire of Ailing\"", it.DisplayName)
	}
	if len(it.Mods) != 2 || !it.Mods[1].HasRollRange || it.Mods[1].RollPct != 0 {
		t.Fatalf("expected 0%% roll on min roll: %+v", it.Mods)
	}
}

func TestParseConquerorsCraftedAndDesecratedAffixes(t *testing.T) {
	const raw = `Item Class: Boots
Rarity: Rare
Rapture Sole
Daggerfoot Shoes
--------
Item Level: 82
--------
{ Prefix Modifier "Cheetah's" (Tier: 2) — Speed }
30% increased Movement Speed
{ Desecrated Suffix Modifier "of the Leopard" (Tier: 3) — Attribute }
+26(25-27) to Dexterity
{ Crafted Suffix Modifier "of Archaeology" (Tier: 1) }
18(15-18)% increased Rarity of Items found
`
	it, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse boots: %v", err)
	}
	if len(it.Mods) != 3 {
		t.Fatalf("expected 3 mods, got %d", len(it.Mods))
	}
	if it.Mods[1].Category != "desecrated" || !it.Mods[1].Desecrated || it.Mods[1].TierLabel != "S3" {
		t.Errorf("desecrated mod wrong: %+v", it.Mods[1])
	}
	if it.Mods[2].Category != "crafted" || !it.Mods[2].Crafted || it.Mods[2].TierLabel != "S1" {
		t.Errorf("crafted mod wrong: %+v", it.Mods[2])
	}
	if !it.Affixes.Known || it.Affixes.Prefixes != 1 || it.Affixes.Suffixes != 2 {
		t.Errorf("affix counts wrong: %+v", it.Affixes)
	}
}
