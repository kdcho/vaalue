package ritual

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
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
		t.Logf("  PROBE (%d,%d) %dx%d red=%v occ=%v best=%.3f(%s) #2=%.3f(%s)",
			p.c, p.r, p.w, p.h, cells[p.r][p.c].redTint, cells[p.r][p.c].occupied, best1, n1, best2, n2)
	}
}

func makeSyntheticDiamondSprite(w, h int, outer, inner color.RGBA) *image.RGBA {
	sprite := image.NewRGBA(image.Rect(0, 0, w, h))
	cx, cy := float64(w)/2.0, float64(h)/2.0
	rad := math.Min(cx, cy) * 0.72
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			d := math.Abs(float64(x)-cx) + math.Abs(float64(y)-cy)
			if d >= rad*0.48 && d <= rad {
				sprite.SetRGBA(x, y, outer)
			} else if d < rad*0.48 {
				sprite.SetRGBA(x, y, inner)
			}
		}
	}
	return sprite
}

func TestScanGridMatchesBlueBgUniqueDeferredBadgeRow9AndAspectFit(t *testing.T) {
	// 1) Square 94x94 Focus sprite rendered centered in a 2x3 blue-background slot.
	focusSprite := makeSyntheticDiamondSprite(94, 94, color.RGBA{90, 120, 235, 255}, color.RGBA{230, 235, 250, 255})
	focusTmpl, ok := buildIconTemplate("test/focus", focusSprite, 2, 3, []CatalogItem{
		{Name: "Test Focus", Kind: KindUnique, CellW: 2, CellH: 3, PriceExalt: 120},
	})
	if !ok {
		t.Fatal("failed to build focus template")
	}

	// 2) 1x1 Omen sprite placed in Row 9 (10th row) with a bright golden deferred badge in bottom-right.
	omenSprite := makeSyntheticDiamondSprite(48, 48, color.RGBA{220, 55, 45, 255}, color.RGBA{250, 200, 90, 255})
	omenTmpl, ok := buildIconTemplate("test/omen", omenSprite, 1, 1, []CatalogItem{
		{Name: "Test Deferred Omen", Kind: KindOmen, CellW: 1, CellH: 1, PriceExalt: 30},
	})
	if !ok {
		t.Fatal("failed to build omen template")
	}

	cat := &Catalog{ExaltPerDiv: 300, Templates: []*IconTemplate{focusTmpl, omenTmpl}}
	cat.index()

	const cell = 60
	grid := GridRect{X: 20, Y: 20, CellW: cell, CellH: cell, Cols: gridCols, Rows: gridRows}
	canvas := image.NewRGBA(image.Rect(0, 0, 20+gridCols*cell+20, 20+gridRows*cell+20))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.RGBA{6, 6, 6, 255}}, image.Point{}, draw.Src)

	// Draw blue-backed 2x3 Focus at (2, 0), centered proportionally (120x120 inside 120x180).
	focusBox := image.Rect(20+2*cell, 20+0*cell, 20+4*cell, 20+3*cell)
	draw.Draw(canvas, focusBox, &image.Uniform{C: color.RGBA{10, 18, 62, 255}}, image.Point{}, draw.Src)
	scaledFocus := areaResizeRGBA(focusSprite, 2*cell, 2*cell)
	draw.Draw(canvas, image.Rect(focusBox.Min.X, focusBox.Min.Y+cell/2, focusBox.Max.X, focusBox.Min.Y+cell/2+2*cell), scaledFocus, image.Point{}, draw.Over)

	// Draw 1x1 Omen at (0, 9) (10th row) with a bright golden deferred icon covering bottom-right 35%.
	omenBox := image.Rect(20+0*cell, 20+9*cell, 20+1*cell, 20+10*cell)
	draw.Draw(canvas, omenBox, &image.Uniform{C: color.RGBA{12, 18, 52, 255}}, image.Point{}, draw.Src)
	scaledOmen := areaResizeRGBA(omenSprite, cell, cell)
	draw.Draw(canvas, omenBox, scaledOmen, image.Point{}, draw.Over)
	deferredBadge := image.Rect(omenBox.Max.X-20, omenBox.Max.Y-20, omenBox.Max.X-2, omenBox.Max.Y-2)
	draw.Draw(canvas, deferredBadge, &image.Uniform{C: color.RGBA{240, 200, 90, 255}}, image.Point{}, draw.Src)

	got := ScanGridItems(canvas, grid, cat)
	if len(got) != 2 {
		t.Fatalf("expected 2 matches, got %d: %+v", len(got), got)
	}
	foundFocus, foundOmen := false, false
	for _, m := range got {
		if m.Name == "Test Focus" && m.Col == 2 && m.Row == 0 && m.CellW == 2 && m.CellH == 3 {
			foundFocus = true
		}
		if m.Name == "Test Deferred Omen" && m.Col == 0 && m.Row == 9 && m.CellW == 1 && m.CellH == 1 {
			foundOmen = true
		}
	}
	if !foundFocus || !foundOmen {
		t.Fatalf("missing expected matches (focus=%v omen=%v): %+v", foundFocus, foundOmen, got)
	}
}

