package main

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type VitalReading struct {
	Current    float64
	Max        float64
	HasMax     bool
	Percent    float64
	HasPercent bool
	RawLine    string
	LineIndex  int
}

type ParsedVitals struct {
	Life *VitalReading
	Mana *VitalReading
}

type RecognizedLine struct {
	Text          string
	CenterY       float64
	NumConfidence float64
	NumMinConf    float64
}

// ComputeRegionDiffScore calculates mean absolute BGR difference (0..255) on a 4-byte BGRA frame.
func ComputeRegionDiffScore(prevBGRA, currBGRA []byte) float64 {
	if len(prevBGRA) == 0 || len(prevBGRA) != len(currBGRA) {
		return 255.0
	}
	var sum int64
	pixels := len(currBGRA) / 4
	if pixels == 0 {
		return 255.0
	}
	for i := 0; i+3 < len(currBGRA); i += 4 {
		db := int(currBGRA[i]) - int(prevBGRA[i])
		if db < 0 {
			db = -db
		}
		dg := int(currBGRA[i+1]) - int(prevBGRA[i+1])
		if dg < 0 {
			dg = -dg
		}
		dr := int(currBGRA[i+2]) - int(prevBGRA[i+2])
		if dr < 0 {
			dr = -dr
		}
		sum += int64(db + dg + dr)
	}
	return float64(sum) / float64(pixels*3)
}

// HasSignificantFrameChange returns true immediately whenever even a single HUD digit changes
// on a completely static background (>= 12 changed pixels with |dB|+|dG|+|dR| >= 48) OR when
// mean BGR diff exceeds meanThreshold, while skipping truly identical frames in ~0.03ms.
func HasSignificantFrameChange(prevBGRA, currBGRA []byte, meanThreshold float64) bool {
	if len(prevBGRA) == 0 || len(prevBGRA) != len(currBGRA) {
		return true
	}
	pixels := len(currBGRA) / 4
	if pixels == 0 {
		return true
	}
	var sum int64
	changedPx := 0
	for i := 0; i+3 < len(currBGRA); i += 4 {
		db := int(currBGRA[i]) - int(prevBGRA[i])
		if db < 0 {
			db = -db
		}
		dg := int(currBGRA[i+1]) - int(prevBGRA[i+1])
		if dg < 0 {
			dg = -dg
		}
		dr := int(currBGRA[i+2]) - int(prevBGRA[i+2])
		if dr < 0 {
			dr = -dr
		}
		d := db + dg + dr
		sum += int64(d)
		if d >= 48 {
			changedPx++
			if changedPx >= 12 {
				return true
			}
		}
	}
	return float64(sum)/float64(pixels*3) >= meanThreshold
}

func buildIntIntegral(mask []uint8, w, h int) []int {
	stride := w + 1
	ii := make([]int, stride*(h+1))
	for y := 0; y < h; y++ {
		s := 0
		rowOff := y * w
		prevRow := y * stride
		currRow := (y + 1) * stride
		for x := 0; x < w; x++ {
			s += int(mask[rowOff+x])
			ii[currRow+x+1] = ii[prevRow+x+1] + s
		}
	}
	return ii
}

func boxSumInt(ii []int, w, h, x, y, r int) int {
	stride := w + 1
	x0, y0 := maxInt(0, x-r), maxInt(0, y-r)
	x1, y1 := minInt(w-1, x+r), minInt(h-1, y+r)
	return ii[(y1+1)*stride+(x1+1)] - ii[y0*stride+(x1+1)] - ii[(y1+1)*stride+x0] + ii[y0*stride+x0]
}

func buildLocalMax3(luma []float64, w, h int) []float64 {
	out := make([]float64, w*h)
	for y := 0; y < h; y++ {
		y0, y1 := maxInt(0, y-1), minInt(h-1, y+1)
		for x := 0; x < w; x++ {
			x0, x1 := maxInt(0, x-1), minInt(w-1, x+1)
			m := 0.0
			for ny := y0; ny <= y1; ny++ {
				row := ny * w
				for nx := x0; nx <= x1; nx++ {
					if v := luma[row+nx]; v > m {
						m = v
					}
				}
			}
			out[y*w+x] = m
		}
	}
	return out
}

// floodOutsideBright marks open bright background pixels (and inter-letter bright gaps)
// via a 4-connected BFS that stops dead at ANY dark outline pixel OR anti-aliased outline corner
// (measured via localMax3 - luma), guaranteeing thin strokes like '1' and '/' are never leaked into.
func floodOutsideBright(barrier []uint8, intBarrier []int, luma, localMax3 []float64, w, h int, minSeedLuma, minFlowLuma, edgeDrop float64) []uint8 {
	outside := make([]uint8, w*h)
	queue := make([]int, 0, w*h/4)

	canFlow := func(x, y int) bool {
		idx := y*w + x
		if barrier[idx] != 0 || luma[idx] < minFlowLuma {
			return false
		}
		if localMax3[idx]-luma[idx] >= edgeDrop {
			return false
		}
		return true
	}

	// Seed 1: clearly open bright regions (zero barrier pixels in 9x9 box)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if luma[idx] >= minSeedLuma && canFlow(x, y) && boxSumInt(intBarrier, w, h, x, y, 4) == 0 {
				outside[idx] = 1
				queue = append(queue, idx)
			}
		}
	}

	// Seed 2: clean bright ROI border pixels (handles tightly cropped ROIs on white backgrounds)
	seedBorder := func(x, y int) {
		idx := y*w + x
		if outside[idx] == 0 && luma[idx] >= minSeedLuma && canFlow(x, y) && boxSumInt(intBarrier, w, h, x, y, 1) == 0 {
			outside[idx] = 1
			queue = append(queue, idx)
		}
	}
	for x := 0; x < w; x++ {
		seedBorder(x, 0)
		if h > 1 {
			seedBorder(x, h-1)
		}
	}
	for y := 1; y < h-1; y++ {
		seedBorder(0, y)
		if w > 1 {
			seedBorder(w-1, y)
		}
	}

	// 4-connected BFS prevents leaking diagonally through 1px anti-aliased outline corners
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		cy, cx := cur/w, cur%w

		if cx > 0 {
			n := cur - 1
			if outside[n] == 0 && canFlow(cx-1, cy) {
				outside[n] = 1
				queue = append(queue, n)
			}
		}
		if cx+1 < w {
			n := cur + 1
			if outside[n] == 0 && canFlow(cx+1, cy) {
				outside[n] = 1
				queue = append(queue, n)
			}
		}
		if cy > 0 {
			n := cur - w
			if outside[n] == 0 && canFlow(cx, cy-1) {
				outside[n] = 1
				queue = append(queue, n)
			}
		}
		if cy+1 < h {
			n := cur + w
			if outside[n] == 0 && canFlow(cx, cy+1) {
				outside[n] = 1
				queue = append(queue, n)
			}
		}
	}

	return outside
}

// isBoundedBetweenWalls returns true if (x, y) is strictly sandwiched between two opposing wall
// pixels along horizontal, vertical, or either diagonal axis within maxSpan without hitting outsideBg.
func isBoundedBetweenWalls(wall, outside []uint8, w, h, x, y, maxSpan int) bool {
	dirs := [4][2]int{{1, 0}, {0, 1}, {1, 1}, {1, -1}}
	for _, d := range dirs {
		dx, dy := d[0], d[1]
		dNeg := 0
		for s := 1; s <= maxSpan; s++ {
			nx, ny := x-dx*s, y-dy*s
			if nx < 0 || nx >= w || ny < 0 || ny >= h {
				break
			}
			nIdx := ny*w + nx
			if outside[nIdx] != 0 {
				break
			}
			if wall[nIdx] != 0 {
				dNeg = s
				break
			}
		}
		if dNeg == 0 {
			continue
		}
		dPos := 0
		for s := 1; s <= maxSpan; s++ {
			nx, ny := x+dx*s, y+dy*s
			if nx < 0 || nx >= w || ny < 0 || ny >= h {
				break
			}
			nIdx := ny*w + nx
			if outside[nIdx] != 0 {
				break
			}
			if wall[nIdx] != 0 {
				dPos = s
				break
			}
		}
		if dPos > 0 && dNeg+dPos <= maxSpan+2 {
			return true
		}
	}
	return false
}

