// Package ritual implements passive screen-capture detection, alpha-masked
// icon template matching, cached zero-trade-API pricing, and a click-through
// Win32 overlay for the Path of Exile 2 Ritual "FAVOURS" window.
package ritual

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	poe2ScoutBase     = "https://api.poe2scout.com"
	poeCDNExchange    = "https://web.poecdn.com"
	ritualUserAgent   = "Vaalue/1.0 (+https://github.com/kdcho/vaalue)"
	metaDivine        = "Metadata/Items/Currency/CurrencyModValues"
	metaExalted       = "Metadata/Items/Currency/CurrencyAddModToRare"
	catalogRefreshTTL = 30 * time.Minute
	maxIconBytes      = 2 << 20
	maxDigestBytes    = 32 << 20
	iconDownloadConc  = 6
	unitSamplePx      = 24 // pixels per inventory cell in template space
)

var (
	currencyCategories = []string{"currency", "ritual", "fragments"}
	uniqueCategories   = []string{"weapon", "armour", "accessory", "jewel", "flask", "map", "sanctum"}
)

// ItemKind identifies the broad Ritual reward category.
type ItemKind string

const (
	KindCurrency ItemKind = "currency"
	KindOmen     ItemKind = "omen"
	KindUnique   ItemKind = "unique"
)

// CatalogItem is one priceable PoE2 Currency, Omen, Fragment, or Unique item.
type CatalogItem struct {
	Name       string   `json:"name"`
	Kind       ItemKind `json:"kind"`
	MetaID     string   `json:"metaId,omitempty"`
	IconURL    string   `json:"iconUrl"`
	CellW      int      `json:"cellW"`
	CellH      int      `json:"cellH"`
	PriceExalt float64  `json:"priceExalt"`
	PriceDiv   float64  `json:"priceDiv"`
	Source     string   `json:"source"`
}

// IconTemplate groups one or more CatalogItems that share the exact same icon art
// (so duplicate-art uniques or omens report an honest min-max price range).
type IconTemplate struct {
	Key    string
	CellW  int
	CellH  int
	Width  int
	Height int
	// Mask is 1 inside foreground item pixels (alpha > 128), excluding top-left
	// stack count zone on 1x1 items and bottom-right deferred-icon corner.
	Mask     []uint8
	Lum      []float32 // mean-centered luminance on masked pixels
	LumNorm  float32
	Edge     []float32 // mean-centered Sobel gradient magnitude on masked pixels
	EdgeNorm float32
	ChrR     []float32 // mean-centered chroma channels (R-lum, G-lum, B-lum)
	ChrG     []float32
	ChrB     []float32
	ChrNorm  float32
	Items    []CatalogItem
	MinExalt float64
	MaxExalt float64
	MinDiv   float64
	MaxDiv   float64
	IsUnique bool
}

// Catalog holds the indexed icon templates and exchange metadata.
type Catalog struct {
	League      string
	ExaltPerDiv float64
	UpdatedAtMs int64
	ItemCount   int
	IconCount   int
	Templates   []*IconTemplate
	byFootprint map[footprint][]*IconTemplate
}

type footprint struct {
	w, h int
}

// CatalogStatus is returned to the desktop UI Settings panel.
type CatalogStatus struct {
	League      string `json:"league"`
	ItemCount   int    `json:"itemCount"`
	IconCount   int    `json:"iconCount"`
	UpdatedAtMs int64  `json:"updatedAtMs"`
	Loading     bool   `json:"loading"`
	LastError   string `json:"lastError,omitempty"`
}

func (c *Catalog) index() {
	c.byFootprint = make(map[footprint][]*IconTemplate)
	for _, t := range c.Templates {
		fp := footprint{w: t.CellW, h: t.CellH}
		c.byFootprint[fp] = append(c.byFootprint[fp], t)
	}
}

// FormatPrice renders an item's unit price cleanly in ex or div.
func (c *Catalog) FormatPrice(t *IconTemplate) (label string, sortEx float64, ambiguous bool) {
	if t == nil || len(t.Items) == 0 {
		return "?", 0, false
	}
	exPerDiv := c.ExaltPerDiv
	if exPerDiv <= 0 {
		exPerDiv = 100
	}
	minEx := t.MinExalt
	maxEx := t.MaxExalt
	if minEx <= 0 && maxEx <= 0 {
		return "?", 0, false
	}
	// Consider shared art ambiguous if range spreads noticeably (> 20% and > 2 ex).
	if len(t.Items) > 1 && maxEx > minEx*1.20 && (maxEx-minEx) >= 2 {
		return formatRange(minEx, maxEx, exPerDiv), maxEx, true
	}
	mid := (minEx + maxEx) * 0.5
	if minEx == maxEx {
		mid = minEx
	}
	return formatExalt(mid, exPerDiv), mid, len(t.Items) > 1 && maxEx > minEx*1.10
}

