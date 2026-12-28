package ritual

import (
	"hash/fnv"
	"image"
	"math"
	"sort"
)

// GridRect describes the detected 12x9 FAVOURS item grid in client-pixel coordinates.
type GridRect struct {
	X     float64
	Y     float64
	CellW float64
	CellH float64
	Cols  int
	Rows  int
}

// Width returns the full grid width in pixels.
func (g GridRect) Width() float64 { return g.CellW * float64(g.Cols) }

// Height returns the full grid height in pixels.
func (g GridRect) Height() float64 { return g.CellH * float64(g.Rows) }

// MatchedItem represents a single recognized Currency, Omen, or Unique item
// inside the Ritual FAVOURS grid.
type MatchedItem struct {
	Col       int
	Row       int
	CellW     int
	CellH     int
	Rect      image.Rectangle // grid-relative pixels (0..gridW, 0..gridH)
	Label     string
	Name      string
	Kind      ItemKind
	PriceEx   float64
	Ambiguous bool
	Score     float64
}

// GridFingerprint hashes occupied cell luminance thumbnails so the auto-detect
// watcher knows when the window rerolled or closed without re-matching templates.
func GridFingerprint(img *image.RGBA, grid GridRect) uint64 {
	h := fnv.New64a()
	var buf [1]byte
	for r := 0; r < grid.Rows; r++ {
		for c := 0; c < grid.Cols; c++ {
			cx := int(grid.X + (float64(c)+0.5)*grid.CellW)
			cy := int(grid.Y + (float64(r)+0.5)*grid.CellH)
			// Sample 3x3 cross inside each cell.
			step := int(math.Max(2, grid.CellW*0.18))
			for dy := -step; dy <= step; dy += step {
				for dx := -step; dx <= step; dx += step {
					px, py := cx+dx, cy+dy
					if px >= 0 && py >= 0 && px < img.Bounds().Dx() && py < img.Bounds().Dy() {
						off := img.PixOffset(px, py)
						buf[0] = uint8((int(img.Pix[off])*3 + int(img.Pix[off+1])*6 + int(img.Pix[off+2])) / 10 / 8)
						_, _ = h.Write(buf[:])
					}
				}
			}
		}
	}
	return h.Sum64()
}

