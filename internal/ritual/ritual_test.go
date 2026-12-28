package ritual

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"testing"
)

func TestParseIconPayloadAndNormalizeURL(t *testing.T) {
	raw := "https://web.poecdn.com//gen/image/WzI1LDE0LHsiZiI6IjJESXRlbXMvQXJtb3Vycy9Cb290cy9VbmlxdWVzL0FiQWV0ZXJubyIsInciOjIsImgiOjIsInNjYWxlIjoxLCJyZWFsbSI6InBvZTIifV0/516b4991b9/AbAeterno.png"
	norm := normalizePoECDNURL(raw)
	if norm == raw {
		t.Fatalf("expected double slash normalized, got %q", norm)
	}
	p := parseIconPayload(norm)
	if p.File != "2DItems/Armours/Boots/Uniques/AbAeterno" {
		t.Fatalf("unexpected file key: %q", p.File)
	}
	if p.W != 2 || p.H != 2 {
		t.Fatalf("expected 2x2 footprint, got %dx%d", p.W, p.H)
	}
}

func TestFormatPriceAndAmbiguousRange(t *testing.T) {
	cat := &Catalog{ExaltPerDiv: 300}

	single := &IconTemplate{
		Items:    []CatalogItem{{Name: "Omen of Amelioration", PriceExalt: 37.6}},
		MinExalt: 37.6,
		MaxExalt: 37.6,
	}
	lbl, ex, amb := cat.FormatPrice(single)
	if lbl != "38 ex" || amb || math.Abs(ex-37.6) > 0.01 {
		t.Fatalf("single mismatch: lbl=%q ex=%.2f amb=%v", lbl, ex, amb)
	}

	divItem := &IconTemplate{
		Items:    []CatalogItem{{Name: "Big Unique", PriceExalt: 660}},
		MinExalt: 660,
		MaxExalt: 660,
	}
	lbl, _, amb = cat.FormatPrice(divItem)
	if lbl != "2.2 d" || amb {
		t.Fatalf("div mismatch: lbl=%q amb=%v", lbl, amb)
	}

	shared := &IconTemplate{
		Items: []CatalogItem{
			{Name: "Cheap Unique", PriceExalt: 5},
			{Name: "Chase Unique", PriceExalt: 900},
		},
		MinExalt: 5,
		MaxExalt: 900,
	}
	lbl, _, amb = cat.FormatPrice(shared)
	if !amb || lbl != "~5.0–3.0d" {
		t.Fatalf("ambiguous mismatch: lbl=%q amb=%v", lbl, amb)
	}
}

func TestExtractCDNPrices(t *testing.T) {
	d := cdnDigest{}
	d.Markets = []struct {
		League       string             `json:"league"`
		MarketPair   [2]string          `json:"market_pair"`
		VolumeTraded map[string]float64 `json:"volume_traded"`
	}{
		{
			League:     "Conquerors of Wraeclast",
			MarketPair: [2]string{metaDivine, metaExalted},
			VolumeTraded: map[string]float64{
				metaDivine:  10,
				metaExalted: 3200,
			},
		},
		{
			League:     "Conquerors of Wraeclast",
			MarketPair: [2]string{"Metadata/Items/Currency/OmenTest", metaExalted},
			VolumeTraded: map[string]float64{
				"Metadata/Items/Currency/OmenTest": 4,
				metaExalted:                        200,
			},
		},
	}
	exPx, divPx, exPerDiv := extractCDNPrices(d, "Conquerors of Wraeclast")
	if math.Abs(exPerDiv-320) > 0.01 {
		t.Fatalf("expected exPerDiv=320, got %.2f", exPerDiv)
	}
	if len(divPx) != 0 {
		t.Fatalf("unexpected divPx: %v", divPx)
	}
	if math.Abs(exPx["Metadata/Items/Currency/OmenTest"]-50) > 0.01 {
		t.Fatalf("expected omen=50ex, got %.2f", exPx["Metadata/Items/Currency/OmenTest"])
	}
}

func TestScanGridMatchesSyntheticIconUnderRedTint(t *testing.T) {
	// Build a crisp 40x40 RGBA sprite with transparent background and an off-center diamond ring.
	sprite := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for y := 4; y < 36; y++ {
		for x := 4; x < 36; x++ {
			dx := math.Abs(float64(x) - 20)
			dy := math.Abs(float64(y) - 20)
			d := dx + dy
			if d >= 7 && d <= 14 {
				sprite.SetRGBA(x, y, color.RGBA{R: 40, G: 210, B: 230, A: 255})
			} else if d < 7 {
				sprite.SetRGBA(x, y, color.RGBA{R: 245, G: 190, B: 60, A: 255})
			}
		}
	}
	tmpl, ok := buildIconTemplate("test/omen", sprite, 1, 1, []CatalogItem{
		{Name: "Test Omen", Kind: KindOmen, CellW: 1, CellH: 1, PriceExalt: 45},
	})
	if !ok {
		t.Fatal("failed to build template")
	}
	cat := &Catalog{ExaltPerDiv: 300, Templates: []*IconTemplate{tmpl}}
	cat.index()

	// Create dark 12x9 grid image with a red unaffordable tint at cell (2, 5).
	grid := GridRect{X: 20, Y: 20, CellW: 40, CellH: 40, Cols: gridCols, Rows: gridRows}
	canvas := image.NewRGBA(image.Rect(0, 0, 560, 420))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.RGBA{6, 6, 6, 255}}, image.Point{}, draw.Src)

	cellRect := image.Rect(20+2*40, 20+5*40, 20+3*40, 20+6*40)
	draw.Draw(canvas, cellRect, &image.Uniform{C: color.RGBA{75, 22, 18, 255}}, image.Point{}, draw.Src)
	draw.Draw(canvas, cellRect, sprite, image.Point{}, draw.Over)

	got := ScanGridItems(canvas, grid, cat)
	if len(got) != 1 {
		t.Fatalf("expected 1 match, got %d (%+v)", len(got), got)
	}
	if got[0].Col != 2 || got[0].Row != 5 || got[0].Label != "45 ex" {
		t.Fatalf("unexpected match: %+v", got[0])
	}
}