func formatExalt(ex, exPerDiv float64) string {
	if exPerDiv > 0 && ex >= exPerDiv*0.95 {
		div := ex / exPerDiv
		if div >= 10 {
			return fmt.Sprintf("%.0f d", div)
		}
		return fmt.Sprintf("%.1f d", div)
	}
	if ex >= 10 {
		return fmt.Sprintf("%.0f ex", math.Round(ex))
	}
	if ex >= 1 {
		return fmt.Sprintf("%.1f ex", ex)
	}
	if ex >= 0.1 {
		return fmt.Sprintf("%.2f ex", ex)
	}
	return "<0.1 ex"
}

func formatRange(minEx, maxEx, exPerDiv float64) string {
	if exPerDiv > 0 && minEx >= exPerDiv*0.95 {
		lo := minEx / exPerDiv
		hi := maxEx / exPerDiv
		if hi >= 10 {
			return fmt.Sprintf("~%.0f–%.0fd", lo, hi)
		}
		return fmt.Sprintf("~%.1f–%.1fd", lo, hi)
	}
	if maxEx >= exPerDiv*0.95 {
		return fmt.Sprintf("~%s–%.1fd", compactEx(minEx), maxEx/exPerDiv)
	}
	return fmt.Sprintf("~%s–%sex", compactEx(minEx), compactEx(maxEx))
}

func compactEx(ex float64) string {
	if ex >= 10 {
		return fmt.Sprintf("%.0f", math.Round(ex))
	}
	if ex >= 1 {
		return fmt.Sprintf("%.1f", ex)
	}
	return fmt.Sprintf("%.1f", ex)
}

// --- Fetching & caching ------------------------------------------------------

type catalogLoader struct {
	http        *http.Client
	scoutBase   string
	cdnBase     string
	iconDir     string
	catalogFile string
}

func newCatalogLoader(cacheDir string) *catalogLoader {
	iconDir := filepath.Join(cacheDir, "ritual_icons")
	return &catalogLoader{
		http:        &http.Client{Timeout: 20 * time.Second},
		scoutBase:   poe2ScoutBase,
		cdnBase:     poeCDNExchange,
		iconDir:     iconDir,
		catalogFile: filepath.Join(cacheDir, "ritual_catalog.json"),
	}
}

type diskCatalog struct {
	League      string        `json:"league"`
	ExaltPerDiv float64       `json:"exaltPerDiv"`
	UpdatedAtMs int64         `json:"updatedAtMs"`
	Items       []CatalogItem `json:"items"`
}

func (l *catalogLoader) loadDiskCatalog() (*diskCatalog, bool) {
	raw, err := os.ReadFile(l.catalogFile)
	if err != nil {
		return nil, false
	}
	var dc diskCatalog
	if err := json.Unmarshal(raw, &dc); err != nil || len(dc.Items) == 0 {
		return nil, false
	}
	return &dc, true
}

func (l *catalogLoader) saveDiskCatalog(dc diskCatalog) {
	_ = os.MkdirAll(filepath.Dir(l.catalogFile), 0755)
	if b, err := json.Marshal(dc); err == nil {
		_ = os.WriteFile(l.catalogFile, b, 0644)
	}
}