// PreprocessBoundedOutline (Pass 1) isolates outlined white/silver HUD glyphs on ANY background:
// pure white snow/flash, bright yellow, pitch-black dungeon, speckled stone, colored fire/ice,
// and even half-black / half-white split backgrounds — with zero bright-background flooding!
func PreprocessBoundedOutline(bgra []byte, w, h int) []uint8 {
	out := make([]uint8, w*h)
	if w <= 0 || h <= 0 || len(bgra) < w*h*4 {
		return out
	}

	luma := make([]float64, w*h)
	sat := make([]float64, w*h)
	darkBarrier := make([]uint8, w*h)
	darkWall := make([]uint8, w*h)
	darkTight := make([]uint8, w*h)

	for idx := 0; idx < w*h; idx++ {
		off := idx * 4
		b := float64(bgra[off])
		g := float64(bgra[off+1])
		r := float64(bgra[off+2])
		y := 0.2126*r + 0.7152*g + 0.0722*b
		luma[idx] = y
		maxC := math.Max(r, math.Max(g, b))
		minC := math.Min(r, math.Min(g, b))
		if maxC > 0 {
			sat[idx] = (maxC - minC) / maxC
		}
		if y <= 115.0 {
			darkBarrier[idx] = 1
		}
		if y <= 70.0 {
			darkWall[idx] = 1
		}
		if y <= 34.0 {
			darkTight[idx] = 1
		}
	}

	localMax3 := buildLocalMax3(luma, w, h)
	intBarrier := buildIntIntegral(darkBarrier, w, h)
	intWall := buildIntIntegral(darkWall, w, h)
	intTight := buildIntIntegral(darkTight, w, h)
	// Watertight bright/mid-gray background flood: floods open gray/fog/white backgrounds (>= 156),
	// stopping dead at any dark outline (<= 115) OR anti-aliased edge drop >= 24.
	outsideBright := floodOutsideBright(darkBarrier, intBarrier, luma, localMax3, w, h, 156.0, 148.0, 24.0)
	brightBgCount := 0
	veryBrightCount := 0
	for idx, v := range outsideBright {
		if v != 0 {
			brightBgCount++
		}
		if luma[idx] >= 225.0 {
			veryBrightCount++
		}
	}
	hasBrightBg := brightBgCount > (w*h)/8 || veryBrightCount > (w*h)/6

	// Select glyph strokes strictly sealed behind dark outline walls (never outside bright background!)
	seedQueue := make([]int, 0, 1024)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if outsideBright[idx] != 0 || darkWall[idx] != 0 {
				continue
			}
			l := luma[idx]
			s := sat[idx]
			if s > 0.24 || l < 152.0 {
				continue
			}

			// Bright white digit interior (e.g. 2.181/2.181, 462/462) — require luma >= 216 and
			// solid outline wall support so isolated salt-and-pepper noise speckles never seed.
			wallSum := boxSumInt(intWall, w, h, x, y, 2)
			if l >= 216.0 && s <= 0.22 && (wallSum >= 2 || (wallSum >= 1 && isBoundedBetweenWalls(darkBarrier, outsideBright, w, h, x, y, 6))) {
				out[idx] = 1
				seedQueue = append(seedQueue, idx)
				continue
			}

			// Silver/light-gray outlined label interior (e.g. Life, Mana, Shield, Ward, Spirit)
			// Require >= 3 bright/silver 8-neighbors so isolated salt-and-pepper background specks never trigger.
			if l >= 164.0 && s <= 0.16 && boxSumInt(intTight, w, h, x, y, 2) >= 3 {
				hasL := (x >= 1 && darkTight[idx-1] == 1) || (x >= 2 && darkTight[idx-2] == 1)
				hasR := (x+1 < w && darkTight[idx+1] == 1) || (x+2 < w && darkTight[idx+2] == 1)
				hasU := (y >= 1 && darkTight[idx-w] == 1) || (y >= 2 && darkTight[idx-2*w] == 1)
				hasD := (y+1 < h && darkTight[idx+w] == 1) || (y+2 < h && darkTight[idx+2*w] == 1)
				if (hasL && hasR) || (hasU && hasD) || (boxSumInt(intTight, w, h, x, y, 2) >= 5) {
					silverNbrs := 0
					for dy := -1; dy <= 1; dy++ {
						ny := y + dy
						if ny < 0 || ny >= h {
							continue
						}
						for dx := -1; dx <= 1; dx++ {
							if dx == 0 && dy == 0 {
								continue
							}
							nx := x + dx
							if nx < 0 || nx >= w {
								continue
							}
							nIdx := ny*w + nx
							if luma[nIdx] >= 145.0 && sat[nIdx] <= 0.18 && outsideBright[nIdx] == 0 {
								silverNbrs++
							}
						}
					}
					if silverNbrs >= 2 {
						out[idx] = 1
						continue
					}
				}
			}

			// Faint-outlined silver label on bright background (darkBarrier <= 115, strictly silver luma 162..198)
			if hasBrightBg && l >= 162.0 && l <= 198.0 && s <= 0.14 && boxSumInt(intBarrier, w, h, x, y, 2) >= 3 && isBoundedBetweenWalls(darkBarrier, outsideBright, w, h, x, y, 5) {
				out[idx] = 1
			}
		}
	}

	// Safe interior hysteresis growth strictly inside white digit strokes
	for head := 0; head < len(seedQueue); head++ {
		cur := seedQueue[head]
		cy, cx := cur/w, cur%w
		for dy := -1; dy <= 1; dy++ {
			ny := cy + dy
			if ny < 0 || ny >= h {
				continue
			}
			for dx := -1; dx <= 1; dx++ {
				if dx == 0 && dy == 0 {
					continue
				}
				nx := cx + dx
				if nx < 0 || nx >= w {
					continue
				}
				nIdx := ny*w + nx
				if out[nIdx] != 0 || outsideBright[nIdx] != 0 || darkWall[nIdx] != 0 {
					continue
				}
				if luma[nIdx] >= 192.0 && sat[nIdx] <= 0.22 && boxSumInt(intWall, w, h, nx, ny, 2) >= 2 {
					out[nIdx] = 1
					seedQueue = append(seedQueue, nIdx)
				}
			}
		}
	}

	// Outline-safe 1px gap closing strictly inside sealed glyph strokes
	closed := make([]uint8, w*h)
	copy(closed, out)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			idx := y*w + x
			if out[idx] != 0 || outsideBright[idx] != 0 || darkWall[idx] != 0 || luma[idx] < 140.0 || sat[idx] > 0.20 {
				continue
			}
			if (out[idx-1] == 1 && out[idx+1] == 1) || (out[idx-w] == 1 && out[idx+w] == 1) {
				closed[idx] = 1
			}
		}
	}

	return closed
}

// PreprocessPureWhiteOutlinedDigits (Pass 2) isolates ONLY high-luminance white outlined strokes
// (luma >= 216, hysteresis >= 196) sealed behind dark outlines and excluded from outside bright bg.
// Completely immune to 155..200 gray speckled stone halos between tightly-kerned digits like "1" and "7"!
func PreprocessPureWhiteOutlinedDigits(bgra []byte, w, h int) []uint8 {
	out := make([]uint8, w*h)
	if w <= 0 || h <= 0 || len(bgra) < w*h*4 {
		return out
	}

	luma := make([]float64, w*h)
	sat := make([]float64, w*h)
	darkBarrier := make([]uint8, w*h)
	darkWall := make([]uint8, w*h)

	for idx := 0; idx < w*h; idx++ {
		off := idx * 4
		b := float64(bgra[off])
		g := float64(bgra[off+1])
		r := float64(bgra[off+2])
		y := 0.2126*r + 0.7152*g + 0.0722*b
		luma[idx] = y
		maxC := math.Max(r, math.Max(g, b))
		minC := math.Min(r, math.Min(g, b))
		if maxC > 0 {
			sat[idx] = (maxC - minC) / maxC
		}
		if y <= 115.0 {
			darkBarrier[idx] = 1
		}
		if y <= 75.0 {
			darkWall[idx] = 1
		}
	}

	localMax3 := buildLocalMax3(luma, w, h)
	intBarrier := buildIntIntegral(darkBarrier, w, h)
	intWall := buildIntIntegral(darkWall, w, h)
	outsideBright := floodOutsideBright(darkBarrier, intBarrier, luma, localMax3, w, h, 156.0, 148.0, 24.0)

	queue := make([]int, 0, 1024)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if outsideBright[idx] != 0 || darkWall[idx] != 0 {
				continue
			}
			if luma[idx] >= 216.0 && sat[idx] <= 0.24 {
				ws := boxSumInt(intWall, w, h, x, y, 2)
				if ws >= 2 || (ws >= 1 && isBoundedBetweenWalls(darkBarrier, outsideBright, w, h, x, y, 6)) {
					out[idx] = 1
					queue = append(queue, idx)
				}
			}
		}
	}

	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		cy, cx := cur/w, cur%w
		for dy := -1; dy <= 1; dy++ {
			ny := cy + dy
			if ny < 0 || ny >= h {
				continue
			}
			for dx := -1; dx <= 1; dx++ {
				if dx == 0 && dy == 0 {
					continue
				}
				nx := cx + dx
				if nx < 0 || nx >= w {
					continue
				}
				nIdx := ny*w + nx
				if out[nIdx] != 0 || outsideBright[nIdx] != 0 || darkWall[nIdx] != 0 {
					continue
				}
				if luma[nIdx] >= 194.0 && sat[nIdx] <= 0.24 && boxSumInt(intWall, w, h, nx, ny, 2) >= 2 {
					out[nIdx] = 1
					queue = append(queue, nIdx)
				}
			}
		}
	}

	closed := make([]uint8, w*h)
	copy(closed, out)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			idx := y*w + x
			if out[idx] != 0 || outsideBright[idx] != 0 || darkWall[idx] != 0 || luma[idx] < 185.0 || sat[idx] > 0.22 {
				continue
			}
			if (out[idx-1] == 1 && out[idx+1] == 1) || (out[idx-w] == 1 && out[idx+w] == 1) {
				closed[idx] = 1
			}
		}
	}
	return closed
}

// PreprocessSilverOutlinedLabels isolates ONLY neutral silver/light-gray HUD labels (luma 158..208,
// sat <= 0.16) sealed behind dark outline walls — completely immune to 240..255 white checkerboards,
// snow flashes, loot beams, pitch-black tiles, and saturated spell colors.
func PreprocessSilverOutlinedLabels(bgra []byte, w, h int) []uint8 {
	out := make([]uint8, w*h)
	if w <= 0 || h <= 0 || len(bgra) < w*h*4 {
		return out
	}

	luma := make([]float64, w*h)
	sat := make([]float64, w*h)
	darkBarrier := make([]uint8, w*h)
	darkWall := make([]uint8, w*h)
	for idx := 0; idx < w*h; idx++ {
		off := idx * 4
		b := float64(bgra[off])
		g := float64(bgra[off+1])
		r := float64(bgra[off+2])
		y := 0.2126*r + 0.7152*g + 0.0722*b
		luma[idx] = y
		maxC := math.Max(r, math.Max(g, b))
		minC := math.Min(r, math.Min(g, b))
		if maxC > 0 {
			sat[idx] = (maxC - minC) / maxC
		}
		if y <= 115.0 {
			darkBarrier[idx] = 1
		}
		if y <= 70.0 {
			darkWall[idx] = 1
		}
	}

	localMax3 := buildLocalMax3(luma, w, h)
	intBarrier := buildIntIntegral(darkBarrier, w, h)
	outsideBright := floodOutsideBright(darkBarrier, intBarrier, luma, localMax3, w, h, 156.0, 148.0, 24.0)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if outsideBright[idx] != 0 || darkWall[idx] != 0 {
				continue
			}
			l := luma[idx]
			if l >= 158.0 && l <= 208.0 && sat[idx] <= 0.16 &&
				boxSumInt(intBarrier, w, h, x, y, 2) >= 3 &&
				isBoundedBetweenWalls(darkBarrier, outsideBright, w, h, x, y, 5) {
				out[idx] = 1
			}
		}
	}

	closed := make([]uint8, w*h)
	copy(closed, out)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			idx := y*w + x
			if out[idx] != 0 || outsideBright[idx] != 0 || darkWall[idx] != 0 || luma[idx] < 145.0 || luma[idx] > 212.0 || sat[idx] > 0.18 {
				continue
			}
			if (out[idx-1] == 1 && out[idx+1] == 1) || (out[idx-w] == 1 && out[idx+w] == 1) {
				closed[idx] = 1
			}
		}
	}
	return closed
}

// PreprocessOutlinedText delegates to PreprocessBoundedOutline for backward compatibility.
func PreprocessOutlinedText(bgra []byte, w, h int) []uint8 {
	return PreprocessBoundedOutline(bgra, w, h)
}