func TestGridSignatureStabilityAndHoverReconciliation(t *testing.T) {
	const cell = 50
	grid := GridRect{X: 10, Y: 10, CellW: cell, CellH: cell, Cols: gridCols, Rows: gridRows}
	base := image.NewRGBA(image.Rect(0, 0, 10+gridCols*cell+10, 10+gridRows*cell+10))
	draw.Draw(base, base.Bounds(), &image.Uniform{C: color.RGBA{8, 8, 10, 255}}, image.Point{}, draw.Src)

	// Place 3 synthetic item blocks.
	draw.Draw(base, image.Rect(10, 10, 10+2*cell, 10+2*cell), &image.Uniform{C: color.RGBA{90, 110, 140, 255}}, image.Point{}, draw.Src)
	draw.Draw(base, image.Rect(10+2*cell, 10, 10+4*cell, 10+2*cell), &image.Uniform{C: color.RGBA{120, 90, 60, 255}}, image.Point{}, draw.Src)
	draw.Draw(base, image.Rect(10, 10+2*cell, 10+cell, 10+3*cell), &image.Uniform{C: color.RGBA{140, 50, 50, 255}}, image.Point{}, draw.Src)

	sig1 := ComputeGridSignature(base, grid)
	sig2 := ComputeGridSignature(base, grid)
	if diff := SignatureDiffCells(sig1, sig2); diff != 0 {
		t.Fatalf("identical captures should have 0 diff cells, got %d", diff)
	}

	// Simulate mouse cursor moving onto 1 empty cell (9, 2).
	withCursor := image.NewRGBA(base.Bounds())
	draw.Draw(withCursor, withCursor.Bounds(), base, image.Point{}, draw.Src)
	draw.Draw(withCursor, image.Rect(10+9*cell+10, 10+2*cell+10, 10+9*cell+35, 10+2*cell+35), &image.Uniform{C: color.RGBA{220, 60, 220, 255}}, image.Point{}, draw.Src)
	sigCursor := ComputeGridSignature(withCursor, grid)
	if diff := SignatureDiffCells(sig1, sigCursor); diff > maxCursorDiffCells {
		t.Fatalf("cursor on 1 cell should stay within maxCursorDiffCells (%d), got %d", maxCursorDiffCells, diff)
	}

	// Simulate hover occlusion vs item purchase vs reroll in reconcileHoverOcclusion.
	prev := []MatchedItem{
		{Col: 0, Row: 0, CellW: 2, CellH: 2, Name: "Item A"},
		{Col: 2, Row: 0, CellW: 2, CellH: 2, Name: "Item B"},
		{Col: 0, Row: 2, CellW: 1, CellH: 1, Name: "Item C"},
		{Col: 1, Row: 2, CellW: 1, CellH: 1, Name: "Item D"},
	}
	var cells [gridRows][gridCols]cellInfo
	// Item A & D still matched, Item B still occupied (covered by tooltip), Item C bought (empty).
	cells[0][0].occupied, cells[0][1].occupied, cells[1][0].occupied, cells[1][1].occupied = true, true, true, true
	cells[0][2].occupied, cells[0][3].occupied, cells[1][2].occupied, cells[1][3].occupied = true, true, true, true
	cells[2][1].occupied = true
	merged := reconcileHoverOcclusion(prev, []MatchedItem{prev[0], prev[3]}, cells)
	if len(merged) != 3 {
		t.Fatalf("expected Item A + D + occluded Item B kept and bought Item C dropped, got %+v", merged)
	}

	// Reroll introduces a different item at (0,0) -> accept current directly.
	rerolled := []MatchedItem{{Col: 0, Row: 0, CellW: 2, CellH: 2, Name: "New Item X"}}
	gotReroll := reconcileHoverOcclusion(prev, rerolled, cells)
	if len(gotReroll) != 1 || gotReroll[0].Name != "New Item X" {
		t.Fatalf("expected reroll to replace previous items, got %+v", gotReroll)
	}
}

