package tradedata

import (
	"context"
	"path/filepath"
	"testing"
)

type mockFetcher struct {
	data map[string]string
}

func (m mockFetcher) GetTradeData(_ context.Context, resource string) ([]byte, error) {
	return []byte(m.data[resource]), nil
}

func TestSyncCacheAndMatchMod(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "tradedata_cache.json")
	store := NewStore(cachePath)

	mf := mockFetcher{
		data: map[string]string{
			"stats": `{"result":[
				{"id":"explicit","label":"Explicit","entries":[
					{"id":"explicit.stat_3299347043","text":"+# to maximum [Life|Life]","type":"explicit"},
					{"id":"explicit.stat_1509134228","text":"#% increased [Physical] Damage (Local)","type":"explicit"},
					{"id":"explicit.stat_293638271","text":"#% increased [Physical] Damage","type":"explicit"},
					{"id":"explicit.stat_3372524247","text":"+#% to Fire Resistance","type":"explicit"},
					{"id":"explicit.stat_4220027924","text":"+#% to Cold Resistance","type":"explicit"},
					{"id":"explicit.stat_2901986750","text":"+#% to all Elemental Resistances","type":"explicit"},
					{"id":"explicit.stat_709508406","text":"Adds # to # Fire Damage (Local)","type":"explicit"}
				]},
				{"id":"enchant","label":"Enchant","entries":[
					{"id":"enchant.stat_2954116742","text":"Allocates #","type":"enchant","option":{"options":[{"id":4242,"text":"Wild Storm"}]}}
				]}
			]}`,
			"items": `{"result":[
				{"id":"accessories","label":"Accessories","entries":[
					{"name":"Ingenuity","type":"Utility Belt","text":"Ingenuity Utility Belt","flags":{"unique":true}},
					{"type":"Breach Ring","text":"Breach Ring"}
				]}
			]}`,
			"static": `{"result":[
				{"id":"Currency","entries":[
					{"id":"divine","text":"Divine Orb","image":"/image/Art/2DItems/Currency/CurrencyModValues.png"}
				]}
			]}`,
		},
	}

	if err := store.Sync(context.Background(), mf, true); err != nil {
		t.Fatalf("Sync failed: %v", err)
	}
	if st := store.Status(); st.Source != "live" || st.StatCount != 8 || st.ItemCount != 2 {
		t.Fatalf("unexpected status after Sync: %+v", st)
	}

	idx := store.Index()

	// Local vs global disambiguation on weapons vs rings.
	mWeapon, ok := idx.MatchMod("145% increased Physical Damage", "explicit", "Quarterstaves")
	if !ok || mWeapon.StatID != "explicit.stat_1509134228" || mWeapon.Value != 145 {
		t.Fatalf("weapon local phys match = %+v, ok=%v", mWeapon, ok)
	}
	mRing, ok := idx.MatchMod("18% increased Physical Damage", "explicit", "Rings")
	if !ok || mRing.StatID != "explicit.stat_293638271" || mRing.Value != 18 {
		t.Fatalf("ring global phys match = %+v, ok=%v", mRing, ok)
	}

	// Range mod averages to mean value.
	mRange, ok := idx.MatchMod("Adds 20 to 40 Fire Damage", "explicit", "Bows")
	if !ok || mRange.StatID != "explicit.stat_709508406" || mRange.Value != 30 {
		t.Fatalf("range match = %+v, ok=%v", mRange, ok)
	}

	// Option-valued anoint mod.
	mOpt, ok := idx.MatchMod("Allocates Wild Storm", "enchant", "Amulets")
	if !ok || mOpt.StatID != "enchant.stat_2954116742" || mOpt.OptionID != 4242 {
		t.Fatalf("option stat match = %+v, ok=%v", mOpt, ok)
	}

	// Static icon prefixing.
	if icon := idx.CurrencyIcon("divine"); icon != "https://web.poecdn.com/image/Art/2DItems/Currency/CurrencyModValues.png" {
		t.Errorf("CurrencyIcon(divine) = %q", icon)
	}

	// Pseudo total elemental resistance with weighted fallback components.
	pseudos := idx.ComputePseudos([]ModInput{
		{Text: "+35% to Fire Resistance", Category: "explicit"},
		{Text: "+28% to Cold Resistance", Category: "explicit"},
		{Text: "+12% to all Elemental Resistances", Category: "explicit"},
	})
	if len(pseudos) != 1 || pseudos[0].Key != "total_ele_res" || pseudos[0].Value != 99 {
		t.Fatalf("unexpected pseudos: %+v", pseudos)
	}
	if len(pseudos[0].Components) == 0 {
		t.Errorf("expected weighted fallback components when native pseudo absent")
	}

	// Reload from disk cache in a fresh Store.
	reloaded := NewStore(cachePath)
	if st := reloaded.Status(); st.Source != "cache" || st.StatCount != 8 {
		t.Fatalf("disk cache reload failed: %+v", st)
	}

	// Longest word-boundary Magic base type resolution.
	magicIdx := BuildIndex(nil, []ItemEntry{
		{Type: "Quarterstaff"},
		{Type: "Sinister Quarterstaff"},
		{Type: "Sapphire"},
	}, nil)
	if got, ok := magicIdx.ResolveMagicBaseType("Chilling Sapphire of Ailing"); !ok || got != "Sapphire" {
		t.Fatalf("ResolveMagicBaseType(Sapphire) = %q, %v", got, ok)
	}
	if got, ok := magicIdx.ResolveMagicBaseType("Sinister Quarterstaff of War"); !ok || got != "Sinister Quarterstaff" {
		t.Fatalf("ResolveMagicBaseType(Sinister Quarterstaff) = %q, %v", got, ok)
	}
}