// PreprocessDarkOutlineOnBrightBg (Pass 2) uses adaptive negative-contrast dark outlines
// (always visible on bright snow, white flashes, yellow/cyan/colored bright spells) to isolate
// glyph interiors even when the outline is faint/anti-aliased or the glyph fill is dimmed/tinted.
func PreprocessDarkOutlineOnBrightBg(bgra []byte, w, h int) []uint8 {
	out := make([]uint8, w*h)
	if w <= 0 || h <= 0 || len(bgra) < w*h*4 {
		return out
	}

	luma := make([]float64, w*h)
	sat := make([]float64, w*h)
	for idx := 0; idx < w*h; idx++ {
		off := idx * 4
		b := float64(bgra[off])
		g := float64(bgra[off+1])
		r := float64(bgra[off+2])
		luma[idx] = 0.2126*r + 0.7152*g + 0.0722*b
		maxC := math.Max(r, math.Max(g, b))
		minC := math.Min(r, math.Min(g, b))
		if maxC > 0 {
			sat[idx] = (maxC - minC) / maxC
		}
	}

	stride := w + 1
	integral := make([]float64, stride*(h+1))
	for y := 0; y < h; y++ {
		var rowSum float64
		for x := 0; x < w; x++ {
			rowSum += luma[y*w+x]
			integral[(y+1)*stride+(x+1)] = integral[y*stride+(x+1)] + rowSum
		}
	}

	darkEdge := make([]uint8, w*h)
	radius := 7
	for y := 0; y < h; y++ {
		y0 := maxInt(0, y-radius)
		y1 := minInt(h-1, y+radius)
		for x := 0; x < w; x++ {
			x0 := maxInt(0, x-radius)
			x1 := minInt(w-1, x+radius)
			area := float64((x1 - x0 + 1) * (y1 - y0 + 1))
			localMean := (integral[(y1+1)*stride+(x1+1)] -
				integral[y0*stride+(x1+1)] -
				integral[(y1+1)*stride+x0] +
				integral[y0*stride+x0]) / area

			idx := y*w + x
			l := luma[idx]
			if l <= 68.0 || (l <= 145.0 && l <= localMean-32.0) {
				darkEdge[idx] = 1
			}
		}
	}

	localMax3 := buildLocalMax3(luma, w, h)
	intEdge := buildIntIntegral(darkEdge, w, h)
	outsideBright := floodOutsideBright(darkEdge, intEdge, luma, localMax3, w, h, 156.0, 150.0, 20.0)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if outsideBright[idx] != 0 || darkEdge[idx] != 0 || luma[idx] < 135.0 || sat[idx] > 0.30 {
				continue
			}
			if isBoundedBetweenWalls(darkEdge, outsideBright, w, h, x, y, 7) {
				out[idx] = 1
			}
		}
	}

	closed := make([]uint8, w*h)
	copy(closed, out)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			idx := y*w + x
			if out[idx] != 0 || outsideBright[idx] != 0 || darkEdge[idx] != 0 || luma[idx] < 120.0 || sat[idx] > 0.30 {
				continue
			}
			if (out[idx-1] == 1 && out[idx+1] == 1) || (out[idx-w] == 1 && out[idx+w] == 1) {
				closed[idx] = 1
			}
		}
	}
	return closed
}

// PreprocessPureBrightText (Pass 3) isolates bright neutral HUD text directly against dark,
// colored (red fire, green poison, blue mana), or additive-bloom backgrounds where dark outlines
// may blend into the background or be washed out by glow.
func PreprocessPureBrightText(bgra []byte, w, h int) []uint8 {
	out := make([]uint8, w*h)
	if w <= 0 || h <= 0 || len(bgra) < w*h*4 {
		return out
	}

	luma := make([]float64, w*h)
	sat := make([]float64, w*h)
	for idx := 0; idx < w*h; idx++ {
		off := idx * 4
		b := float64(bgra[off])
		g := float64(bgra[off+1])
		r := float64(bgra[off+2])
		luma[idx] = 0.2126*r + 0.7152*g + 0.0722*b
		maxC := math.Max(r, math.Max(g, b))
		minC := math.Min(r, math.Min(g, b))
		if maxC > 0 {
			sat[idx] = (maxC - minC) / maxC
		}
	}

	stride := w + 1
	integral := make([]float64, stride*(h+1))
	for y := 0; y < h; y++ {
		var rowSum float64
		for x := 0; x < w; x++ {
			rowSum += luma[y*w+x]
			integral[(y+1)*stride+(x+1)] = integral[y*stride+(x+1)] + rowSum
		}
	}

	radius := 8
	for y := 0; y < h; y++ {
		y0 := maxInt(0, y-radius)
		y1 := minInt(h-1, y+radius)
		for x := 0; x < w; x++ {
			x0 := maxInt(0, x-radius)
			x1 := minInt(w-1, x+radius)
			area := float64((x1 - x0 + 1) * (y1 - y0 + 1))
			localMean := (integral[(y1+1)*stride+(x1+1)] -
				integral[y0*stride+(x1+1)] -
				integral[(y1+1)*stride+x0] +
				integral[y0*stride+x0]) / area

			idx := y*w + x
			l := luma[idx]
			s := sat[idx]
			margin := 24.0
			if localMean >= 120.0 {
				margin = 36.0
			}
			if (s <= 0.34 && l >= 152.0 && l >= localMean+margin) || (s <= 0.24 && l >= 216.0 && localMean <= 185.0) {
				out[idx] = 1
			}
		}
	}
	return out
}

// PreprocessBGRA (Pass 4) produces a binary foreground mask (1 = glyph ink, 0 = background)
// using Rec.709 luminance + O(1) integral-image local adaptive contrast thresholding.
func PreprocessBGRA(bgra []byte, w, h int, mode string) []uint8 {
	out := make([]uint8, w*h)
	if w <= 0 || h <= 0 || len(bgra) < w*h*4 {
		return out
	}

	luma := make([]float64, w*h)
	sat := make([]float64, w*h)
	var totalLuma float64

	for idx := 0; idx < w*h; idx++ {
		off := idx * 4
		b := float64(bgra[off])
		g := float64(bgra[off+1])
		r := float64(bgra[off+2])
		y := 0.2126*r + 0.7152*g + 0.0722*b
		luma[idx] = y
		totalLuma += y
		maxC := math.Max(r, math.Max(g, b))
		minC := math.Min(r, math.Min(g, b))
		if maxC > 0 {
			sat[idx] = (maxC - minC) / maxC
		}
	}

	globalMean := totalLuma / float64(w*h)
	brightBg := globalMean > 135.0

	stride := w + 1
	integral := make([]float64, stride*(h+1))
	for y := 0; y < h; y++ {
		var rowSum float64
		for x := 0; x < w; x++ {
			rowSum += luma[y*w+x]
			integral[(y+1)*stride+(x+1)] = integral[y*stride+(x+1)] + rowSum
		}
	}

	radius := 8
	for y := 0; y < h; y++ {
		y0 := maxInt(0, y-radius)
		y1 := minInt(h-1, y+radius)
		for x := 0; x < w; x++ {
			x0 := maxInt(0, x-radius)
			x1 := minInt(w-1, x+radius)
			area := float64((x1 - x0 + 1) * (y1 - y0 + 1))
			localSum := integral[(y1+1)*stride+(x1+1)] -
				integral[y0*stride+(x1+1)] -
				integral[(y1+1)*stride+x0] +
				integral[y0*stride+x0]
			localMean := localSum / area

			idx := y*w + x
			pxL := luma[idx]
			pxS := sat[idx]

			var isGlyph bool
			switch mode {
			case "luma-isolation":
				if brightBg {
					isGlyph = pxL < 72 && pxS < 0.42
				} else {
					isGlyph = pxL > 188 && pxS < 0.38
				}
			case "high-contrast-binary":
				if brightBg {
					isGlyph = pxL < globalMean-28
				} else {
					isGlyph = pxL > globalMean+28
				}
			case "morphological-outline":
				diff := math.Abs(pxL - localMean)
				if brightBg {
					isGlyph = pxL < localMean-20 || (diff > 40 && pxL < 95)
				} else {
					isGlyph = pxL > localMean+20 || (diff > 40 && pxL > 165)
				}
			default:
				if brightBg {
					isGlyph = pxL < localMean-22 || (pxL < 65 && localMean > 105)
				} else {
					isGlyph = pxL > localMean+22 || (pxL > 205 && localMean < 150)
				}
			}

			if isGlyph {
				out[idx] = 1
			}
		}
	}
	return out
}

type glyphTemplate struct {
	ch   rune
	rows [9]string // 7x9 normalized proportional grid
}