func TestScanUserScreenshotIfPresent(t *testing.T) {
	imgPath := os.Getenv("RITUAL_SCREENSHOT_PATH")
	if imgPath == "" {
		t.Skip("set RITUAL_SCREENSHOT_PATH to run screenshot regression test")
	}
	f, err := os.Open(imgPath)
	if err != nil {
		t.Skip("user screenshot not available")
	}
	defer f.Close()
	repoRoot, _ := filepath.Abs("../..")
	loader := newCatalogLoader(repoRoot)
	dc, ok := loader.loadDiskCatalog()
	if !ok {
		t.Skip("cached ritual_catalog.json not available")
	}
	cat, err := loader.buildCatalog(context.Background(), *dc, false)
	if err != nil || cat.IconCount == 0 {
		t.Skip("cached ritual icons not available")
	}

	src, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	rgba := image.NewRGBA(src.Bounds())
	draw.Draw(rgba, rgba.Bounds(), src, src.Bounds().Min, draw.Src)

	full := image.NewRGBA(image.Rect(0, 0, 2560, 1440))
	draw.Draw(full, image.Rect(786, 171, 786+rgba.Bounds().Dx(), 171+rgba.Bounds().Dy()), rgba, image.Point{}, draw.Src)

	grid, score, found := FindFavoursGrid(full)
	if !found {
		t.Fatalf("FindFavoursGrid failed (score=%.3f)", score)
	}
	if grid.Cols != 12 || grid.Rows != 10 {
		t.Fatalf("expected 12x10 grid, got %dx%d", grid.Cols, grid.Rows)
	}

	// Repeated scans of the identical window must produce identical matches and 0 signature diff.
	sig1 := ComputeGridSignature(full, grid)
	sig2 := ComputeGridSignature(full, grid)
	if diff := SignatureDiffCells(sig1, sig2); diff != 0 {
		t.Fatalf("expected 0 diff cells on repeated capture, got %d", diff)
	}

	matched := ScanGridItems(full, grid, cat)
	if len(matched) != 14 {
		for _, m := range matched {
			t.Logf("  (%d,%d) %dx%d score=%.3f %s [%s]", m.Col, m.Row, m.CellW, m.CellH, m.Score, m.Name, m.Label)
		}
		t.Fatalf("expected 14 matched items, got %d", len(matched))
	}

	want := map[[4]int]string{
		{0, 0, 2, 4}: "The Surrender",
		{2, 0, 2, 3}: "The Eternal Spark",
		{4, 0, 2, 3}: "Greentusk",
		{2, 3, 2, 2}: "Rondel de Ezo",
		{5, 3, 2, 3}: "Bramblejack",
		{0, 4, 2, 2}: "Abyssus",
		{3, 5, 2, 3}: "Bluetongue",
		{1, 6, 2, 2}: "Corona of the Red Sun",
		{0, 6, 1, 1}: "Omen of Dextral Crystallisation",
		{0, 7, 1, 1}: "Omen of Catalysing Exaltation",
		{0, 8, 1, 1}: "Omen of Amelioration",
		{1, 8, 1, 1}: "Omen of Catalysing Exaltation",
		{0, 9, 1, 1}: "Omen of Catalysing Exaltation",
		{1, 9, 2, 1}: "Keelhaul",
	}
	for _, m := range matched {
		k := [4]int{m.Col, m.Row, m.CellW, m.CellH}
		exp, ok := want[k]
		if !ok {
			t.Fatalf("unexpected match at %v: %s (score=%.3f)", k, m.Name, m.Score)
		}
		if m.Name != exp {
			t.Fatalf("at %v: expected %q, got %q (score=%.3f)", k, exp, m.Name, m.Score)
		}
		delete(want, k)
	}
	if len(want) > 0 {
		t.Fatalf("unmatched expected items: %v", want)
	}
}