func (l *catalogLoader) fetchAll(ctx context.Context, preferredLeague string) (diskCatalog, error) {
	leagues, err := l.fetchLeagues(ctx)
	if err != nil {
		return diskCatalog{}, fmt.Errorf("fetching leagues: %w", err)
	}
	league := pickScoutLeague(leagues, preferredLeague)
	if league.Value == "" {
		return diskCatalog{}, fmt.Errorf("no active PoE2 league found")
	}

	exPerDiv := league.DivinePrice
	if exPerDiv <= 0 {
		exPerDiv = 100
	}

	var (
		mu       sync.Mutex
		items    []CatalogItem
		firstErr error
		wg       sync.WaitGroup
	)
	recordErr := func(e error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = e
		}
		mu.Unlock()
	}

	for _, cat := range currencyCategories {
		wg.Add(1)
		go func(catID string) {
			defer wg.Done()
			got, err := l.fetchCurrencyCategory(ctx, league.Value, catID, exPerDiv)
			if err != nil {
				recordErr(err)
				return
			}
			mu.Lock()
			items = append(items, got...)
			mu.Unlock()
		}(cat)
	}
	for _, cat := range uniqueCategories {
		wg.Add(1)
		go func(catID string) {
			defer wg.Done()
			got, err := l.fetchUniqueCategory(ctx, league.Value, catID, exPerDiv)
			if err != nil {
				recordErr(err)
				return
			}
			mu.Lock()
			items = append(items, got...)
			mu.Unlock()
		}(cat)
	}
	wg.Wait()

	if len(items) == 0 && firstErr != nil {
		return diskCatalog{}, firstErr
	}

	// Overlay fresher hourly Currency Exchange prices from web.poecdn.com onto
	// any currency / omen / fragment matching BaseItemTypeId.
	if cdnPrices, cdnDiv, err := l.fetchCDNPrices(ctx, league.Value); err == nil {
		if cdnDiv > 0 {
			exPerDiv = cdnDiv
		}
		for i := range items {
			if items[i].MetaID == "" {
				continue
			}
			if px, ok := cdnPrices[items[i].MetaID]; ok && px > 0 {
				items[i].PriceExalt = px
				items[i].PriceDiv = px / exPerDiv
				items[i].Source = "web.poecdn.com"
			}
		}
	}

	dc := diskCatalog{
		League:      league.Value,
		ExaltPerDiv: exPerDiv,
		UpdatedAtMs: time.Now().UnixMilli(),
		Items:       items,
	}
	l.saveDiskCatalog(dc)
	return dc, nil
}

func (l *catalogLoader) buildCatalog(ctx context.Context, dc diskCatalog, downloadMissing bool) (*Catalog, error) {
	if downloadMissing {
		if err := os.MkdirAll(l.iconDir, 0755); err == nil {
			l.ensureIcons(ctx, dc.Items)
		}
	}

	grouped := make(map[string][]CatalogItem)
	order := make([]string, 0, len(dc.Items))
	for _, it := range dc.Items {
		if it.IconURL == "" {
			continue
		}
		key := iconArtKey(it.IconURL)
		if _, exists := grouped[key]; !exists {
			order = append(order, key)
		}
		grouped[key] = append(grouped[key], it)
	}

	cat := &Catalog{
		League:      dc.League,
		ExaltPerDiv: dc.ExaltPerDiv,
		UpdatedAtMs: dc.UpdatedAtMs,
		ItemCount:   len(dc.Items),
	}
	for _, key := range order {
		group := grouped[key]
		first := group[0]
		path := l.iconPath(first.IconURL)
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		img, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			continue
		}
		w, h := first.CellW, first.CellH
		if w <= 0 || h <= 0 {
			w, h = inferFootprint(first.IconURL, img.Bounds().Dx(), img.Bounds().Dy())
		}
		tmpl, ok := buildIconTemplate(key, img, w, h, group)
		if !ok {
			continue
		}
		cat.Templates = append(cat.Templates, tmpl)
	}
	cat.IconCount = len(cat.Templates)
	cat.index()
	return cat, nil
}

func (l *catalogLoader) ensureIcons(ctx context.Context, items []CatalogItem) {
	seen := make(map[string]string)
	var todo []string
	for _, it := range items {
		if it.IconURL == "" {
			continue
		}
		k := iconArtKey(it.IconURL)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = it.IconURL
		if _, err := os.Stat(l.iconPath(it.IconURL)); err == nil {
			continue
		}
		todo = append(todo, it.IconURL)
	}
	if len(todo) == 0 {
		return
	}

	sem := make(chan struct{}, iconDownloadConc)
	var wg sync.WaitGroup
	for _, rawURL := range todo {
		select {
		case <-ctx.Done():
			return
		default:
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(u string) {
			defer wg.Done()
			defer func() { <-sem }()
			l.downloadIcon(ctx, u)
		}(rawURL)
	}
	wg.Wait()
}

func (l *catalogLoader) downloadIcon(ctx context.Context, rawURL string) {
	norm := normalizePoECDNURL(rawURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, norm, nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", ritualUserAgent)
	resp, err := l.http.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxIconBytes))
	if err != nil || len(data) < 32 {
		return
	}
	// Validate decodable PNG/image before writing cache.
	if _, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil {
		return
	}
	dst := l.iconPath(rawURL)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err == nil {
		_ = os.Rename(tmp, dst)
	}
}