// Multi-style 7x9 templates covering digits, punctuation, uppercase AND lowercase HUD letters
var hudTemplates = []glyphTemplate{
	// Digits (sans-serif, Fontin/ARPG, and serif variants)
	{'0', [9]string{"0111110", "1100011", "1100011", "1100011", "1100011", "1100011", "1100011", "1100011", "0111110"}},
	{'0', [9]string{"0011100", "0110110", "1100011", "1100011", "1100011", "1100011", "1100011", "0110110", "0011100"}},
	{'1', [9]string{"0001110", "0111110", "1111110", "0000110", "0000110", "0000110", "0000110", "0000110", "0000110"}},
	{'1', [9]string{"0001111", "0111111", "1110111", "0000111", "0000111", "0000111", "0000111", "0000111", "0000111"}},
	{'1', [9]string{"0011100", "0111100", "1101100", "0001100", "0001100", "0001100", "0001100", "0001100", "1111111"}},
	{'1', [9]string{"0011000", "0111000", "1111000", "0011000", "0011000", "0011000", "0011000", "0011000", "0011000"}},
	{'2', [9]string{"0111110", "1110011", "0000011", "0000110", "0001100", "0011000", "0110000", "1111111", "1111111"}},
	{'2', [9]string{"0111110", "1100011", "0000011", "0000110", "0001100", "0011000", "0110000", "1100000", "1111111"}},
	{'3', [9]string{"0111110", "1100011", "0000011", "0000110", "0011110", "0000011", "0000011", "1100011", "0111110"}},
	{'3', [9]string{"1111110", "0000011", "0000110", "0011100", "0000110", "0000011", "0000011", "1100011", "0111110"}},
	{'4', [9]string{"0000110", "0001110", "0011110", "0110110", "1100110", "1111111", "0000110", "0000110", "0000110"}},
	{'4', [9]string{"0001110", "0011110", "0110110", "1100110", "1100110", "1111111", "1111111", "0000110", "0000110"}},
	{'5', [9]string{"1111111", "1100000", "1100000", "1111110", "0000011", "0000011", "0000011", "1100011", "0111110"}},
	{'6', [9]string{"0011110", "0110000", "1100000", "1111110", "1100011", "1100011", "1100011", "1100011", "0111110"}},
	{'6', [9]string{"0111110", "1100000", "1100000", "1111110", "1100011", "1100011", "1100011", "1100011", "0111110"}},
	{'7', [9]string{"1111111", "1100011", "0000110", "0000110", "0001100", "0001100", "0011000", "0011000", "0011000"}},
	{'7', [9]string{"1111111", "0000011", "0000110", "0001100", "0001100", "0011000", "0011000", "0110000", "0110000"}},
	{'7', [9]string{"1100000", "1111111", "0000110", "0000110", "0001100", "0011000", "0011000", "0110000", "1100000"}},
	{'7', [9]string{"1111111", "1111111", "0000110", "0001100", "0001100", "0011000", "0011000", "0110000", "1100000"}},
	{'8', [9]string{"0111110", "1100011", "1100011", "0111110", "0111110", "1100011", "1100011", "1100011", "0111110"}},
	{'8', [9]string{"0111110", "1100011", "1100011", "1111111", "0111110", "1100011", "1100011", "1100011", "0111110"}},
	{'9', [9]string{"0111110", "1100011", "1100011", "1100011", "0111111", "0000011", "0000110", "0001100", "0111000"}},
	{'9', [9]string{"0111110", "1100011", "1100011", "0111111", "0000011", "0000011", "0000110", "1100110", "0111100"}},

	// Symbols
	{'/', [9]string{"0000011", "0000110", "0000110", "0001100", "0001100", "0011000", "0011000", "0110000", "1100000"}},
	{'%', [9]string{"1100011", "1100110", "0000110", "0001100", "0011000", "0011000", "0110011", "1100011", "0000000"}},

	// Uppercase & Lowercase letters for Life, Leben, HP, Mana, MP, Shield, Ward, Spirit
	{'L', [9]string{"1100000", "1100000", "1100000", "1100000", "1100000", "1100000", "1100000", "1100000", "1111111"}},
	{'I', [9]string{"0111110", "0001100", "0001100", "0001100", "0001100", "0001100", "0001100", "0001100", "0111110"}},
	{'i', [9]string{"0011000", "0011000", "0000000", "0011000", "0011000", "0011000", "0011000", "0011000", "0011000"}},
	{'F', [9]string{"1111111", "1100000", "1100000", "1111110", "1100000", "1100000", "1100000", "1100000", "1100000"}},
	{'f', [9]string{"0011110", "0110000", "0110000", "1111110", "0110000", "0110000", "0110000", "0110000", "0110000"}},
	{'E', [9]string{"1111111", "1100000", "1100000", "1111110", "1100000", "1100000", "1100000", "1100000", "1111111"}},
	{'e', [9]string{"0111110", "1100011", "1100011", "1111111", "1111111", "1100000", "1100000", "1100011", "0111110"}},
	{'M', [9]string{"1100011", "1110111", "1111111", "1101011", "1100011", "1100011", "1100011", "1100011", "1100011"}},
	{'A', [9]string{"0011100", "0110110", "1100011", "1100011", "1111111", "1100011", "1100011", "1100011", "1100011"}},
	{'a', [9]string{"0111110", "1100011", "0000011", "0011111", "1110011", "1100011", "1100011", "1100011", "0111111"}},
	{'N', [9]string{"1100011", "1110011", "1111011", "1101111", "1100111", "1100011", "1100011", "1100011", "1100011"}},
	{'n', [9]string{"1101110", "1111011", "1100011", "1100011", "1100011", "1100011", "1100011", "1100011", "1100011"}},
	{'H', [9]string{"1100011", "1100011", "1100011", "1100011", "1111111", "1100011", "1100011", "1100011", "1100011"}},
	{'h', [9]string{"1100000", "1100000", "1100000", "1111110", "1100011", "1100011", "1100011", "1100011", "1100011"}},
	{'P', [9]string{"1111110", "1100011", "1100011", "1100011", "1111110", "1100000", "1100000", "1100000", "1100000"}},
	{'p', [9]string{"1111110", "1100011", "1100011", "1100011", "1111110", "1100000", "1100000", "1100000", "1100000"}},
	{'S', [9]string{"0111110", "1100011", "1100000", "0111100", "0001110", "0000011", "0000011", "1100011", "0111110"}},
	{'W', [9]string{"1100011", "1100011", "1100011", "1100011", "1101011", "1101011", "1111111", "1110111", "1100011"}},
	{'d', [9]string{"0000011", "0000011", "0000011", "0111111", "1100011", "1100011", "1100011", "1100011", "0111111"}},
	{'r', [9]string{"1101110", "1110011", "1100000", "1100000", "1100000", "1100000", "1100000", "1100000", "1100000"}},
	{'t', [9]string{"0011000", "0011000", "1111110", "0011000", "0011000", "0011000", "0011000", "0011011", "0001110"}},
	{'B', [9]string{"1111110", "1100011", "1100011", "1111110", "1100011", "1100011", "1100011", "1100011", "1111110"}},
}

type glyphBox struct {
	id             int
	x0, y0, x1, y1 int
	area           int
}

func (g glyphBox) width() int  { return g.x1 - g.x0 + 1 }
func (g glyphBox) height() int { return g.y1 - g.y0 + 1 }
func (g glyphBox) cy() float64 { return float64(g.y0+g.y1) / 2.0 }

// extractComponentsAndCompMap finds 8-connected foreground components, merges split i-dots
// (remapping their component ID to the parent stem), suppresses trapped counter-holes and
// concave-mouth pockets on bright/striped backgrounds, and returns the exact component-ID map.
func extractComponentsAndCompMap(bin []uint8, w, h int) ([]glyphBox, []int) {
	compMap := make([]int, w*h)
	queue := make([]int, 0, 256)
	var comps []glyphBox
	nextID := 1

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if bin[idx] == 0 || compMap[idx] != 0 {
				continue
			}
			id := nextID
			nextID++
			compMap[idx] = id
			queue = queue[:0]
			queue = append(queue, idx)
			minX, maxX, minY, maxY := x, x, y, y
			area := 0

			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				cy := cur / w
				cx := cur % w
				area++
				if cx < minX {
					minX = cx
				}
				if cx > maxX {
					maxX = cx
				}
				if cy < minY {
					minY = cy
				}
				if cy > maxY {
					maxY = cy
				}
				for dy := -1; dy <= 1; dy++ {
					ny := cy + dy
					if ny < 0 || ny >= h {
						continue
					}
					for dx := -1; dx <= 1; dx++ {
						if dx == 0 && dy == 0 {
							continue
						}
						nx := cx + dx
						if nx < 0 || nx >= w {
							continue
						}
						nIdx := ny*w + nx
						if bin[nIdx] > 0 && compMap[nIdx] == 0 {
							compMap[nIdx] = id
							queue = append(queue, nIdx)
						}
					}
				}
			}

			bw := maxX - minX + 1
			bh := maxY - minY + 1
			if area >= 3 && bh <= h-2 && bw <= w/2 {
				comps = append(comps, glyphBox{id: id, x0: minX, y0: minY, x1: maxX, y1: maxY, area: area})
			}
		}
	}

	// Filter out tiny isolated speckle noise & micro-slivers
	var realGlyphs []glyphBox
	var smallDots []glyphBox
	for _, c := range comps {
		cw, ch := c.width(), c.height()
		if ch >= 7 && c.area >= 14 {
			realGlyphs = append(realGlyphs, c)
		} else if ch >= 8 && cw >= 2 && c.area >= 12 {
			realGlyphs = append(realGlyphs, c)
		} else if c.area >= 4 && cw >= 2 && ch >= 2 && cw <= 5 && ch <= 5 &&
			maxInt(cw, ch) <= minInt(cw, ch)*2 && c.area*2 >= cw*ch {
			// Only compact square-ish dots (i-dots or thousands/decimal periods) — never tall 2x6 noise slivers!
			smallDots = append(smallDots, c)
		}
	}

	// Suppress counter-holes and concave-mouth pockets enclosed inside another real glyph's bounding box
	// (e.g. white background trapped inside closed loops of 0/4/6/8/9/a/e or concave mouth of 2/3/5 on stripes!)
	remapID := make([]int, nextID)
	var nonHoleGlyphs []glyphBox
	for i, c := range realGlyphs {
		isHole := false
		for j, o := range realGlyphs {
			if i == j {
				continue
			}
			strictlyInside := c.x0 > o.x0 && c.x1 < o.x1 && c.y0 > o.y0 && c.y1 < o.y1 && o.area >= c.area
			concavePocket := c.x0 >= o.x0 && c.x1 <= o.x1 && c.y0 >= o.y0 && c.y1 <= o.y1 && o.area > c.area*2 && c.height() < o.height()-2
			if strictlyInside || concavePocket {
				isHole = true
				break
			}
		}
		if !isHole {
			nonHoleGlyphs = append(nonHoleGlyphs, c)
			remapID[c.id] = c.id
		}
	}
	realGlyphs = nonHoleGlyphs

	// Merge i-dots sitting directly above a narrow vertical stem, and keep compact baseline dots
	for _, dot := range smallDots {
		insideLoop := false
		for _, g := range realGlyphs {
			if dot.x0 >= g.x0 && dot.x1 <= g.x1 && dot.y0 >= g.y0 && dot.y1 <= g.y1 {
				insideLoop = true
				break
			}
		}
		if insideLoop {
			continue
		}

		merged := false
		dotCx := float64(dot.x0+dot.x1) / 2.0
		for i := range realGlyphs {
			g := &realGlyphs[i]
			if dot.y1 <= g.y0 && g.y0-dot.y1 <= 6 && dotCx >= float64(g.x0-2) && dotCx <= float64(g.x1+2) && g.width() <= 8 {
				g.y0 = dot.y0
				if dot.x0 < g.x0 {
					g.x0 = dot.x0
				}
				if dot.x1 > g.x1 {
					g.x1 = dot.x1
				}
				g.area += dot.area
				remapID[dot.id] = g.id
				merged = true
				break
			}
		}
		if !merged {
			overlapsGlyph := false
			nearLeft, nearRight := false, false
			for _, g := range realGlyphs {
				if dot.y0 >= g.y0 && dot.y1 <= g.y1+3 {
					if dot.x0 >= g.x0 && dot.x1 <= g.x1 {
						overlapsGlyph = true
						break
					}
				}
				// Genuine thousands/decimal period sits strictly on the digit baseline
				if dot.y0 >= g.y1-4 && dot.y1 <= g.y1+2 && g.height() >= 10 {
					if g.x1 < dot.x0 && dot.x0-g.x1 <= 6 {
						nearLeft = true
					}
					if g.x0 > dot.x1 && g.x0-dot.x1 <= 6 {
						nearRight = true
					}
				}
			}
			if !overlapsGlyph && nearLeft && nearRight {
				remapID[dot.id] = dot.id
				realGlyphs = append(realGlyphs, dot)
			}
		}
	}

	// Apply remap (erasing dropped noise & trapped holes to 0 while merging i-dots onto stem ID)
	for idx, id := range compMap {
		if id > 0 {
			compMap[idx] = remapID[id]
		}
	}

	return realGlyphs, compMap
}