// FindFavoursGrid locates the English PoE2 "FAVOURS" banner plaque across any
// resolution and aspect ratio, then snaps tightly to the 12x9 dark grid lines.
func FindFavoursGrid(img *image.RGBA) (GridRect, float64, bool) {
	if img == nil {
		return GridRect{}, 0, false
	}
	W := img.Bounds().Dx()
	H := img.Bounds().Dy()
	if W < 640 || H < 400 {
		return GridRect{}, 0, false
	}

	// Precompute template stats (zero-mean luminance).
	tmplMean, tmplNorm, tmplCentered := prepareFavoursTemplate()

	// Search the upper banner band at multiple slight scale adjustments around
	// H/favoursRefHeight so 16:9, 16:10, 21:9, 32:9, 720p..4K all anchor cleanly.
	yMin := int(float64(H) * 0.04)
	yMax := int(float64(H) * 0.25)
	xMin := int(float64(W) * 0.01)
	xMax := int(float64(W) * 0.90)

	// Downscale the search band to canonical height (~420px equiv -> scale ~0.50
	// at 837px) for fast matching regardless of 1080p vs 4K.
	bandH := yMax - yMin
	if bandH < 24 {
		return GridRect{}, 0, false
	}
	grayFull := extractGrayBand(img, xMin, yMin, xMax-xMin, bandH)
	bandW := xMax - xMin

	baseScale := float64(H) / favoursRefHeight
	scales := []float64{0.94, 0.97, 1.00, 1.03, 1.06}

	bestScore := -1.0
	bestCX, bestCY, bestScale := 0.0, 0.0, baseScale

	for _, sMul := range scales {
		effScale := baseScale * sMul
		tw := int(math.Round(favoursTmplW * effScale))
		th := int(math.Round(favoursTmplH * effScale))
		if tw < 30 || th < 6 || tw >= bandW || th >= bandH {
			continue
		}
		// Coarse pass (step 3x2, subsample template by 2).
		maxX := bandW - tw
		maxY := bandH - th
		for y := 0; y <= maxY; y += 2 {
			for x := 0; x <= maxX; x += 3 {
				sc := scoreScaledTmpl(grayFull, bandW, x, y, tw, th, tmplCentered, tmplNorm, 2)
				if sc > bestScore {
					bestScore = sc
					bestCX = float64(xMin+x) + float64(tw)*0.5
					bestCY = float64(yMin+y) + float64(th)*0.5
					bestScale = effScale
				}
			}
		}
	}

	if bestScore < 0.62 {
		return GridRect{}, bestScore, false
	}

	// Fine pass around the winning hit at step=1 and full template density.
	refScore := bestScore
	refCX, refCY, refScale := bestCX, bestCY, bestScale
	for _, ds := range []float64{-0.015, -0.008, 0, 0.008, 0.015} {
		effScale := bestScale * (1 + ds)
		tw := int(math.Round(favoursTmplW * effScale))
		th := int(math.Round(favoursTmplH * effScale))
		cx0 := int(math.Round(bestCX - float64(tw)*0.5 - float64(xMin)))
		cy0 := int(math.Round(bestCY - float64(th)*0.5 - float64(yMin)))
		for dy := -4; dy <= 4; dy++ {
			for dx := -6; dx <= 6; dx++ {
				sx, sy := cx0+dx, cy0+dy
				if sx < 0 || sy < 0 || sx+tw >= bandW || sy+th >= bandH {
					continue
				}
				sc := scoreScaledTmpl(grayFull, bandW, sx, sy, tw, th, tmplCentered, tmplNorm, 1)
				if sc > refScore {
					refScore = sc
					refCX = float64(xMin+sx) + float64(tw)*0.5
					refCY = float64(yMin+sy) + float64(th)*0.5
					refScale = effScale
				}
			}
		}
	}
	_ = tmplMean

	if refScore < 0.72 {
		return GridRect{}, refScore, false
	}

	effH := refScale * favoursRefHeight
	est := GridRect{
		X:     refCX + favoursRelGridLeft*effH,
		Y:     refCY + favoursRelGridTop*effH,
		CellW: favoursRelCellSize * effH,
		CellH: favoursRelCellSize * effH,
		Cols:  gridCols,
		Rows:  gridRows,
	}
	if est.X < 0 || est.Y < 0 || est.X+est.Width() > float64(W) || est.Y+est.Height() > float64(H) {
		return GridRect{}, refScore, false
	}

	refined, gridOK := refineGridLines(img, est)
	if !gridOK {
		return GridRect{}, refScore, false
	}
	return refined, refScore, true
}

func prepareFavoursTemplate() (mean, norm float64, centered []float64) {
	n := len(favoursTmplGray)
	centered = make([]float64, n)
	for _, v := range favoursTmplGray {
		mean += float64(v)
	}
	mean /= float64(n)
	var sq float64
	for i, v := range favoursTmplGray {
		d := float64(v) - mean
		centered[i] = d
		sq += d * d
	}
	return mean, math.Sqrt(sq), centered
}

func extractGrayBand(img *image.RGBA, x0, y0, w, h int) []uint8 {
	out := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			off := img.PixOffset(x0+x, y0+y)
			r := float64(img.Pix[off])
			g := float64(img.Pix[off+1])
			b := float64(img.Pix[off+2])
			out[y*w+x] = uint8(0.299*r + 0.587*g + 0.114*b)
		}
	}
	return out
}

func scoreScaledTmpl(gray []uint8, stride, x0, y0, tw, th int, tmplCentered []float64, tmplNorm float64, step int) float64 {
	var sum, sq, dot, tsq float64
	cnt := 0
	for ty := 0; ty < favoursTmplH; ty += step {
		sy := y0 + (ty*th)/favoursTmplH
		rowOff := sy * stride
		for tx := 0; tx < favoursTmplW; tx += step {
			sx := x0 + (tx*tw)/favoursTmplW
			v := float64(gray[rowOff+sx])
			sum += v
			cnt++
		}
	}
	if cnt == 0 {
		return -1
	}
	mean := sum / float64(cnt)
	for ty := 0; ty < favoursTmplH; ty += step {
		sy := y0 + (ty*th)/favoursTmplH
		rowOff := sy * stride
		tRow := ty * favoursTmplW
		for tx := 0; tx < favoursTmplW; tx += step {
			sx := x0 + (tx*tw)/favoursTmplW
			d := float64(gray[rowOff+sx]) - mean
			t := tmplCentered[tRow+tx]
			sq += d * d
			tsq += t * t
			dot += d * t
		}
	}
	_ = tmplNorm
	denom := math.Sqrt(sq * tsq)
	if denom < 1e-6 || math.Sqrt(sq/float64(cnt)) < 18 {
		// Reject flat low-contrast patches.
		return -1
	}
	return dot / denom
}