func TestDetectUploadedScreenshotIfPresent(t *testing.T) {
	path := `C:\Users\Krys\.gemini\antigravity-cli\brain\01fe0d4e-98f2-40fd-92d9-e7177d1224d5\.user_uploaded\uploaded_media_1798277845923.jpg`
	f, err := os.Open(path)
	if err != nil {
		t.Skip("reference screenshot not available")
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	rgba := image.NewRGBA(src.Bounds())
	draw.Draw(rgba, rgba.Bounds(), src, src.Bounds().Min, draw.Src)

	grid, score, ok := FindFavoursGrid(rgba)
	if !ok {
		t.Fatalf("expected FAVOURS grid detected, bestScore=%.3f", score)
	}
	t.Logf("detected score=%.3f X=%.1f Y=%.1f CellW=%.2f CellH=%.2f W=%.1f H=%.1f",
		score, grid.X, grid.Y, grid.CellW, grid.CellH, grid.Width(), grid.Height())
	if math.Abs(grid.X-492) > 8 || math.Abs(grid.Y-206) > 8 || math.Abs(grid.CellW-40.9) > 1.5 || math.Abs(grid.CellH-40.9) > 1.5 {
		t.Fatalf("grid alignment off from measured (492,206 40.9x40.9): %+v", grid)
	}

	// Negative test: blank image must not detect FAVOURS.
	blank := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	if _, _, found := FindFavoursGrid(blank); found {
		t.Fatal("blank image falsely detected FAVOURS")
	}

	// Rescaled resolution check (simulate 1440p height).
	scaled := resizeRGBA(rgba, 2560, 1071)
	if sg, sc, sok := FindFavoursGrid(scaled); !sok {
		t.Fatalf("expected 1440p-scaled FAVOURS detected, bestScore=%.3f", sc)
	} else {
		t.Logf("1440p-scaled score=%.3f X=%.1f Y=%.1f Cell=%.2fx%.2f", sc, sg.X, sg.Y, sg.CellW, sg.CellH)
	}
}

func TestLiveCatalogMatchScreenshot(t *testing.T) {
	if os.Getenv("RITUAL_LIVE_TEST") != "1" {
		t.Skip("set RITUAL_LIVE_TEST=1 to run live poe2scout/poecdn matching check")
	}
	path := `C:\Users\Krys\.gemini\antigravity-cli\brain\01fe0d4e-98f2-40fd-92d9-e7177d1224d5\.user_uploaded\uploaded_media_1798277845923.jpg`
	f, err := os.Open(path)
	if err != nil {
		t.Skip("reference screenshot not available")
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	rgba := image.NewRGBA(src.Bounds())
	draw.Draw(rgba, rgba.Bounds(), src, src.Bounds().Min, draw.Src)

	grid, score, ok := FindFavoursGrid(rgba)
	if !ok {
		t.Fatalf("grid not found (score=%.3f)", score)
	}
	svc, err := NewService(t.TempDir(), Options{Enabled: true, DimEnabled: true, DimBelowEx: 10})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	st, err := svc.SyncCatalog(t.Context(), true)
	if err != nil {
		t.Fatalf("sync failed: %v", err)
	}
	t.Logf("catalog: league=%s items=%d icons=%d", st.League, st.ItemCount, st.IconCount)

	matches := ScanGridItems(rgba, grid, svc.cat)
	t.Logf("matched %d items:", len(matches))
	for _, m := range matches {
		t.Logf("  (%d,%d) %dx%d score=%.3f kind=%-8s amb=%v label=%-10s name=%s",
			m.Col, m.Row, m.CellW, m.CellH, m.Score, m.Kind, m.Ambiguous, m.Label, m.Name)
	}
	cells := inspectCells(rgba, grid)
	for _, p := range []struct{ c, r, w, h int }{
		{0, 0, 2, 2}, {0, 2, 2, 2}, {2, 0, 1, 3}, {2, 0, 1, 4}, {2, 0, 2, 4}, {1, 6, 2, 3}, {3, 7, 2, 2}, {0, 6, 1, 1},
	} {
		rf := extractRegionFeatures(rgba, grid, p.c, p.r, p.w, p.h)
		var best1, best2 float64
		var n1, n2 string
		for _, tm := range svc.cat.byFootprint[footprint{p.w, p.h}] {
			sc := matchRegionToTemplate(rf, tm, cells[p.r][p.c].redTint)
			if sc > best1 {
				best2, n2 = best1, n1
				best1, n1 = sc, tm.Items[0].Name
			} else if sc > best2 {
				best2, n2 = sc, tm.Items[0].Name
			}
		}
		t.Logf("  PROBE (%d,%d) %dx%d red=%v magic=%v occ=%v best=%.3f(%s) #2=%.3f(%s)",
			p.c, p.r, p.w, p.h, cells[p.r][p.c].redTint, cells[p.r][p.c].magicBg, cells[p.r][p.c].occupied, best1, n1, best2, n2)
	}
}