// extractComponentsAndCleanBin kept as a helper returning a binary mask of kept glyph pixels.
func extractComponentsAndCleanBin(bin []uint8, w, h int) ([]glyphBox, []uint8) {
	glyphs, compMap := extractComponentsAndCompMap(bin, w, h)
	cleanBin := make([]uint8, w*h)
	for idx, id := range compMap {
		if id > 0 {
			cleanBin[idx] = 1
		}
	}
	return glyphs, cleanBin
}

// splitTouchedGlyph recursively splits overly wide merged glyphs (e.g. "28" touching by 1px) at their vertical valley.
func splitTouchedGlyph(compMap []int, imgW int, g glyphBox, medianH float64) []glyphBox {
	if float64(g.width()) <= float64(g.height())*1.38 || g.width() < 16 {
		return []glyphBox{g}
	}
	startX := g.x0 + g.width()/4
	endX := g.x1 - g.width()/4
	bestX := -1
	bestInk := 1 << 30
	for x := startX; x <= endX; x++ {
		ink := 0
		for y := g.y0; y <= g.y1; y++ {
			if compMap[y*imgW+x] == g.id {
				ink++
			}
		}
		if ink < bestInk {
			bestInk = ink
			bestX = x
		}
	}
	if bestX <= g.x0+2 || bestX >= g.x1-2 || float64(bestInk) > float64(g.height())*0.24 {
		return []glyphBox{g}
	}
	left := trimBoxComp(compMap, imgW, g.id, g.x0, g.y0, bestX-1, g.y1)
	right := trimBoxComp(compMap, imgW, g.id, bestX+1, g.y0, g.x1, g.y1)
	var res []glyphBox
	if left.area >= 4 {
		res = append(res, splitTouchedGlyph(compMap, imgW, left, medianH)...)
	}
	if right.area >= 4 {
		res = append(res, splitTouchedGlyph(compMap, imgW, right, medianH)...)
	}
	if len(res) == 0 {
		return []glyphBox{g}
	}
	return res
}

func trimBoxComp(compMap []int, imgW, id, x0, y0, x1, y1 int) glyphBox {
	minX, maxX, minY, maxY := x1, x0, y1, y0
	area := 0
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if compMap[y*imgW+x] == id {
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
				area++
			}
		}
	}
	if area == 0 {
		return glyphBox{}
	}
	return glyphBox{id: id, x0: minX, y0: minY, x1: maxX, y1: maxY, area: area}
}

func classifyWordWithConf(compMap []int, w int, word []glyphBox, medianH float64, charMode int) (string, float64, float64) {
	var sb strings.Builder
	var sumConf float64
	minConf := 1.0
	scoredCnt := 0
	for _, gb := range word {
		ch, conf := classifyGlyphBoxWithScore(compMap, w, gb, medianH, charMode)
		if ch != 0 {
			sb.WriteRune(ch)
			if ch != '.' {
				sumConf += conf
				if conf < minConf {
					minConf = conf
				}
				scoredCnt++
			}
		}
	}
	if scoredCnt == 0 {
		return sb.String(), 0, 0
	}
	return sb.String(), sumConf / float64(scoredCnt), minConf
}

func classifyWord(compMap []int, w int, word []glyphBox, medianH float64, charMode int) string {
	txt, _, _ := classifyWordWithConf(compMap, w, word, medianH, charMode)
	return txt
}

// RecognizeLinesWithYFromBinary clusters connected components into horizontal text rows
// (independent of vertical line order) and returns each recognized line together with its vertical center
// and numeric glyph confidence scores.
func RecognizeLinesWithYFromBinary(bin []uint8, w, h int) []RecognizedLine {
	if w <= 0 || h <= 0 || len(bin) < w*h {
		return nil
	}

	rawComps, compMap := extractComponentsAndCompMap(bin, w, h)
	if len(rawComps) == 0 {
		return nil
	}

	heights := make([]int, 0, len(rawComps))
	for _, c := range rawComps {
		if c.height() >= 7 {
			heights = append(heights, c.height())
		}
	}
	if len(heights) == 0 {
		return nil
	}
	sort.Ints(heights)
	medianH := float64(heights[len(heights)/2])

	var comps []glyphBox
	for _, c := range rawComps {
		comps = append(comps, splitTouchedGlyph(compMap, w, c, medianH)...)
	}

	sort.Slice(comps, func(i, j int) bool {
		return comps[i].cy() < comps[j].cy()
	})

	type textRow struct {
		centerY float64
		boxes   []glyphBox
	}
	var rows []textRow
	rowTol := math.Max(6.0, medianH*0.62)

	for _, c := range comps {
		placed := false
		for i := range rows {
			if math.Abs(c.cy()-rows[i].centerY) <= rowTol {
				rows[i].boxes = append(rows[i].boxes, c)
				if c.height() >= 7 {
					sum := 0.0
					cnt := 0.0
					for _, b := range rows[i].boxes {
						if b.height() >= 7 {
							sum += b.cy()
							cnt++
						}
					}
					if cnt > 0 {
						rows[i].centerY = sum / cnt
					}
				}
				placed = true
				break
			}
		}
		if !placed {
			rows = append(rows, textRow{centerY: c.cy(), boxes: []glyphBox{c}})
		}
	}

	sort.Slice(rows, func(i, j int) bool {
		return rows[i].centerY < rows[j].centerY
	})

	var lines []RecognizedLine
	for _, row := range rows {
		if len(row.boxes) < 2 {
			continue
		}
		sort.Slice(row.boxes, func(i, j int) bool {
			return row.boxes[i].x0 < row.boxes[j].x0
		})

		// Find the primary column gap separating Label (left) from Numeric Value (right).
		minColGap := math.Max(5.0, medianH*0.52)
		splitAt := -1
		bestGap := 0.0
		for i := 1; i < len(row.boxes); i++ {
			gap := float64(row.boxes[i].x0 - row.boxes[i-1].x1)
			if gap >= minColGap && gap > bestGap {
				bestGap = gap
				splitAt = i
			}
		}

		if splitAt > 0 && splitAt < len(row.boxes) {
			leftBoxes := row.boxes[:splitAt]
			rightBoxes := row.boxes[splitAt:]
			if len(leftBoxes) >= 2 && len(rightBoxes) >= 2 {
				labelTok := classifyWord(compMap, w, leftBoxes, medianH, 2)
				valueTok, avgConf, minConf := classifyWordWithConf(compMap, w, rightBoxes, medianH, 1)
				if labelTok != "" && valueTok != "" {
					lines = append(lines, RecognizedLine{
						Text:          labelTok + " " + valueTok,
						CenterY:       row.centerY,
						NumConfidence: avgConf,
						NumMinConf:    minConf,
					})
					continue
				}
			} else if len(leftBoxes) == 1 && len(rightBoxes) >= 3 && bestGap >= math.Max(10.0, medianH*0.95) {
				// Single stray label/noise fragment across a wide column gap: never glue it onto the numeric value!
				valueTok, avgConf, minConf := classifyWordWithConf(compMap, w, rightBoxes, medianH, 1)
				normNum := NormalizeNumericOcrToken(valueTok)
				if reRatio.MatchString(normNum) || rePercent.MatchString(normNum) {
					lines = append(lines, RecognizedLine{
						Text:          valueTok,
						CenterY:       row.centerY,
						NumConfidence: avgConf,
						NumMinConf:    minConf,
					})
					continue
				}
			}
		}

		// Fallback for single-column rows (e.g. Pass 2 pure white digits, or occluded label leaving only "2.181/2.181"):
		numTok, avgConf, minConf := classifyWordWithConf(compMap, w, row.boxes, medianH, 1)
		normNum := NormalizeNumericOcrToken(numTok)
		if reRatio.MatchString(normNum) || rePercent.MatchString(normNum) {
			lines = append(lines, RecognizedLine{
				Text:          numTok,
				CenterY:       row.centerY,
				NumConfidence: avgConf,
				NumMinConf:    minConf,
			})
			continue
		}
		mixTok, mixAvg, mixMin := classifyWordWithConf(compMap, w, row.boxes, medianH, 0)
		if mixTok != "" {
			lines = append(lines, RecognizedLine{
				Text:          mixTok,
				CenterY:       row.centerY,
				NumConfidence: mixAvg,
				NumMinConf:    mixMin,
			})
		}
	}

	return lines
}

// RecognizeLabelOnlyRowsWithY clusters connected components into horizontal rows and classifies
// each row strictly in letter mode (charMode=2) for clean label-Y localization on extreme backgrounds.
func RecognizeLabelOnlyRowsWithY(bin []uint8, w, h int) []RecognizedLine {
	if w <= 0 || h <= 0 || len(bin) < w*h {
		return nil
	}
	rawComps, compMap := extractComponentsAndCompMap(bin, w, h)
	if len(rawComps) == 0 {
		return nil
	}
	heights := make([]int, 0, len(rawComps))
	for _, c := range rawComps {
		if c.height() >= 7 {
			heights = append(heights, c.height())
		}
	}
	if len(heights) == 0 {
		return nil
	}
	sort.Ints(heights)
	capIdx := (len(heights) * 85) / 100
	if capIdx >= len(heights) {
		capIdx = len(heights) - 1
	}
	medianH := float64(heights[capIdx])

	var comps []glyphBox
	for _, c := range rawComps {
		comps = append(comps, splitTouchedGlyph(compMap, w, c, medianH)...)
	}
	sort.Slice(comps, func(i, j int) bool { return comps[i].cy() < comps[j].cy() })

	type textRow struct {
		centerY float64
		boxes   []glyphBox
	}
	var rows []textRow
	rowTol := math.Max(6.0, medianH*0.62)
	for _, c := range comps {
		placed := false
		for i := range rows {
			if math.Abs(c.cy()-rows[i].centerY) <= rowTol {
				rows[i].boxes = append(rows[i].boxes, c)
				if c.height() >= 7 {
					sum, cnt := 0.0, 0.0
					for _, b := range rows[i].boxes {
						if b.height() >= 7 {
							sum += b.cy()
							cnt++
						}
					}
					if cnt > 0 {
						rows[i].centerY = sum / cnt
					}
				}
				placed = true
				break
			}
		}
		if !placed {
			rows = append(rows, textRow{centerY: c.cy(), boxes: []glyphBox{c}})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].centerY < rows[j].centerY })

	var lines []RecognizedLine
	for _, row := range rows {
		if len(row.boxes) < 2 {
			continue
		}
		sort.Slice(row.boxes, func(i, j int) bool { return row.boxes[i].x0 < row.boxes[j].x0 })
		tok := classifyWord(compMap, w, row.boxes, medianH, 2)
		if tok != "" {
			lines = append(lines, RecognizedLine{Text: tok, CenterY: row.centerY})
		}
	}
	return lines
}