func (l *catalogLoader) iconPath(rawURL string) string {
	h := sha1.Sum([]byte(iconArtKey(rawURL)))
	return filepath.Join(l.iconDir, hex.EncodeToString(h[:])+".png")
}

// normalizePoECDNURL fixes double-slash quirks sometimes returned by poe2scout
// (e.g. "https://web.poecdn.com//gen/image/...").
func normalizePoECDNURL(raw string) string {
	u := strings.TrimSpace(raw)
	if strings.HasPrefix(u, "https://web.poecdn.com//") {
		u = "https://web.poecdn.com/" + strings.TrimPrefix(u, "https://web.poecdn.com//")
	}
	return u
}

// iconArtKey extracts the underlying GGG 2DItems asset path from a web.poecdn.com
// URL when present, so identical art with different query/hash wrappers groups cleanly.
func iconArtKey(rawURL string) string {
	if p := parseIconPayload(rawURL); p.File != "" {
		return p.File
	}
	return normalizePoECDNURL(rawURL)
}

type poeIconPayload struct {
	File string `json:"f"`
	W    int    `json:"w"`
	H    int    `json:"h"`
}

func parseIconPayload(rawURL string) poeIconPayload {
	idx := strings.Index(rawURL, "/gen/image/")
	if idx < 0 {
		return poeIconPayload{}
	}
	rest := rawURL[idx+len("/gen/image/"):]
	slash := strings.IndexByte(rest, '/')
	if slash > 0 {
		rest = rest[:slash]
	}
	// Decode base64 (std or raw URL).
	dec, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil {
		dec, err = base64.StdEncoding.DecodeString(rest)
		if err != nil {
			return poeIconPayload{}
		}
	}
	// Payload looks like: [25,14,{"f":"2DItems/...","w":2,"h":3,...}]
	var arr []json.RawMessage
	if err := json.Unmarshal(dec, &arr); err != nil || len(arr) < 3 {
		return poeIconPayload{}
	}
	var p poeIconPayload
	_ = json.Unmarshal(arr[2], &p)
	return p
}

func inferFootprint(rawURL string, pxW, pxH int) (int, int) {
	if p := parseIconPayload(rawURL); p.W >= 1 && p.W <= 4 && p.H >= 1 && p.H <= 4 {
		return p.W, p.H
	}
	if pxW <= 0 || pxH <= 0 {
		return 1, 1
	}
	// Fallback from PNG pixel ratio (PoE2 2DItems sprites are roughly 78px/cell).
	w := int(math.Round(float64(pxW) / 78.0))
	h := int(math.Round(float64(pxH) / 78.0))
	if w < 1 {
		w = 1
	}
	if w > 4 {
		w = 4
	}
	if h < 1 {
		h = 1
	}
	if h > 4 {
		h = 4
	}
	return w, h
}