// refineGridLines nudges (X, Y, CellW, CellH) onto the actual dark Ritual grid
// border lines directly below the FAVOURS plaque and verifies that the panel
// genuinely looks like the Ritual grid (dark interior + periodic grid lines).
func refineGridLines(img *image.RGBA, est GridRect) (GridRect, bool) {
	W, H := img.Bounds().Dx(), img.Bounds().Dy()

	// Sample interior dark-pixel ratio to reject false header matches.
	darkCnt, totalCnt := 0, 0
	for y := int(est.Y) + 4; y < int(est.Y+est.Height())-4; y += 6 {
		for x := int(est.X) + 4; x < int(est.X+est.Width())-4; x += 6 {
			if x < 0 || y < 0 || x >= W || y >= H {
				continue
			}
			off := img.PixOffset(x, y)
			lum := (int(img.Pix[off]) + int(img.Pix[off+1]) + int(img.Pix[off+2])) / 3
			if lum < 45 {
				darkCnt++
			}
			totalCnt++
		}
	}
	if totalCnt == 0 || float64(darkCnt)/float64(totalCnt) < 0.50 {
		return est, false
	}

	// Score vertical grid line contrast (line luminance minus adjacent +/-3px interior).
	bestVScore := -1e9
	bestX, bestCW := est.X, est.CellW
	for _, dc := range []float64{-0.6, -0.3, 0, 0.3, 0.6} {
		cw := est.CellW + dc
		for dx := -8.0; dx <= 8.0; dx += 1.0 {
			gx := est.X + dx
			if gx < 4 || gx+cw*float64(gridCols) >= float64(W-4) {
				continue
			}
			score := 0.0
			for k := 1; k < gridCols; k++ {
				lx := int(math.Round(gx + float64(k)*cw))
				for y := int(est.Y) + 8; y < int(est.Y+est.Height())-8; y += 8 {
					l := lumAt(img, lx, y)
					side := 0.5 * (lumAt(img, lx-3, y) + lumAt(img, lx+3, y))
					if d := l - side; d > 0 && d < 60 {
						score += d
					}
				}
			}
			if score > bestVScore {
				bestVScore = score
				bestX = gx
				bestCW = cw
			}
		}
	}

	bestHScore := -1e9
	bestY, bestCH := est.Y, est.CellH
	for _, dc := range []float64{-0.6, -0.3, 0, 0.3, 0.6} {
		ch := est.CellH + dc
		for dy := -8.0; dy <= 8.0; dy += 1.0 {
			gy := est.Y + dy
			if gy < 4 || gy+ch*float64(gridRows) >= float64(H-4) {
				continue
			}
			score := 0.0
			for k := 1; k < gridRows; k++ {
				ly := int(math.Round(gy + float64(k)*ch))
				for x := int(bestX) + 8; x < int(bestX+bestCW*float64(gridCols))-8; x += 8 {
					l := lumAt(img, x, ly)
					side := 0.5 * (lumAt(img, x, ly-3) + lumAt(img, x, ly+3))
					if d := l - side; d > 0 && d < 60 {
						score += d
					}
				}
			}
			if score > bestHScore {
				bestHScore = score
				bestY = gy
				bestCH = ch
			}
		}
	}

	return GridRect{
		X:     bestX,
		Y:     bestY,
		CellW: bestCW,
		CellH: bestCH,
		Cols:  gridCols,
		Rows:  gridRows,
	}, true
}

func lumAt(img *image.RGBA, x, y int) float64 {
	off := img.PixOffset(x, y)
	return 0.299*float64(img.Pix[off]) + 0.587*float64(img.Pix[off+1]) + 0.114*float64(img.Pix[off+2])
}