// RecognizeLinesFromBinary returns recognized text rows (compatible wrapper around RecognizeLinesWithYFromBinary).
func RecognizeLinesFromBinary(bin []uint8, w, h int) []string {
	withY := RecognizeLinesWithYFromBinary(bin, w, h)
	if len(withY) == 0 {
		return nil
	}
	out := make([]string, len(withY))
	for i, l := range withY {
		out[i] = l.Text
	}
	return out
}

func classifyGlyphBox(compMap []int, imgW int, gb glyphBox, medianH float64, charMode int) rune {
	ch, _ := classifyGlyphBoxWithScore(compMap, imgW, gb, medianH, charMode)
	return ch
}

func classifyGlyphBoxWithScore(compMap []int, imgW int, gb glyphBox, medianH float64, charMode int) (rune, float64) {
	gw := gb.width()
	gh := gb.height()
	if gw <= 0 || gh <= 0 {
		return 0, 0
	}

	// Small punctuation dot (thousands separator or decimal)
	if float64(gh) <= medianH*0.42 && float64(gw) <= medianH*0.42 {
		if charMode == 2 {
			return 0, 0
		}
		return '.', 0.85
	}

	// In numeric value zone, real digits & '/' are always full height (>= 0.72 * medianH).
	if charMode == 1 && float64(gh) < medianH*0.72 {
		return 0, 0
	}

	aspect := float64(gw) / float64(gh)
	if aspect < 0.32 {
		if charMode == 1 || charMode == 0 {
			topRight, botLeft := 0, 0
			midY := (gb.y0 + gb.y1) / 2
			midX := (gb.x0 + gb.x1) / 2
			for y := gb.y0; y <= midY; y++ {
				for x := midX; x <= gb.x1; x++ {
					if compMap[y*imgW+x] == gb.id {
						topRight++
					}
				}
			}
			for y := midY; y <= gb.y1; y++ {
				for x := gb.x0; x <= midX; x++ {
					if compMap[y*imgW+x] == gb.id {
						botLeft++
					}
				}
			}
			if gw >= 4 && topRight > 0 && botLeft > 0 && topRight+botLeft > gb.area*7/10 {
				return '/', 0.85
			}
			if charMode == 1 {
				return '1', 0.80
			}
		}
		return 'i', 0.80
	}

	// Resample strictly this glyph component's own pixels to 7x9 grid
	var sample [9][7]float64
	for ty := 0; ty < 9; ty++ {
		sy0 := gb.y0 + (ty*gh)/9
		sy1 := gb.y0 + ((ty+1)*gh)/9
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for tx := 0; tx < 7; tx++ {
			sx0 := gb.x0 + (tx*gw)/7
			sx1 := gb.x0 + ((tx+1)*gw)/7
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			hits := 0
			total := 0
			for y := sy0; y < sy1 && y <= gb.y1; y++ {
				for x := sx0; x < sx1 && x <= gb.x1; x++ {
					if compMap[y*imgW+x] == gb.id {
						hits++
					}
					total++
				}
			}
			if total > 0 && float64(hits)/float64(total) >= 0.34 {
				sample[ty][tx] = 1.0
			}
		}
	}

	botLeftInk := 0
	for ty := 7; ty <= 8; ty++ {
		for tx := 0; tx <= 2; tx++ {
			if sample[ty][tx] > 0 {
				botLeftInk++
			}
		}
	}

	bestRune := rune(0)
	bestScore := -1e9
	for _, tmpl := range hudTemplates {
		isNumChar := (tmpl.ch >= '0' && tmpl.ch <= '9') || tmpl.ch == '/' || tmpl.ch == '%'
		if charMode == 1 && !isNumChar {
			continue
		}
		if charMode == 2 && isNumChar {
			continue
		}

		var inter, union, tSum, sSum float64
		for ty := 0; ty < 9; ty++ {
			for tx := 0; tx < 7; tx++ {
				tVal := 0.0
				if tmpl.rows[ty][tx] == '1' {
					tVal = 1.0
					tSum += 1.0
				}
				sVal := sample[ty][tx]
				if sVal > 0 {
					sSum += 1.0
				}
				if tVal > 0 && sVal > 0 {
					inter += 1.0
				}
				if tVal > 0 || sVal > 0 {
					union += 1.0
				}
			}
		}
		iou := 0.0
		if union > 0 {
			iou = inter / union
		}
		f1 := 0.0
		if tSum+sSum > 0 {
			f1 = (2.0 * inter) / (tSum + sSum)
		}
		score := iou*0.65 + f1*0.35

		botRowInk := 0
		for tx := 0; tx < 7; tx++ {
			if sample[8][tx] > 0 {
				botRowInk++
			}
		}
		topBarInk := 0
		for ty := 0; ty <= 1; ty++ {
			rowInk := 0
			for tx := 0; tx < 7; tx++ {
				if sample[ty][tx] > 0 {
					rowInk++
				}
			}
			if rowInk > topBarInk {
				topBarInk = rowInk
			}
		}
		if tmpl.ch == '1' {
			if aspect > 0.51 {
				score -= 0.22
			}
			if aspect > 0.48 && botLeftInk >= 3 {
				score -= 0.16
			}
		}
		if tmpl.ch == '2' {
			if botRowInk >= 5 && botLeftInk >= 3 {
				score += 0.08
			}
			if botRowInk <= 3 {
				// A '2' always has a wide horizontal base; a pointed diagonal tip is '7' or '/'
				score -= 0.26
			}
		}
		if tmpl.ch == '7' && topBarInk >= 5 && botRowInk <= 3 {
			score += 0.14
		}
		if tmpl.ch == '9' && botRowInk >= 5 && botLeftInk >= 4 {
			score -= 0.16
		}
		if tmpl.ch == '0' && aspect < 0.45 {
			score -= 0.10
		}
		// Crisp '/' vs '7' separation: '/' dips well below baseline (>= 1.24x digit height) and lacks a top-left bar
		if tmpl.ch == '/' || tmpl.ch == '7' {
			topLeftInk := 0
			for ty := 0; ty <= 1; ty++ {
				for tx := 0; tx <= 2; tx++ {
					if sample[ty][tx] > 0 {
						topLeftInk++
					}
				}
			}
			isTallSlash := float64(gh) >= medianH*1.24
			if tmpl.ch == '/' {
				if isTallSlash && topLeftInk <= 1 {
					score += 0.14
				}
				if topLeftInk == 0 {
					score += 0.08
				}
			} else if tmpl.ch == '7' {
				if topLeftInk == 0 {
					score -= 0.22
				}
				if isTallSlash && topLeftInk <= 1 {
					score -= 0.18
				}
			}
		}
		// X-height vs ascender/capital height prior: short lowercase 'a'/'e'/'n' cannot be tall 'd'/'h'/'L'/'B'/'M'/'W'
		if charMode != 1 {
			hRatio := float64(gh) / math.Max(1.0, medianH)
			if (tmpl.ch == 'd' || tmpl.ch == 'h' || tmpl.ch == 'L' || tmpl.ch == 'B' || tmpl.ch == 'M' || tmpl.ch == 'W') && hRatio < 0.80 {
				score -= 0.22
			}
			if (tmpl.ch == 'a' || tmpl.ch == 'e' || tmpl.ch == 'n' || tmpl.ch == 'r') && hRatio < 0.82 {
				score += 0.08
			}
		}
		if score > bestScore {
			bestScore = score
			bestRune = tmpl.ch
		}
	}

	if bestScore < 0.34 {
		return 0, 0
	}
	return bestRune, bestScore
}

var (
	reTrailingVal = regexp.MustCompile(`[:=\-\s]+([0-9OoQqIil|!SsBbZz.,\s/%]+)$`)
	reThousands   = regexp.MustCompile(`(\d)[.,](\d{3})(?:\b|[^0-9])`)
	reRatio       = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*/\s*(\d+(?:\.\d+)?)`)
	rePercent     = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*%`)
	reSingle      = regexp.MustCompile(`(\d+(?:\.\d+)?)`)
)

func NormalizeNumericOcrToken(raw string) string {
	replacer := strings.NewReplacer(
		"O", "0", "o", "0", "Q", "0", "q", "0",
		"I", "1", "i", "1", "l", "1", "|", "1", "!", "1",
		"S", "5", "s", "5",
		"B", "8", "b", "8",
		"Z", "2", "z", "2",
	)
	out := replacer.Replace(raw)
	for i := 0; i < 3; i++ {
		next := reThousands.ReplaceAllStringFunc(out, func(m string) string {
			return m[:1] + m[2:]
		})
		if next == out {
			break
		}
		out = next
	}
	out = strings.ReplaceAll(out, ",", ".")
	// If a ratio operand still contains multiple stray dots (e.g. "2.1.76" from speckle noise),
	// strip the stray dots so integer HUD values like "2176" are never truncated to "2.1".
	if strings.Contains(out, "/") && !strings.Contains(out, "%") {
		parts := strings.Split(out, "/")
		for i, p := range parts {
			if strings.Count(p, ".") >= 2 {
				parts[i] = strings.ReplaceAll(p, ".", "")
			}
		}
		out = strings.Join(parts, "/")
	}
	return out
}

func ExtractNumericFromLine(line string, fixNoise bool) *VitalReading {
	candidate := line
	if m := reTrailingVal.FindStringSubmatch(line); len(m) == 2 {
		candidate = m[1]
	}
	cleaned := candidate
	if fixNoise {
		cleaned = NormalizeNumericOcrToken(candidate)
	}

	// Ratio line ("Current/Max"): must have EXACTLY ONE internal '/' (rejects corrupted "2.1/88//2.1181", "//7.6", "2.176/2/76")
	// and NEVER fall through to reSingle! Single stray leading/trailing '/' edge bars (e.g. "/462/462" or "10/100/") are trimmed safely.
	if strings.Contains(cleaned, "/") {
		if !strings.Contains(cleaned, "//") {
			trimmed := strings.Trim(cleaned, "/ ")
			if strings.Count(trimmed, "/") == 1 {
				if m := reRatio.FindStringSubmatch(trimmed); len(m) == 3 {
					cur, err1 := strconv.ParseFloat(m[1], 64)
					mx, err2 := strconv.ParseFloat(m[2], 64)
					if err1 == nil && err2 == nil && mx > 0 {
						pct := math.Round(math.Max(0, math.Min(100, (cur/mx)*100))*10) / 10
						return &VitalReading{Current: cur, Max: mx, HasMax: true, Percent: pct, HasPercent: true, RawLine: line}
					}
				}
			}
		}
		return nil
	}

	if m := rePercent.FindStringSubmatch(cleaned); len(m) == 2 {
		pct, err := strconv.ParseFloat(m[1], 64)
		if err == nil && pct >= 0 && pct <= 100 {
			return &VitalReading{Current: pct, Max: 100, HasMax: true, Percent: pct, HasPercent: true, RawLine: line}
		}
	}

	if m := reSingle.FindStringSubmatch(cleaned); len(m) == 2 {
		cur, err := strconv.ParseFloat(m[1], 64)
		if err == nil {
			return &VitalReading{Current: cur, HasMax: false, HasPercent: false, RawLine: line}
		}
	}
	return nil
}

