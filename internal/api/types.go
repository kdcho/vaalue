package api

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// FetchResponse is the JSON returned by GET /api/trade/fetch/<ids>?query=<hash>.
type FetchResponse struct {
	Result []Result `json:"result"`
}

// Result is one item entry in a fetch response.
type Result struct {
	ID      string  `json:"id"`
	Listing Listing `json:"listing"`
	Item    Item    `json:"item"`
}

// Listing holds seller, pricing, and listing metadata for a trade result.
type Listing struct {
	Method  string  `json:"method"`
	Indexed string  `json:"indexed"`
	Fee     int     `json:"fee"` // gold fee for instant-buyout hideout trades
	Account Account `json:"account"`
	Price   Price   `json:"price"`
}

// IsInstantBuyout reports whether the listing supports instant buyout.
func (l Listing) IsInstantBuyout() bool {
	return strings.EqualFold(l.Method, "psapi")
}

// Account identifies the seller.
type Account struct {
	Name              string          `json:"name"`
	LastCharacterName string          `json:"lastCharacterName"`
	Online            json.RawMessage `json:"online,omitempty"`
}

// IsOnline reports whether the seller is currently online according to the
// listing payload (null/empty means offline or async instant-buyout).
func (a Account) IsOnline() bool {
	s := strings.TrimSpace(string(a.Online))
	return s != "" && s != "null" && s != "false"
}

// Price is the listed price (e.g. amount=1, currency="chaos").
type Price struct {
	Type     string  `json:"type"`
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

// Extended holds pre-computed trade-site weapon DPS and armour defence stats.
type Extended struct {
	DPS  float64 `json:"dps"`
	PDPS float64 `json:"pdps"`
	EDPS float64 `json:"edps"`
	AR   int     `json:"ar"`
	EV   int     `json:"ev"`
	ES   int     `json:"es"`
}

// UnmarshalJSON tolerates PHP-serialized empty arrays ("extended": []) that
// GGG's trade API returns on gems, currency, and other non-equipment items.
func (e *Extended) UnmarshalJSON(b []byte) error {
	for _, c := range b {
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			continue
		}
		if c == '[' || c == 'n' {
			*e = Extended{}
			return nil
		}
		break
	}
	type alias Extended
	var out alias
	if err := json.Unmarshal(b, &out); err != nil {
		return err
	}
	*e = Extended(out)
	return nil
}

// Socket describes one item socket (runes/soul cores in PoE2).
type Socket struct {
	Group int    `json:"group"`
	Type  string `json:"type"`
}

// Item carries the displayed item identity, properties and mods.
type Item struct {
	Name           string     `json:"name"`
	TypeLine       string     `json:"typeLine"`
	BaseType       string     `json:"baseType"`
	Rarity         string     `json:"rarity"`
	Icon           string     `json:"icon"`
	Ilvl           int        `json:"ilvl"`
	Corrupted      bool       `json:"corrupted"`
	Mirrored       bool       `json:"mirrored"`
	Sanctified     bool       `json:"sanctified"`
	Identified     *bool      `json:"identified"`
	Sockets        []Socket   `json:"sockets"`
	Note           string     `json:"note"`
	Properties     []Property `json:"properties"`
	ImplicitMods   []Mod      `json:"implicitMods"`
	ExplicitMods   []Mod      `json:"explicitMods"`
	FracturedMods  []Mod      `json:"fracturedMods"`
	DesecratedMods []Mod      `json:"desecratedMods"`
	CraftedMods    []Mod      `json:"craftedMods"`
	MutatedMods    []Mod      `json:"mutatedMods"`
	SanctifiedMods []Mod      `json:"sanctifiedMods"`
	RuneMods       []Mod      `json:"runeMods"`
	EnchantMods    []Mod      `json:"enchantMods"`
	Extended       Extended   `json:"extended"`
}

// ModMeta holds optional per-mod affix metadata returned in PoE2 1.0 object-form mods.
type ModMeta struct {
	Name string `json:"name"`
	Tier string `json:"tier"`
}

// Mod is one affix line, accepting both plain-string and PoE2 1.0 object-form JSON.
type Mod struct {
	Text   string
	Hash   string
	Domain string
	Flags  map[string]bool
	Mods   []ModMeta
}

// CleanText returns the mod description with PoE2 bracket markup stripped.
func (m Mod) CleanText() string { return CleanMarkup(m.Text) }