// buildIconTemplate fits src proportionally centered into (cellW*unitSamplePx,
// cellH*unitSamplePx) and computes alpha-masked luminance, Sobel edge magnitude,
// and tint-invariant chroma features.
func buildIconTemplate(key string, src image.Image, cellW, cellH int, items []CatalogItem) (*IconTemplate, bool) {
	if cellW < 1 || cellW > 4 || cellH < 1 || cellH > 4 {
		return nil, false
	}
	tw := cellW * unitSamplePx
	th := cellH * unitSamplePx
	dst := fitCenterAreaResize(src, tw, th)

	n := tw * th
	mask := make([]uint8, n)
	lum := make([]float32, n)
	rArr := make([]float32, n)
	gArr := make([]float32, n)
	bArr := make([]float32, n)
	activeCount := 0

	// Exclude the top-left stack-count corner on 1x1 items and the bottom-right
	// deferred-item Ritual badge corner on all items.
	excludeTL := cellW == 1 && cellH == 1
	tlW := int(math.Round(float64(unitSamplePx) * 0.33))
	tlH := int(math.Round(float64(unitSamplePx) * 0.30))
	brX := tw - int(math.Round(float64(unitSamplePx)*0.40))
	brY := th - int(math.Round(float64(unitSamplePx)*0.40))

	for y := 0; y < th; y++ {
		for x := 0; x < tw; x++ {
			off := dst.PixOffset(x, y)
			r := float32(dst.Pix[off])
			g := float32(dst.Pix[off+1])
			b := float32(dst.Pix[off+2])
			a := dst.Pix[off+3]
			idx := y*tw + x
			lum[idx] = 0.299*r + 0.587*g + 0.114*b
			rArr[idx] = r
			gArr[idx] = g
			bArr[idx] = b
			if a > 128 && !(excludeTL && x < tlW && y < tlH) && !(x >= brX && y >= brY) {
				mask[idx] = 1
				activeCount++
			}
		}
	}
	if activeCount < 24 {
		return nil, false
	}

	edge := make([]float32, n)
	var edgeMean, lumMean float32
	for y := 1; y < th-1; y++ {
		for x := 1; x < tw-1; x++ {
			idx := y*tw + x
			if mask[idx] == 0 {
				continue
			}
			gx := -lum[(y-1)*tw+x-1] + lum[(y-1)*tw+x+1] -
				2*lum[y*tw+x-1] + 2*lum[y*tw+x+1] -
				lum[(y+1)*tw+x-1] + lum[(y+1)*tw+x+1]
			gy := -lum[(y-1)*tw+x-1] - 2*lum[(y-1)*tw+x] - lum[(y-1)*tw+x+1] +
				lum[(y+1)*tw+x-1] + 2*lum[(y+1)*tw+x] + lum[(y+1)*tw+x+1]
			mag := float32(math.Sqrt(float64(gx*gx + gy*gy)))
			edge[idx] = mag
			edgeMean += mag
		}
	}
	for i := 0; i < n; i++ {
		if mask[i] != 0 {
			lumMean += lum[i]
		}
	}
	edgeMean /= float32(activeCount)
	lumMean /= float32(activeCount)

	lumCentered := make([]float32, n)
	var lumSq, edgeSq float32
	var meanCR, meanCG, meanCB float32
	for i := 0; i < n; i++ {
		if mask[i] == 0 {
			continue
		}
		ld := lum[i] - lumMean
		lumCentered[i] = ld
		lumSq += ld * ld

		edge[i] -= edgeMean
		edgeSq += edge[i] * edge[i]
		meanCR += rArr[i] - lum[i]
		meanCG += gArr[i] - lum[i]
		meanCB += bArr[i] - lum[i]
	}
	meanCR /= float32(activeCount)
	meanCG /= float32(activeCount)
	meanCB /= float32(activeCount)

	chrR := make([]float32, n)
	chrG := make([]float32, n)
	chrB := make([]float32, n)
	var chrSq float32
	for i := 0; i < n; i++ {
		if mask[i] == 0 {
			continue
		}
		dr := (rArr[i] - lum[i]) - meanCR
		dg := (gArr[i] - lum[i]) - meanCG
		db := (bArr[i] - lum[i]) - meanCB
		chrR[i] = dr
		chrG[i] = dg
		chrB[i] = db
		chrSq += dr*dr + dg*dg + db*db
	}

	minEx, maxEx := math.MaxFloat64, 0.0
	minDiv, maxDiv := math.MaxFloat64, 0.0
	allUnique := true
	for _, it := range items {
		if it.Kind != KindUnique {
			allUnique = false
		}
		if it.PriceExalt > 0 {
			if it.PriceExalt < minEx {
				minEx = it.PriceExalt
			}
			if it.PriceExalt > maxEx {
				maxEx = it.PriceExalt
			}
		}
		if it.PriceDiv > 0 {
			if it.PriceDiv < minDiv {
				minDiv = it.PriceDiv
			}
			if it.PriceDiv > maxDiv {
				maxDiv = it.PriceDiv
			}
		}
	}
	if minEx == math.MaxFloat64 {
		minEx = 0
	}
	if minDiv == math.MaxFloat64 {
		minDiv = 0
	}

	return &IconTemplate{
		Key:      key,
		CellW:    cellW,
		CellH:    cellH,
		Width:    tw,
		Height:   th,
		Mask:     mask,
		Lum:      lumCentered,
		LumNorm:  float32(math.Sqrt(float64(lumSq))),
		Edge:     edge,
		EdgeNorm: float32(math.Sqrt(float64(edgeSq))),
		ChrR:     chrR,
		ChrG:     chrG,
		ChrB:     chrB,
		ChrNorm:  float32(math.Sqrt(float64(chrSq))),
		Items:    items,
		MinExalt: minEx,
		MaxExalt: maxEx,
		MinDiv:   minDiv,
		MaxDiv:   maxDiv,
		IsUnique: allUnique,
	}, true
}