// --- Cell occupancy & icon matching ------------------------------------------

type cellInfo struct {
	occupied bool
	magicBg  bool
	redTint  bool
}

type scoredCandidate struct {
	c, r  int
	tmpl  *IconTemplate
	score float64
}

// ScanGridItems matches occupied rectangles inside grid against cat.Templates
// using alpha-masked Sobel edge NCC + tint-invariant chroma similarity.
func ScanGridItems(img *image.RGBA, grid GridRect, cat *Catalog) []MatchedItem {
	if img == nil || cat == nil || len(cat.Templates) == 0 {
		return nil
	}
	cells := inspectCells(img, grid)

	// Pre-extract resized feature buffers per (c, r, w, h) footprint that is
	// completely occupied.
	type regionKey struct{ c, r, w, h int }
	cache := make(map[regionKey]*regionFeatures)
	var candidates []scoredCandidate

	const minMatchScore = 0.54
	const minRedTintScore = 0.48
	for fp, tmpls := range cat.byFootprint {
		if len(tmpls) == 0 {
			continue
		}
		for r := 0; r <= grid.Rows-fp.h; r++ {
			for c := 0; c <= grid.Cols-fp.w; c++ {
				allOcc := true
				allMagic := true
				hasRed := false
				for dy := 0; dy < fp.h; dy++ {
					for dx := 0; dx < fp.w; dx++ {
						ci := cells[r+dy][c+dx]
						if !ci.occupied {
							allOcc = false
							break
						}
						if !ci.magicBg {
							allMagic = false
						}
						if ci.redTint {
							hasRed = true
						}
					}
					if !allOcc {
						break
					}
				}
				if !allOcc {
					continue
				}
				rk := regionKey{c, r, fp.w, fp.h}
				rf, ok := cache[rk]
				if !ok {
					rf = extractRegionFeatures(img, grid, c, r, fp.w, fp.h)
					cache[rk] = rf
				}
				for _, t := range tmpls {
					// Avoid falsely tagging blue-backed magic bases that share base art
					// with a Unique item.
					if t.IsUnique && allMagic {
						continue
					}
					sc := matchRegionToTemplate(rf, t, hasRed)
					thresh := minMatchScore
					if hasRed {
						thresh = minRedTintScore
					}
					if sc >= thresh {
						candidates = append(candidates, scoredCandidate{
							c: c, r: r, tmpl: t, score: sc,
						})
					}
				}
			}
		}
	}

	// Prefer stronger matches first, breaking near-ties in favor of larger footprints
	// (so a 2x3 weapon wins over a partial 1x1 currency match inside it).
	sort.Slice(candidates, func(i, j int) bool {
		ai := candidates[i].tmpl.CellW * candidates[i].tmpl.CellH
		aj := candidates[j].tmpl.CellW * candidates[j].tmpl.CellH
		si := candidates[i].score + 0.015*float64(ai-1)
		sj := candidates[j].score + 0.015*float64(aj-1)
		if math.Abs(si-sj) > 1e-6 {
			return si > sj
		}
		return ai > aj
	})

	used := [gridRows][gridCols]bool{}
	var matched []MatchedItem
	for _, cand := range candidates {
		overlap := false
		for dy := 0; dy < cand.tmpl.CellH; dy++ {
			for dx := 0; dx < cand.tmpl.CellW; dx++ {
				if used[cand.r+dy][cand.c+dx] {
					overlap = true
					break
				}
			}
			if overlap {
				break
			}
		}
		if overlap {
			continue
		}
		for dy := 0; dy < cand.tmpl.CellH; dy++ {
			for dx := 0; dx < cand.tmpl.CellW; dx++ {
				used[cand.r+dy][cand.c+dx] = true
			}
		}
		label, sortEx, amb := cat.FormatPrice(cand.tmpl)
		first := cand.tmpl.Items[0]
		rect := image.Rect(
			int(math.Round(float64(cand.c)*grid.CellW)),
			int(math.Round(float64(cand.r)*grid.CellH)),
			int(math.Round(float64(cand.c+cand.tmpl.CellW)*grid.CellW)),
			int(math.Round(float64(cand.r+cand.tmpl.CellH)*grid.CellH)),
		)
		matched = append(matched, MatchedItem{
			Col:       cand.c,
			Row:       cand.r,
			CellW:     cand.tmpl.CellW,
			CellH:     cand.tmpl.CellH,
			Rect:      rect,
			Label:     label,
			Name:      first.Name,
			Kind:      first.Kind,
			PriceEx:   sortEx,
			Ambiguous: amb,
			Score:     cand.score,
		})
	}
	return matched
}