// UnmarshalJSON reads a mod from either the bare-string form or object form.
func (m *Mod) UnmarshalJSON(b []byte) error {
	for _, c := range b {
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			continue
		}
		if c == '"' {
			var s string
			if err := json.Unmarshal(b, &s); err != nil {
				return err
			}
			m.Text = s
			m.Hash = ""
			m.Domain = ""
			m.Flags = nil
			m.Mods = nil
			return nil
		}
		break
	}
	var obj struct {
		Description string          `json:"description"`
		Hash        string          `json:"hash"`
		Domain      string          `json:"domain"`
		Flags       json.RawMessage `json:"flags"`
		Mods        []ModMeta       `json:"mods"`
	}
	if err := json.Unmarshal(b, &obj); err != nil {
		return err
	}
	m.Text = obj.Description
	m.Hash = obj.Hash
	m.Domain = obj.Domain
	m.Flags = nil
	if len(obj.Flags) > 0 && obj.Flags[0] == '{' {
		_ = json.Unmarshal(obj.Flags, &m.Flags)
	}
	m.Mods = obj.Mods
	return nil
}

// Property is a displayed stat line, e.g. {name:"[Physical] Damage", values:[["55-91",0]]}.
type Property struct {
	Name   string          `json:"name"`
	Values [][]interface{} `json:"values"`
}

var markupRe = regexp.MustCompile(`\[(?:[^\[\]|]+\|)?([^\[\]|]+)\]`)

// CleanMarkup strips PoE2's "[Internal|Display]"/"[Display]" markup down to display text.
func CleanMarkup(s string) string { return markupRe.ReplaceAllString(s, "$1") }

// propPlaceholderRe matches PoE2 positional property placeholders like "{0}" and "{1}".
var propPlaceholderRe = regexp.MustCompile(`\{(\d+)\}`)

// Format renders a property line for display. When Name contains positional
// placeholders like "{0}" or "{1}" (e.g. charms and flasks), each placeholder
// is substituted with the corresponding entry from Values. Otherwise it renders
// "Name: v1, v2". Value-less category headers (e.g. "[Quarterstaff]") return "".
func (p Property) Format() string {
	name := CleanMarkup(p.Name)
	rawVals := make([]string, len(p.Values))
	var vals []string
	for i, v := range p.Values {
		if len(v) > 0 {
			if s, ok := v[0].(string); ok && s != "" {
				rawVals[i] = s
				vals = append(vals, s)
			}
		}
	}
	if len(vals) == 0 {
		return ""
	}
	if propPlaceholderRe.MatchString(name) {
		return propPlaceholderRe.ReplaceAllStringFunc(name, func(match string) string {
			idx, err := strconv.Atoi(match[1 : len(match)-1])
			if err != nil || idx < 0 || idx >= len(rawVals) || rawVals[idx] == "" {
				return match
			}
			return rawVals[idx]
		})
	}
	return name + ": " + strings.Join(vals, ", ")
}

// FormatFee renders a gold fee with thousands separators (e.g. "78,171g"), or "" when <= 0.
func FormatFee(fee int) string {
	if fee <= 0 {
		return ""
	}
	s := strconv.Itoa(fee)
	n := len(s)
	if n <= 3 {
		return s + "g"
	}
	var b strings.Builder
	rem := n % 3
	if rem > 0 {
		b.WriteString(s[:rem])
	}
	for i := rem; i < n; i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	b.WriteByte('g')
	return b.String()
}

// FormattedProperties returns the formatted, non-empty property lines for an item.
func (it Item) FormattedProperties() []string {
	var out []string
	for _, p := range it.Properties {
		if f := p.Format(); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// AllMods returns implicit + explicit + rune + enchant mods, markup cleaned.
func (it Item) AllMods() []string {
	var out []string
	add := func(ms []Mod) {
		for _, m := range ms {
			if t := CleanMarkup(m.Text); t != "" {
				out = append(out, t)
			}
		}
	}
	add(it.EnchantMods)
	add(it.ImplicitMods)
	add(it.FracturedMods)
	add(it.ExplicitMods)
	add(it.DesecratedMods)
	add(it.CraftedMods)
	add(it.MutatedMods)
	add(it.SanctifiedMods)
	add(it.RuneMods)
	return out
}

// DisplayName returns a human label for the item.
func (r Result) DisplayName() string {
	switch {
	case r.Item.Name != "" && r.Item.TypeLine != "":
		return r.Item.Name + " " + r.Item.TypeLine
	case r.Item.Name != "":
		return r.Item.Name
	default:
		return r.Item.TypeLine
	}
}