// fitCenterAreaResize fits src proportionally centered inside (tw, th) using
// box-averaged downsampling (or bilinear upsampling), matching how PoE2 renders
// aspect-mismatched sprites (such as 94x94 Foci inside 2x3 slots or 47x189
// Quarterstaves inside 2x4 slots) without stretching.
func fitCenterAreaResize(src image.Image, tw, th int) *image.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return image.NewRGBA(image.Rect(0, 0, tw, th))
	}
	scale := math.Min(float64(tw)/float64(sw), float64(th)/float64(sh))
	fw := int(math.Round(float64(sw) * scale))
	fh := int(math.Round(float64(sh) * scale))
	if fw < 1 {
		fw = 1
	} else if fw > tw {
		fw = tw
	}
	if fh < 1 {
		fh = 1
	} else if fh > th {
		fh = th
	}
	var fitted *image.RGBA
	if sw >= fw && sh >= fh {
		fitted = areaResizeRGBA(src, fw, fh)
	} else {
		fitted = resizeRGBA(src, fw, fh)
	}
	if fw == tw && fh == th {
		return fitted
	}
	out := image.NewRGBA(image.Rect(0, 0, tw, th))
	ox := (tw - fw) / 2
	oy := (th - fh) / 2
	draw.Draw(out, image.Rect(ox, oy, ox+fw, oy+fh), fitted, image.Point{}, draw.Src)
	return out
}

// areaResizeRGBA downsamples src into (tw, th) via box averaging per output pixel
// to avoid high-frequency aliasing on fine item art.
func areaResizeRGBA(src image.Image, tw, th int) *image.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	rgba := image.NewRGBA(image.Rect(0, 0, sw, sh))
	draw.Draw(rgba, rgba.Bounds(), src, sb.Min, draw.Src)
	out := image.NewRGBA(image.Rect(0, 0, tw, th))
	for y := 0; y < th; y++ {
		sy0 := y * sh / th
		sy1 := (y + 1) * sh / th
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for x := 0; x < tw; x++ {
			sx0 := x * sw / tw
			sx1 := (x + 1) * sw / tw
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			var sr, sg, sbv, sa, cnt int
			for yy := sy0; yy < sy1 && yy < sh; yy++ {
				rowOff := yy * rgba.Stride
				for xx := sx0; xx < sx1 && xx < sw; xx++ {
					off := rowOff + xx*4
					sr += int(rgba.Pix[off])
					sg += int(rgba.Pix[off+1])
					sbv += int(rgba.Pix[off+2])
					sa += int(rgba.Pix[off+3])
					cnt++
				}
			}
			od := out.PixOffset(x, y)
			if cnt > 0 {
				out.Pix[od] = uint8(sr / cnt)
				out.Pix[od+1] = uint8(sg / cnt)
				out.Pix[od+2] = uint8(sbv / cnt)
				out.Pix[od+3] = uint8(sa / cnt)
			}
		}
	}
	return out
}

// resizeRGBA performs bilinear resampling into a fresh NRGBA-compatible RGBA image.
// For PNG icons with transparency, we resample non-premultiplied R,G,B,A so edge
// colors don't darken into black halo fringes.
func resizeRGBA(src image.Image, tw, th int) *image.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	// Convert to RGBA once for fast indexed reads.
	rgba := image.NewRGBA(image.Rect(0, 0, sw, sh))
	draw.Draw(rgba, rgba.Bounds(), src, sb.Min, draw.Src)

	out := image.NewRGBA(image.Rect(0, 0, tw, th))
	scaleX := float64(sw) / float64(tw)
	scaleY := float64(sh) / float64(th)

	for y := 0; y < th; y++ {
		sy := (float64(y)+0.5)*scaleY - 0.5
		if sy < 0 {
			sy = 0
		}
		if sy > float64(sh-1) {
			sy = float64(sh - 1)
		}
		y0 := int(sy)
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		fy := sy - float64(y0)
		for x := 0; x < tw; x++ {
			sx := (float64(x)+0.5)*scaleX - 0.5
			if sx < 0 {
				sx = 0
			}
			if sx > float64(sw-1) {
				sx = float64(sw - 1)
			}
			x0 := int(sx)
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			fx := sx - float64(x0)

			w00 := (1 - fx) * (1 - fy)
			w10 := fx * (1 - fy)
			w01 := (1 - fx) * fy
			w11 := fx * fy

			o00 := rgba.PixOffset(x0, y0)
			o10 := rgba.PixOffset(x1, y0)
			o01 := rgba.PixOffset(x0, y1)
			o11 := rgba.PixOffset(x1, y1)
			od := out.PixOffset(x, y)

			for ch := 0; ch < 4; ch++ {
				v := float64(rgba.Pix[o00+ch])*w00 +
					float64(rgba.Pix[o10+ch])*w10 +
					float64(rgba.Pix[o01+ch])*w01 +
					float64(rgba.Pix[o11+ch])*w11
				if v < 0 {
					v = 0
				} else if v > 255 {
					v = 255
				}
				out.Pix[od+ch] = uint8(math.Round(v))
			}
		}
	}
	return out
}