func inspectCells(img *image.RGBA, grid GridRect) [gridRows][gridCols]cellInfo {
	var out [gridRows][gridCols]cellInfo
	b := img.Bounds()
	for r := 0; r < grid.Rows; r++ {
		for c := 0; c < grid.Cols; c++ {
			x0 := int(grid.X + float64(c)*grid.CellW) + 4
			y0 := int(grid.Y + float64(r)*grid.CellH) + 4
			x1 := int(grid.X + float64(c+1)*grid.CellW) - 4
			y1 := int(grid.Y + float64(r+1)*grid.CellH) - 4
			if x0 < b.Min.X {
				x0 = b.Min.X
			}
			if y0 < b.Min.Y {
				y0 = b.Min.Y
			}
			if x1 > b.Max.X {
				x1 = b.Max.X
			}
			if y1 > b.Max.Y {
				y1 = b.Max.Y
			}
			if x1 <= x0 || y1 <= y0 {
				continue
			}

			var sumL, sqL, maxL float64
			var sumR, sumG, sumB float64
			var cornerR, cornerG, cornerB float64
			cnt, cornerCnt := 0, 0
			for y := y0; y < y1; y += 2 {
				for x := x0; x < x1; x += 2 {
					off := img.PixOffset(x, y)
					rv := float64(img.Pix[off])
					gv := float64(img.Pix[off+1])
					bv := float64(img.Pix[off+2])
					l := 0.299*rv + 0.587*gv + 0.114*bv
					sumL += l
					sqL += l * l
					if l > maxL {
						maxL = l
					}
					sumR += rv
					sumG += gv
					sumB += bv
					cnt++
					if (x-x0 < 8 || x1-x < 8) && (y-y0 < 8 || y1-y < 8) {
						cornerR += rv
						cornerG += gv
						cornerB += bv
						cornerCnt++
					}
				}
			}
			if cnt == 0 {
				continue
			}
			meanL := sumL / float64(cnt)
			stdL := math.Sqrt(math.Max(0, sqL/float64(cnt)-meanL*meanL))
			avgR := sumR / float64(cnt)
			avgG := sumG / float64(cnt)
			avgB := sumB / float64(cnt)

			occ := maxL >= 28 || stdL >= 6.0 || avgB-avgR >= 12 || avgR-avgB >= 18
			magic := false
			if cornerCnt > 0 {
				cr := cornerR / float64(cornerCnt)
				cg := cornerG / float64(cornerCnt)
				cb := cornerB / float64(cornerCnt)
				if cb-cr >= 12 && cb-cg >= 10 && cr <= 24 {
					magic = true
				}
			}
			red := avgR-avgB >= 18 && avgR-avgG >= 12
			out[r][c] = cellInfo{occupied: occ, magicBg: magic, redTint: red}
		}
	}
	return out
}

type regionFeatures struct {
	w, h int
	edge []float32
	chrR []float32
	chrG []float32
	chrB []float32
}