func isPlausibleVital(r *VitalReading) bool {
	if r == nil {
		return false
	}
	if r.HasMax {
		return r.Max > 0 && r.Current >= 0 && r.Current <= r.Max*1.08
	}
	return r.Current >= 0
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			curr[j] = minInt(minInt(prev[j]+1, curr[j-1]+1), prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

func matchesAnyKeyword(line string, keywords []string) bool {
	low := strings.ToLower(line)
	fields := strings.Fields(low)
	var alphaParts []string
	for _, f := range fields {
		clean := strings.TrimFunc(f, func(r rune) bool { return r < 'a' || r > 'z' })
		if clean != "" {
			alphaParts = append(alphaParts, clean)
		}
	}
	labelWord := ""
	labelJoined := ""
	if len(alphaParts) > 0 {
		labelWord = alphaParts[0]
		labelJoined = strings.Join(alphaParts, "")
	}
	normReplacer := strings.NewReplacer("iwi", "m", "iw", "m", "wi", "m", "id", "m")
	normLabel := normReplacer.Replace(labelWord)
	normJoined := normReplacer.Replace(labelJoined)

	for _, kw := range keywords {
		k := strings.ToLower(strings.TrimSpace(kw))
		if k == "" {
			continue
		}
		// Short 2-3 letter keywords (HP, MP, SP, LP) must match the whole label token
		// so words like "Spirit" never falsely match "SP".
		if len(k) <= 3 {
			if normLabel == k || labelWord == k || normJoined == k {
				return true
			}
			for _, f := range alphaParts {
				if f == k {
					return true
				}
			}
			continue
		}
		if strings.Contains(low, k) || strings.Contains(normLabel, k) || strings.Contains(normJoined, k) {
			return true
		}
		if len(normLabel) >= 3 && absInt(len(normLabel)-len(k)) <= 1 {
			if editDistance(normLabel, k) <= 1 {
				return true
			}
		}
		if normJoined != normLabel && len(normJoined) >= 3 && absInt(len(normJoined)-len(k)) <= 1 {
			if editDistance(normJoined, k) <= 1 {
				return true
			}
		}
		// Sliding 1-edit window inside a slightly noisy label token (e.g. "alitesa" -> "lite" ~ "life")
		if len(k) >= 4 && len(normLabel) > len(k) && len(normLabel) <= len(k)+4 {
			rl := []rune(normLabel)
			kl := len([]rune(k))
			for start := 0; start+kl <= len(rl); start++ {
				if editDistance(string(rl[start:start+kl]), k) <= 1 {
					return true
				}
			}
		}
		// For keywords without 'i' (e.g. "mana", "leben"), strip stray 1-2px vertical 'i' speckle artifacts
		// that salt-and-pepper backgrounds can inject between letters (e.g. "mainiai" -> "mana").
		if len(k) >= 4 && !strings.ContainsRune(k, 'i') && strings.ContainsRune(normLabel, 'i') {
			stripped := strings.ReplaceAll(normLabel, "i", "")
			if stripped == k || (len(stripped) >= 4 && absInt(len(stripped)-len(k)) <= 1 && editDistance(stripped, k) <= 1) {
				return true
			}
		}
	}
	return false
}

// ParseVitalsFromLines extracts Life and Mana values regardless of line ordering.
func ParseVitalsFromLines(lines []string, rec RecognitionConfig) ParsedVitals {
	var out ParsedVitals
	for idx, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if out.Life == nil && matchesAnyKeyword(line, rec.LifeKeywords) {
			if r := ExtractNumericFromLine(line, rec.OcrNoiseCorrection); isPlausibleVital(r) {
				r.LineIndex = idx
				out.Life = r
				continue
			}
		}
		if out.Mana == nil && matchesAnyKeyword(line, rec.ManaKeywords) {
			if r := ExtractNumericFromLine(line, rec.OcrNoiseCorrection); isPlausibleVital(r) {
				r.LineIndex = idx
				out.Mana = r
				continue
			}
		}
	}
	return out
}

func runAllWeatherPasses(bgra []byte, w, h int, mode string, visit func(passIdx int, lines []RecognizedLine) bool) {
	passes := [5]func() []uint8{
		func() []uint8 { return PreprocessBoundedOutline(bgra, w, h) },
		func() []uint8 { return PreprocessPureWhiteOutlinedDigits(bgra, w, h) },
		func() []uint8 { return PreprocessDarkOutlineOnBrightBg(bgra, w, h) },
		func() []uint8 { return PreprocessPureBrightText(bgra, w, h) },
		func() []uint8 { return PreprocessBGRA(bgra, w, h, mode) },
	}
	for i, fn := range passes {
		bin := fn()
		lines := RecognizeLinesWithYFromBinary(bin, w, h)
		if visit(i, lines) {
			return
		}
	}
}

// RecognizeVitalsFromBGRA runs the 5-pass all-background ensemble for dual-line combined ROIs.
func RecognizeVitalsFromBGRA(bgra []byte, w, h int, rec RecognitionConfig) ParsedVitals {
	var res ParsedVitals
	runAllWeatherPasses(bgra, w, h, rec.PreprocessMode, func(_ int, lines []RecognizedLine) bool {
		texts := make([]string, len(lines))
		for i, l := range lines {
			texts[i] = l.Text
		}
		parsed := ParseVitalsFromLines(texts, rec)
		if res.Life == nil {
			res.Life = parsed.Life
		}
		if res.Mana == nil {
			res.Mana = parsed.Mana
		}
		return res.Life != nil && res.Mana != nil
	})
	return res
}

type scoredCandidate struct {
	reading       *VitalReading
	centerY       float64
	passIdx       int
	directKw      bool
	fusedKw       bool
	singleLine    bool
	numConfidence float64
	numMinConf    float64
}

func sameReadingValue(a, b *VitalReading) bool {
	if a == nil || b == nil || a.HasMax != b.HasMax {
		return false
	}
	if math.Abs(a.Current-b.Current) > 0.5 {
		return false
	}
	if a.HasMax && math.Abs(a.Max-b.Max) > 0.5 {
		return false
	}
	return true
}

func scoreCandidate(c *scoredCandidate, all []scoredCandidate, hasConfirmedMax bool, confirmedMax float64, hasConfirmedY bool, confirmedY float64, lastValid *VitalReading) float64 {
	score := 0.0
	if c.directKw {
		score += 55.0
	} else if c.fusedKw {
		// Same-row label+digit fusion is equally authoritative to directKw
		score += 55.0
	} else if c.singleLine {
		score += 18.0
	}

	if c.reading.HasMax {
		if c.reading.Current <= c.reading.Max {
			score += 24.0
		} else {
			score -= 10.0
		}
		if hasConfirmedMax {
			if math.Abs(c.reading.Max-confirmedMax) <= 1.0 {
				score += 48.0
			} else if c.reading.Max < confirmedMax*0.65 || c.reading.Max > confirmedMax*1.6 {
				score -= 35.0
			} else {
				score -= 14.0
			}
		}
	} else if c.reading.HasPercent {
		score += 16.0
	} else {
		score -= 20.0
	}

	if hasConfirmedY {
		dy := math.Abs(c.centerY - confirmedY)
		if dy <= 7.5 {
			score += 16.0 - dy*0.5
		} else {
			score -= 12.0
		}
	}

	// Count independent passes agreeing on the exact same Current/Max reading
	passSet := uint8(1 << uint(c.passIdx))
	agree := 1
	for i := range all {
		o := &all[i]
		bit := uint8(1 << uint(o.passIdx))
		if (passSet&bit) == 0 && sameReadingValue(c.reading, o.reading) {
			passSet |= bit
			agree++
		}
	}
	if agree >= 2 {
		score += float64(agree-1) * 26.0
	}

	score += c.numConfidence * 18.0
	score += c.numMinConf * 10.0

	// Pass 1 (PreprocessPureWhiteOutlinedDigits) is immune to gray/speckled stone halos and is our
	// cleanest numeric authority when fused with a confirmed label row or confirmed Max/Y.
	switch c.passIdx {
	case 1:
		score += 14.0
	case 0:
		score += 6.0
	case 2, 3:
		score += 3.0
	}

	// Tie-breaker favoring continuity with previous reading when two passes have nearly equal quality
	if lastValid != nil && sameReadingValue(c.reading, lastValid) {
		score += 6.0
	}

	return score
}

// RecognizeSingleVitalFromBGRA reads a dedicated Life OR Mana ROI box across all 5 all-background passes
// using per-glyph confidence, cross-pass same-row fusion, and multi-pass consensus scoring.
func RecognizeSingleVitalFromBGRA(bgra []byte, w, h int, rec RecognitionConfig, target string) *VitalReading {
	keywords := rec.LifeKeywords
	if target == "mana" {
		keywords = rec.ManaKeywords
	}

	var kwRowYs []float64
	var cands []scoredCandidate
	var bareKwFallback *VitalReading

	runAllWeatherPasses(bgra, w, h, rec.PreprocessMode, func(passIdx int, lines []RecognizedLine) bool {
		for idx, l := range lines {
			isKw := matchesAnyKeyword(l.Text, keywords)
			if isKw {
				kwRowYs = append(kwRowYs, l.CenterY)
			}
			if r := ExtractNumericFromLine(l.Text, rec.OcrNoiseCorrection); isPlausibleVital(r) {
				r.LineIndex = idx
				if r.HasMax || r.HasPercent {
					cands = append(cands, scoredCandidate{
						reading:       r,
						centerY:       l.CenterY,
						passIdx:       passIdx,
						directKw:      isKw,
						singleLine:    len(lines) == 1,
						numConfidence: l.NumConfidence,
						numMinConf:    l.NumMinConf,
					})
				} else if isKw && bareKwFallback == nil {
					bareKwFallback = r
				}
			}
		}
		// Fast-path exit after Pass 1 (~3ms) ONLY when Pass 0 and Pass 1 independently agree on
		// the exact same Current/Max value on a keyword-confirmed row (prevents single-pass digit drops!).
		if passIdx == 1 {
			for i := range cands {
				if cands[i].passIdx != 0 || !cands[i].directKw || cands[i].numMinConf < 0.50 {
					continue
				}
				if cands[i].reading.HasMax && cands[i].reading.Current > cands[i].reading.Max {
					continue
				}
				for j := range cands {
					if cands[j].passIdx == 1 && math.Abs(cands[j].centerY-cands[i].centerY) <= 7.5 &&
						sameReadingValue(cands[i].reading, cands[j].reading) && cands[j].numMinConf >= 0.50 {
						return true
					}
				}
			}
		}
		return false
	})

	// If Passes 0..4 found numeric ratios (e.g. Pass 1) but extreme bright tiles obscured the label,
	// run pure silver-label isolation (158..208) to recover the exact keyword row Y for fusion.
	if len(kwRowYs) == 0 && len(cands) > 0 {
		for _, l := range RecognizeLabelOnlyRowsWithY(PreprocessSilverOutlinedLabels(bgra, w, h), w, h) {
			if matchesAnyKeyword(l.Text, keywords) {
				kwRowYs = append(kwRowYs, l.CenterY)
			}
		}
	}

	// Mark cross-pass same-row fusion candidates (label row from one pass + crisp ratio from another pass)
	for i := range cands {
		if cands[i].directKw {
			continue
		}
		for _, ky := range kwRowYs {
			if math.Abs(cands[i].centerY-ky) <= 7.5 {
				cands[i].fusedKw = true
				break
			}
		}
	}

	// Pick highest-scoring keyword/fused/single-line candidate
	var best *scoredCandidate
	bestScore := -1e9
	for i := range cands {
		c := &cands[i]
		if !c.directKw && !c.fusedKw && !c.singleLine {
			continue
		}
		s := scoreCandidate(c, cands, false, 0, false, 0, nil)
		if best == nil || s > bestScore {
			best = c
			bestScore = s
		}
	}
	if best != nil {
		return best.reading
	}
	return bareKwFallback
}

// VitalTracker maintains zero-flapping, zero-delay continuity for a single dedicated Life or Mana ROI:
//  1. Fast-paths Pass 1 (~2-3ms) when keyword, Max, glyph confidence, and continuity are all crisp.
//  2. On ANY sudden large drop (>=25%), Max change, or noisy frame, runs the full 5-pass ensemble
//     on the EXACT SAME FRAME (~8-12ms, ZERO frame delay!) and picks the consensus winner.
//  3. Protects confirmedMax against 1-frame OCR Max glitches (e.g. "2176" -> "217"), while updating
//     real Current changes on Frame 1 (0ms delay!) and genuine Max swaps after 2 consecutive frames.
//  4. Holds the last valid reading across brief transient blinding flashes (220ms grace) so
//     the HUD never flaps "--" on 1-6 frame flashes.
type VitalTracker struct {
	target          string
	graceWindow     time.Duration
	lastValid       *VitalReading
	lastSeenAt      time.Time
	confirmedMax    float64
	hasConfirmedMax bool
	confirmedY      float64
	hasConfirmedY   bool
	inGrace         bool
	pendingMax      float64
	pendingMaxCount int
}

func NewVitalTracker(target string) *VitalTracker {
	return &VitalTracker{
		target:      target,
		graceWindow: 220 * time.Millisecond,
	}
}

func (t *VitalTracker) Reset() {
	t.lastValid = nil
	t.lastSeenAt = time.Time{}
	t.confirmedMax = 0
	t.hasConfirmedMax = false
	t.confirmedY = 0
	t.hasConfirmedY = false
	t.inGrace = false
	t.pendingMax = 0
	t.pendingMaxCount = 0
}

// NeedsRefresh returns true when the tracker is currently uninitialized or holding a grace value,
// signaling the monitor loop to bypass the static pixel-diff skip gate until lock is restored.
func (t *VitalTracker) NeedsRefresh() bool {
	return t.lastValid == nil || t.inGrace
}

func (t *VitalTracker) commit(r *VitalReading, centerY float64, hasY bool, updateMax bool, now time.Time) *VitalReading {
	cp := *r
	t.lastValid = &cp
	t.lastSeenAt = now
	t.inGrace = false
	t.pendingMax = 0
	t.pendingMaxCount = 0
	if hasY {
		t.confirmedY = centerY
		t.hasConfirmedY = true
	}
	if updateMax && r.HasMax && r.Max > 0 {
		t.confirmedMax = r.Max
		t.hasConfirmedMax = true
	}
	return &cp
}

func (t *VitalTracker) UpdateFromBGRA(bgra []byte, w, h int, rec RecognitionConfig, now time.Time) *VitalReading {
	keywords := rec.LifeKeywords
	if t.target == "mana" {
		keywords = rec.ManaKeywords
	}

	var kwRowYs []float64
	var cands []scoredCandidate
	var bareMatched *VitalReading
	var bareMatchedY float64

	runAllWeatherPasses(bgra, w, h, rec.PreprocessMode, func(passIdx int, lines []RecognizedLine) bool {
		for idx, l := range lines {
			isKw := matchesAnyKeyword(l.Text, keywords)
			if isKw {
				kwRowYs = append(kwRowYs, l.CenterY)
			}
			if r := ExtractNumericFromLine(l.Text, rec.OcrNoiseCorrection); isPlausibleVital(r) {
				r.LineIndex = idx
				if r.HasMax || r.HasPercent {
					cands = append(cands, scoredCandidate{
						reading:       r,
						centerY:       l.CenterY,
						passIdx:       passIdx,
						directKw:      isKw,
						singleLine:    len(lines) == 1,
						numConfidence: l.NumConfidence,
						numMinConf:    l.NumMinConf,
					})
				} else if isKw && bareMatched == nil {
					bareMatched = r
					bareMatchedY = l.CenterY
				}
			}
		}
		// Ultra-fast 2-pass verified short-circuit after Pass 1 (~3ms):
		// Only exit early when BOTH Pass 0 (keyword+digits) AND Pass 1 (pure white digits) independently
		// agree on the exact same Current/Max at the same row Y with high glyph confidence!
		// If they disagree even by 1 digit (e.g. snow clipped a digit in Pass 0), Passes 2..4 run on
		// this exact same frame (~9ms, ZERO frame delay) for multi-pass consensus.
		if passIdx == 1 {
			for i := range cands {
				ci := &cands[i]
				if ci.passIdx != 0 || !ci.directKw || ci.numMinConf < 0.50 {
					continue
				}
				if ci.reading.HasMax && ci.reading.Current > ci.reading.Max {
					continue
				}
				if t.hasConfirmedMax && (!ci.reading.HasMax || math.Abs(ci.reading.Max-t.confirmedMax) > 1.0) {
					continue
				}
				for j := range cands {
					cj := &cands[j]
					if cj.passIdx == 1 && math.Abs(cj.centerY-ci.centerY) <= 7.5 &&
						sameReadingValue(ci.reading, cj.reading) && cj.numMinConf >= 0.50 {
						return true
					}
				}
			}
		}
		return false
	})

	// If Passes 0..4 found numeric ratios but extreme bright tiles obscured the label,
	// recover the keyword row Y via pure silver-label isolation (158..208) for same-row fusion.
	if len(kwRowYs) == 0 && len(cands) > 0 {
		for _, l := range RecognizeLabelOnlyRowsWithY(PreprocessSilverOutlinedLabels(bgra, w, h), w, h) {
			if matchesAnyKeyword(l.Text, keywords) {
				kwRowYs = append(kwRowYs, l.CenterY)
			}
		}
	}

	// Mark cross-pass same-row fusion (e.g. "Life" row from Pass 0/3 + crisp digits from Pass 1)
	for i := range cands {
		if cands[i].directKw {
			continue
		}
		for _, ky := range kwRowYs {
			if math.Abs(cands[i].centerY-ky) <= 7.5 {
				cands[i].fusedKw = true
				break
			}
		}
	}

	// Score all eligible candidates (keyword/fused, confirmedMax match, single-line, or confirmedY row)
	var best *scoredCandidate
	bestScore := -1e9
	for i := range cands {
		c := &cands[i]
		eligible := c.directKw || c.fusedKw || c.singleLine
		if !eligible && t.hasConfirmedMax && c.reading.HasMax && math.Abs(c.reading.Max-t.confirmedMax) <= 1.0 {
			eligible = true
		}
		if !eligible && t.hasConfirmedY && math.Abs(c.centerY-t.confirmedY) <= 8.5 {
			if !t.hasConfirmedMax || (c.reading.HasMax && c.reading.Max >= t.confirmedMax*0.5 && c.reading.Max <= t.confirmedMax*2.0) {
				eligible = true
			}
		}
		if !eligible {
			continue
		}
		s := scoreCandidate(c, cands, t.hasConfirmedMax, t.confirmedMax, t.hasConfirmedY, t.confirmedY, t.lastValid)
		if best == nil || s > bestScore {
			best = c
			bestScore = s
		}
	}

	if best != nil {
		// Guard confirmedMax against 1-frame OCR Max glitches (e.g. "2176" -> "217" or Shield "311"):
		// Real Current drops with Max == confirmedMax commit INSTANTLY (0ms delay)!
		// Genuine Max HP/Mana changes (gear/aura swap) commit after 2 consecutive agreeing frames (~32ms)
		// OR immediately if >= 2 independent passes agree on the new Max on a keyword-matched row.
		if t.hasConfirmedMax && best.reading.HasMax && math.Abs(best.reading.Max-t.confirmedMax) > 1.0 {
			// Count how many independent passes saw this exact new Max on a keyword/fused row
			passSet := uint8(0)
			maxAgree := 0
			for i := range cands {
				o := &cands[i]
				if (o.directKw || o.fusedKw) && o.reading.HasMax && math.Abs(o.reading.Max-best.reading.Max) <= 1.0 {
					bit := uint8(1 << uint(o.passIdx))
					if (passSet & bit) == 0 {
						passSet |= bit
						maxAgree++
					}
				}
			}
			if maxAgree >= 2 && (best.directKw || best.fusedKw) {
				return t.commit(best.reading, best.centerY, true, true, now)
			}
			if math.Abs(best.reading.Max-t.pendingMax) <= 1.0 {
				t.pendingMaxCount++
			} else {
				t.pendingMax = best.reading.Max
				t.pendingMaxCount = 1
			}
			if t.pendingMaxCount >= 2 {
				return t.commit(best.reading, best.centerY, true, true, now)
			}
			// Hold previous valid reading for this single glitch frame instead of flapping!
			if t.lastValid != nil && now.Sub(t.lastSeenAt) <= t.graceWindow {
				t.inGrace = true
				cp := *t.lastValid
				return &cp
			}
		}

		updateMax := (best.directKw || best.fusedKw || !t.hasConfirmedMax) && best.reading.HasMax
		return t.commit(best.reading, best.centerY, true, updateMax, now)
	}

	if bareMatched != nil && !t.hasConfirmedMax {
		return t.commit(bareMatched, bareMatchedY, true, false, now)
	}

	// Brief transient grace period (prevents "--" flapping during 1-6 frame blinding flashes)
	if t.lastValid != nil && now.Sub(t.lastSeenAt) <= t.graceWindow {
		t.inGrace = true
		cp := *t.lastValid
		return &cp
	}

	t.inGrace = false
	t.lastValid = nil
	return nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