// --- poe2scout & web.poecdn.com HTTP clients --------------------------------

type scoutLeague struct {
	Value       string  `json:"Value"`
	ShortName   string  `json:"ShortName"`
	IsCurrent   bool    `json:"IsCurrent"`
	DivinePrice float64 `json:"DivinePrice"`
}

func (l *catalogLoader) getBytes(ctx context.Context, rawURL string, limit int64) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", ritualUserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := l.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, resp.StatusCode, fmt.Errorf("GET %s: status %d", rawURL, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	return data, resp.StatusCode, err
}

func (l *catalogLoader) fetchLeagues(ctx context.Context) ([]scoutLeague, error) {
	body, _, err := l.getBytes(ctx, l.scoutBase+"/poe2/Leagues", 2<<20)
	if err != nil {
		return nil, err
	}
	var out []scoutLeague
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func pickScoutLeague(leagues []scoutLeague, preferred string) scoutLeague {
	pref := strings.TrimSpace(preferred)
	if pref != "" {
		for _, lg := range leagues {
			if strings.EqualFold(lg.Value, pref) || strings.EqualFold(lg.ShortName, pref) {
				return lg
			}
		}
	}
	for _, lg := range leagues {
		if lg.IsCurrent && !strings.HasPrefix(strings.ToUpper(lg.Value), "HC ") {
			return lg
		}
	}
	for _, lg := range leagues {
		if lg.IsCurrent {
			return lg
		}
	}
	if len(leagues) > 0 {
		return leagues[0]
	}
	return scoutLeague{}
}

type scoutCurPage struct {
	CurrentPage int `json:"CurrentPage"`
	Pages       int `json:"Pages"`
	Items       []struct {
		BaseItemTypeID string  `json:"BaseItemTypeId"`
		Text           string  `json:"Text"`
		IconURL        string  `json:"IconUrl"`
		CurrentPrice   float64 `json:"CurrentPrice"`
		ItemMetadata   struct {
			Icon string `json:"icon"`
		} `json:"ItemMetadata"`
	} `json:"Items"`
}

func (l *catalogLoader) fetchCurrencyCategory(ctx context.Context, league, catID string, exPerDiv float64) ([]CatalogItem, error) {
	var out []CatalogItem
	for page := 1; page <= 10; page++ {
		u := fmt.Sprintf("%s/poe2/Leagues/%s/Currencies/ByCategory?category=%s&page=%d&perPage=100&referenceCurrency=exalted",
			l.scoutBase, url.PathEscape(league), url.QueryEscape(catID), page)
		body, _, err := l.getBytes(ctx, u, 8<<20)
		if err != nil {
			return out, err
		}
		var pg scoutCurPage
		if err := json.Unmarshal(body, &pg); err != nil {
			return out, err
		}
		for _, it := range pg.Items {
			icon := it.ItemMetadata.Icon
			if icon == "" {
				icon = it.IconURL
			}
			icon = normalizePoECDNURL(icon)
			kind := KindCurrency
			if catID == "ritual" || strings.HasPrefix(it.Text, "Omen ") {
				kind = KindOmen
			}
			w, h := 1, 1
			if p := parseIconPayload(icon); p.W >= 1 && p.W <= 4 && p.H >= 1 && p.H <= 4 {
				w, h = p.W, p.H
			}
			px := it.CurrentPrice
			out = append(out, CatalogItem{
				Name:       it.Text,
				Kind:       kind,
				MetaID:     it.BaseItemTypeID,
				IconURL:    icon,
				CellW:      w,
				CellH:      h,
				PriceExalt: px,
				PriceDiv:   px / exPerDiv,
				Source:     "poe2scout",
			})
		}
		if pg.Pages <= 0 || page >= pg.Pages || len(pg.Items) == 0 {
			break
		}
	}
	return out, nil
}

type scoutUnqPage struct {
	CurrentPage int `json:"CurrentPage"`
	Pages       int `json:"Pages"`
	Items       []struct {
		Name         string  `json:"Name"`
		IconURL      string  `json:"IconUrl"`
		CurrentPrice float64 `json:"CurrentPrice"`
	} `json:"Items"`
}

func (l *catalogLoader) fetchUniqueCategory(ctx context.Context, league, catID string, exPerDiv float64) ([]CatalogItem, error) {
	var out []CatalogItem
	for page := 1; page <= 20; page++ {
		u := fmt.Sprintf("%s/poe2/Leagues/%s/Uniques/ByCategory?category=%s&page=%d&perPage=100&referenceCurrency=exalted",
			l.scoutBase, url.PathEscape(league), url.QueryEscape(catID), page)
		body, _, err := l.getBytes(ctx, u, 8<<20)
		if err != nil {
			return out, err
		}
		var pg scoutUnqPage
		if err := json.Unmarshal(body, &pg); err != nil {
			return out, err
		}
		for _, it := range pg.Items {
			icon := normalizePoECDNURL(it.IconURL)
			w, h := 0, 0
			if p := parseIconPayload(icon); p.W >= 1 && p.W <= 4 && p.H >= 1 && p.H <= 4 {
				w, h = p.W, p.H
			}
			px := it.CurrentPrice
			out = append(out, CatalogItem{
				Name:       it.Name,
				Kind:       KindUnique,
				IconURL:    icon,
				CellW:      w,
				CellH:      h,
				PriceExalt: px,
				PriceDiv:   px / exPerDiv,
				Source:     "poe2scout",
			})
		}
		if pg.Pages <= 0 || page >= pg.Pages || len(pg.Items) == 0 {
			break
		}
	}
	return out, nil
}

type cdnDigest struct {
	Markets []struct {
		League       string             `json:"league"`
		MarketPair   [2]string          `json:"market_pair"`
		VolumeTraded map[string]float64 `json:"volume_traded"`
	} `json:"markets"`
}

// fetchCDNPrices reads the latest published web.poecdn.com hourly exchange digest
// and returns exalt-denominated volume-weighted ratios keyed by metadata ID.
func (l *catalogLoader) fetchCDNPrices(ctx context.Context, league string) (map[string]float64, float64, error) {
	nowUnix := time.Now().UTC().Unix()
	baseHour := nowUnix - (nowUnix % 3600)

	var lastErr error
	for step := int64(0); step < 4; step++ {
		hour := baseHour - step*3600
		u := fmt.Sprintf("%s/api/currency-exchange/poe2/%d", l.cdnBase, hour)
		body, status, err := l.getBytes(ctx, u, maxDigestBytes)
		if err != nil {
			lastErr = err
			if status == http.StatusNotFound {
				continue
			}
			return nil, 0, err
		}
		var d cdnDigest
		if err := json.Unmarshal(body, &d); err != nil {
			lastErr = err
			continue
		}
		exPrices, divPrices, exPerDiv := extractCDNPrices(d, league)
		if len(exPrices) == 0 && len(divPrices) == 0 {
			lastErr = fmt.Errorf("digest %d had no pairs for %q", hour, league)
			continue
		}
		merged := map[string]float64{metaExalted: 1}
		if exPerDiv > 0 {
			merged[metaDivine] = exPerDiv
		}
		for id, px := range divPrices {
			if exPerDiv > 0 {
				merged[id] = px * exPerDiv
			}
		}
		// Prefer direct Exalted pairs over Divine-triangulated ones.
		for id, px := range exPrices {
			merged[id] = px
		}
		return merged, exPerDiv, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no digest available")
	}
	return nil, 0, lastErr
}

func extractCDNPrices(d cdnDigest, league string) (exPrices, divPrices map[string]float64, exPerDiv float64) {
	exPrices = make(map[string]float64)
	divPrices = make(map[string]float64)
	for _, m := range d.Markets {
		if !strings.EqualFold(m.League, league) {
			continue
		}
		a, b := m.MarketPair[0], m.MarketPair[1]
		va, vb := m.VolumeTraded[a], m.VolumeTraded[b]
		if va <= 0 || vb <= 0 {
			continue
		}
		switch {
		case a == metaDivine && b == metaExalted:
			exPerDiv = vb / va
		case b == metaDivine && a == metaExalted:
			exPerDiv = va / vb
		case a == metaExalted:
			exPrices[b] = va / vb
		case b == metaExalted:
			exPrices[a] = vb / va
		case a == metaDivine:
			divPrices[b] = va / vb
		case b == metaDivine:
			divPrices[a] = vb / va
		}
	}
	// Sort sanity check (unused helper kept deterministic via map reads above).
	_ = sort.Strings
	return exPrices, divPrices, exPerDiv
}

// Keep unused import check happy if image/png isn't directly referenced.
var _ = png.Decode