func extractRegionFeatures(img *image.RGBA, grid GridRect, c, r, cw, ch int) *regionFeatures {
	tw := cw * unitSamplePx
	th := ch * unitSamplePx

	inset := math.Max(1.0, grid.CellW*0.04)
	sx0 := grid.X + float64(c)*grid.CellW + inset
	sy0 := grid.Y + float64(r)*grid.CellH + inset
	sw := float64(cw)*grid.CellW - 2*inset
	sh := float64(ch)*grid.CellH - 2*inset
	b := img.Bounds()

	n := tw * th
	lum := make([]float32, n)
	rArr := make([]float32, n)
	gArr := make([]float32, n)
	bArr := make([]float32, n)

	for y := 0; y < th; y++ {
		sy := sy0 + (float64(y)+0.5)*sh/float64(th)
		iy := int(math.Round(sy))
		if iy < b.Min.Y {
			iy = b.Min.Y
		} else if iy >= b.Max.Y {
			iy = b.Max.Y - 1
		}
		for x := 0; x < tw; x++ {
			sx := sx0 + (float64(x)+0.5)*sw/float64(tw)
			ix := int(math.Round(sx))
			if ix < b.Min.X {
				ix = b.Min.X
			} else if ix >= b.Max.X {
				ix = b.Max.X - 1
			}
			off := img.PixOffset(ix, iy)
			rv := float32(img.Pix[off])
			gv := float32(img.Pix[off+1])
			bv := float32(img.Pix[off+2])
			idx := y*tw + x
			rArr[idx] = rv
			gArr[idx] = gv
			bArr[idx] = bv
			lum[idx] = 0.299*rv + 0.587*gv + 0.114*bv
		}
	}

	edge := make([]float32, n)
	for y := 1; y < th-1; y++ {
		for x := 1; x < tw-1; x++ {
			idx := y*tw + x
			gx := -lum[(y-1)*tw+x-1] + lum[(y-1)*tw+x+1] -
				2*lum[y*tw+x-1] + 2*lum[y*tw+x+1] -
				lum[(y+1)*tw+x-1] + lum[(y+1)*tw+x+1]
			gy := -lum[(y-1)*tw+x-1] - 2*lum[(y-1)*tw+x] - lum[(y-1)*tw+x+1] +
				lum[(y+1)*tw+x-1] + 2*lum[(y+1)*tw+x] + lum[(y+1)*tw+x+1]
			edge[idx] = float32(math.Sqrt(float64(gx*gx + gy*gy)))
		}
	}

	chrR := make([]float32, n)
	chrG := make([]float32, n)
	chrB := make([]float32, n)
	for i := 0; i < n; i++ {
		chrR[i] = rArr[i] - lum[i]
		chrG[i] = gArr[i] - lum[i]
		chrB[i] = bArr[i] - lum[i]
	}

	return &regionFeatures{w: tw, h: th, edge: edge, chrR: chrR, chrG: chrG, chrB: chrB}
}

func matchRegionToTemplate(rf *regionFeatures, t *IconTemplate, hasRedTint bool) float64 {
	if rf.w != t.Width || rf.h != t.Height || t.EdgeNorm < 1e-4 {
		return 0
	}
	n := rf.w * rf.h
	var cnt float32
	var eSum, crSum, cgSum, cbSum float32
	for i := 0; i < n; i++ {
		if t.Mask[i] == 0 {
			continue
		}
		eSum += rf.edge[i]
		crSum += rf.chrR[i]
		cgSum += rf.chrG[i]
		cbSum += rf.chrB[i]
		cnt++
	}
	if cnt < 20 {
		return 0
	}
	eMean := eSum / cnt
	crMean := crSum / cnt
	cgMean := cgSum / cnt
	cbMean := cbSum / cnt

	var eDot, eSq float32
	var cDot, cSq float32
	for i := 0; i < n; i++ {
		if t.Mask[i] == 0 {
			continue
		}
		ed := rf.edge[i] - eMean
		eDot += ed * t.Edge[i]
		eSq += ed * ed

		dr := rf.chrR[i] - crMean
		dg := rf.chrG[i] - cgMean
		db := rf.chrB[i] - cbMean
		cDot += dr*t.ChrR[i] + dg*t.ChrG[i] + db*t.ChrB[i]
		cSq += dr*dr + dg*dg + db*db
	}
	if eSq < 1e-3 {
		return 0
	}
	edgeNCC := float64(eDot) / math.Sqrt(float64(eSq)*float64(t.EdgeNorm*t.EdgeNorm))
	if edgeNCC < 0.35 {
		return 0
	}

	var chrSim float64
	if cSq > 1 && t.ChrNorm > 1 {
		chrSim = float64(cDot) / math.Sqrt(float64(cSq)*float64(t.ChrNorm*t.ChrNorm))
		if chrSim < 0 {
			chrSim = 0
		}
	} else {
		// Low-chroma monochrome icon: rely mainly on edges.
		return edgeNCC * 0.90
	}

	wEdge, wChr := 0.65, 0.35
	if hasRedTint {
		// Unaffordable red tint shifts chroma slightly; lean more on edges.
		wEdge, wChr = 0.78, 0.22
	}
	return wEdge*edgeNCC + wChr*chrSim
}
