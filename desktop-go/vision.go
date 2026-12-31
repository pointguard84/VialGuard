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
	Text    string
	CenterY float64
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
		if y <= 45.0 {
			darkTight[idx] = 1
		}
	}

	localMax3 := buildLocalMax3(luma, w, h)
	intBarrier := buildIntIntegral(darkBarrier, w, h)
	intWall := buildIntIntegral(darkWall, w, h)
	intTight := buildIntIntegral(darkTight, w, h)
	// Watertight bright-background flood: only flows over genuinely bright background (>= 182),
	// stopping dead at any dark outline OR anti-aliased edge drop >= 24.
	outsideBright := floodOutsideBright(darkBarrier, intBarrier, luma, localMax3, w, h, 185.0, 168.0, 24.0)
	brightBgCount := 0
	for _, v := range outsideBright {
		if v != 0 {
			brightBgCount++
		}
	}
	hasBrightBg := brightBgCount > (w*h)/8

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

			// Bright white digit interior (e.g. 2.181/2.181, 462/462)
			if l >= 205.0 && s <= 0.22 && boxSumInt(intWall, w, h, x, y, 2) >= 1 {
				out[idx] = 1
				seedQueue = append(seedQueue, idx)
				continue
			}

			// Silver/light-gray outlined label interior (e.g. Life, Mana, Shield, Ward, Spirit)
			if l >= 164.0 && s <= 0.16 && boxSumInt(intTight, w, h, x, y, 2) >= 3 {
				hasL := (x >= 1 && darkTight[idx-1] == 1) || (x >= 2 && darkTight[idx-2] == 1)
				hasR := (x+1 < w && darkTight[idx+1] == 1) || (x+2 < w && darkTight[idx+2] == 1)
				hasU := (y >= 1 && darkTight[idx-w] == 1) || (y >= 2 && darkTight[idx-2*w] == 1)
				hasD := (y+1 < h && darkTight[idx+w] == 1) || (y+2 < h && darkTight[idx+2*w] == 1)
				if (hasL && hasR) || (hasU && hasD) || (boxSumInt(intTight, w, h, x, y, 2) >= 5) {
					out[idx] = 1
					continue
				}
			}

			// Faint-outlined silver label on bright background (darkBarrier <= 115, strictly silver luma 162..198)
			if hasBrightBg && l >= 162.0 && l <= 198.0 && s <= 0.14 && boxSumInt(intBarrier, w, h, x, y, 2) >= 3 && isBoundedBetweenWalls(darkBarrier, outsideBright, w, h, x, y, 5) {
				out[idx] = 1
			}
		}
	}

	// Safe interior hysteresis growth strictly inside non-outside, non-wall bright strokes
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
				if luma[nIdx] >= 182.0 && sat[nIdx] <= 0.22 && boxSumInt(intWall, w, h, nx, ny, 2) >= 2 {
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
	for idx := 0; idx < w*h; idx++ {
		off := idx * 4
		b := float64(bgra[off])
		g := float64(bgra[off+1])
		r := float64(bgra[off+2])
		luma[idx] = 0.2126*r + 0.7152*g + 0.0722*b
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
	outsideBright := floodOutsideBright(darkEdge, intEdge, luma, localMax3, w, h, 185.0, 175.0, 20.0)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if outsideBright[idx] != 0 || darkEdge[idx] != 0 || luma[idx] < 135.0 {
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
			if out[idx] != 0 || outsideBright[idx] != 0 || darkEdge[idx] != 0 || luma[idx] < 120.0 {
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
			if (s <= 0.34 && l >= 152.0 && l >= localMean+24.0) || (s <= 0.24 && l >= 212.0 && localMean <= 185.0) {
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
		if c.height() >= 7 && c.area >= 14 {
			realGlyphs = append(realGlyphs, c)
		} else if c.height() >= 8 && c.width() >= 2 && c.area >= 12 {
			realGlyphs = append(realGlyphs, c)
		} else if c.area >= 4 && c.width() <= 6 && c.height() <= 6 {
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

	// Merge i-dots sitting directly above a narrow vertical stem, and keep non-overlapping baseline dots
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
				if dot.y0 >= g.y0+g.height()/2 && dot.y1 <= g.y1+3 {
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

func classifyWord(compMap []int, w int, word []glyphBox, medianH float64, charMode int) string {
	var sb strings.Builder
	for _, gb := range word {
		ch := classifyGlyphBox(compMap, w, gb, medianH, charMode)
		if ch != 0 {
			sb.WriteRune(ch)
		}
	}
	return sb.String()
}

// RecognizeLinesWithYFromBinary clusters connected components into horizontal text rows
// (independent of vertical line order) and returns each recognized line together with its vertical center.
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
				valueTok := classifyWord(compMap, w, rightBoxes, medianH, 1)
				if labelTok != "" && valueTok != "" {
					lines = append(lines, RecognizedLine{
						Text:    labelTok + " " + valueTok,
						CenterY: row.centerY,
					})
					continue
				}
			}
		}

		// Fallback for single-column rows (e.g. occluded label leaving only "2.181/2.181", or tight crop):
		numTok := classifyWord(compMap, w, row.boxes, medianH, 1)
		normNum := NormalizeNumericOcrToken(numTok)
		if reRatio.MatchString(normNum) || rePercent.MatchString(normNum) {
			lines = append(lines, RecognizedLine{Text: numTok, CenterY: row.centerY})
			continue
		}
		mixTok := classifyWord(compMap, w, row.boxes, medianH, 0)
		if mixTok != "" {
			lines = append(lines, RecognizedLine{Text: mixTok, CenterY: row.centerY})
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
	gw := gb.width()
	gh := gb.height()
	if gw <= 0 || gh <= 0 {
		return 0
	}

	// Small punctuation dot (thousands separator or decimal)
	if float64(gh) <= medianH*0.42 && float64(gw) <= medianH*0.42 {
		if charMode == 2 {
			return 0
		}
		return '.'
	}

	// In numeric value zone, real digits & '/' are always full height (>= 0.72 * medianH).
	if charMode == 1 && float64(gh) < medianH*0.72 {
		return 0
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
				return '/'
			}
			if charMode == 1 {
				return '1'
			}
		}
		return 'i'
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
		if tmpl.ch == '1' {
			if aspect > 0.51 {
				score -= 0.22
			}
			if aspect > 0.48 && botLeftInk >= 3 {
				score -= 0.16
			}
		}
		if tmpl.ch == '2' && botRowInk >= 5 && botLeftInk >= 3 {
			score += 0.08
		}
		if tmpl.ch == '9' && botRowInk >= 5 && botLeftInk >= 4 {
			score -= 0.16
		}
		if tmpl.ch == '0' && aspect < 0.45 {
			score -= 0.10
		}
		// Crisp '/' vs '7' separation: '/' dips below baseline (taller than digits) and lacks a top-left bar
		if tmpl.ch == '/' || tmpl.ch == '7' {
			topLeftInk := 0
			for ty := 0; ty <= 1; ty++ {
				for tx := 0; tx <= 2; tx++ {
					if sample[ty][tx] > 0 {
						topLeftInk++
					}
				}
			}
			isTallSlash := float64(gh) >= medianH*1.12
			if tmpl.ch == '/' {
				if isTallSlash {
					score += 0.14
				}
				if topLeftInk == 0 {
					score += 0.08
				}
			} else if tmpl.ch == '7' {
				if topLeftInk == 0 {
					score -= 0.22
				}
				if isTallSlash {
					score -= 0.18
				}
			}
		}
		// X-height vs ascender height prior: short lowercase 'a'/'e'/'n' cannot be tall ascender 'd'/'h'/'L'
		if charMode != 1 {
			hRatio := float64(gh) / math.Max(1.0, medianH)
			if (tmpl.ch == 'd' || tmpl.ch == 'h' || tmpl.ch == 'L' || tmpl.ch == 'B') && hRatio < 0.80 {
				score -= 0.18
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
		return 0
	}
	return bestRune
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
	return strings.ReplaceAll(out, ",", ".")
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

	if m := reRatio.FindStringSubmatch(cleaned); len(m) == 3 {
		cur, err1 := strconv.ParseFloat(m[1], 64)
		mx, err2 := strconv.ParseFloat(m[2], 64)
		if err1 == nil && err2 == nil && mx > 0 {
			pct := math.Round(math.Max(0, math.Min(100, (cur/mx)*100))*10) / 10
			return &VitalReading{Current: cur, Max: mx, HasMax: true, Percent: pct, HasPercent: true, RawLine: line}
		}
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
	normReplacer := strings.NewReplacer("iw", "m", "wi", "m", "id", "m")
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
	passes := [4]func() []uint8{
		func() []uint8 { return PreprocessBoundedOutline(bgra, w, h) },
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

// RecognizeVitalsFromBGRA runs the 4-pass all-background ensemble for dual-line combined ROIs.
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

// RecognizeSingleVitalFromBGRA reads a dedicated Life OR Mana ROI box across all 4 all-background passes,
// including cross-pass same-row fusion (e.g. Pass 2 reads label on Row Y while Pass 1 reads exact numbers on Row Y).
func RecognizeSingleVitalFromBGRA(bgra []byte, w, h int, rec RecognitionConfig, target string) *VitalReading {
	keywords := rec.LifeKeywords
	if target == "mana" {
		keywords = rec.ManaKeywords
	}

	type ratioHit struct {
		reading *VitalReading
		centerY float64
		passIdx int
	}

	var singleLineFallback *VitalReading
	var bareKeywordFallback *VitalReading
	var found *VitalReading
	var kwRowYs []float64
	var allRatios []ratioHit

	runAllWeatherPasses(bgra, w, h, rec.PreprocessMode, func(passIdx int, lines []RecognizedLine) bool {
		for idx, l := range lines {
			isKw := matchesAnyKeyword(l.Text, keywords)
			if isKw {
				kwRowYs = append(kwRowYs, l.CenterY)
			}
			if r := ExtractNumericFromLine(l.Text, rec.OcrNoiseCorrection); isPlausibleVital(r) {
				r.LineIndex = idx
				if isKw {
					if r.HasMax || r.HasPercent {
						if !r.HasMax || r.Current <= r.Max {
							found = r
							return true
						}
						if bareKeywordFallback == nil {
							bareKeywordFallback = r
						}
					} else if bareKeywordFallback == nil {
						bareKeywordFallback = r
					}
				}
				if r.HasMax || r.HasPercent {
					allRatios = append(allRatios, ratioHit{reading: r, centerY: l.CenterY, passIdx: passIdx})
				}
				if singleLineFallback == nil && len(lines) == 1 && (r.HasMax || r.HasPercent) {
					singleLineFallback = r
				}
			}
		}
		return false
	})

	if found != nil {
		return found
	}

	// Cross-pass row fusion: if one pass recognized the keyword on Row Y and another pass read
	// a crisp ratio/percent on the EXACT same Row Y (|dy| <= 7px), fuse them!
	if len(kwRowYs) > 0 && len(allRatios) > 0 {
		var best *ratioHit
		bestDist := 7.5
		for _, ky := range kwRowYs {
			for i := range allRatios {
				cand := &allRatios[i]
				d := math.Abs(cand.centerY - ky)
				if d <= bestDist && (best == nil || cand.passIdx < best.passIdx || (cand.passIdx == best.passIdx && d < bestDist)) {
					best = cand
					bestDist = d
				}
			}
		}
		if best != nil {
			return best.reading
		}
	}

	if bareKeywordFallback != nil {
		return bareKeywordFallback
	}
	return singleLineFallback
}

// VitalTracker maintains flicker-free, rock-solid continuity for a single dedicated Life or Mana ROI:
//  1. Runs the 4-pass all-background ensemble (short-circuiting on Pass 1 for ~3ms normal latency).
//  2. Always prefers an explicit keyword match first (tracking row reorderings automatically),
//     plus cross-pass same-row label+value fusion for mixed/faint-outline backgrounds.
//  3. When a particle/flash temporarily obscures the dimmer label ("Life"/"Mana"), locks onto the
//     crisp numeric value via confirmed Max value (/2181, /462) and row Y-coordinate!
//  4. Holds the last valid reading across brief transient full-screen flashes (450ms grace) so
//     the HUD NEVER flickers "--", while updating instantaneously on any real value change.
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
}

func NewVitalTracker(target string) *VitalTracker {
	return &VitalTracker{
		target:      target,
		graceWindow: 450 * time.Millisecond,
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

	type numericCand struct {
		reading *VitalReading
		centerY float64
		passIdx int
	}

	var matched *VitalReading
	var matchedY float64
	var bareMatched *VitalReading
	var bareMatchedY float64
	var singleLineCand *numericCand
	var kwRowYs []float64
	var ratioCands []numericCand

	runAllWeatherPasses(bgra, w, h, rec.PreprocessMode, func(passIdx int, lines []RecognizedLine) bool {
		// Priority 1: explicit keyword match with full ratio/percent (follows dynamic row shifts immediately!)
		for idx, l := range lines {
			isKw := matchesAnyKeyword(l.Text, keywords)
			if isKw {
				kwRowYs = append(kwRowYs, l.CenterY)
			}
			if r := ExtractNumericFromLine(l.Text, rec.OcrNoiseCorrection); isPlausibleVital(r) {
				r.LineIndex = idx
				if isKw {
					if r.HasMax || r.HasPercent {
						if !r.HasMax || r.Current <= r.Max {
							matched = r
							matchedY = l.CenterY
							return true
						}
						if bareMatched == nil {
							bareMatched = r
							bareMatchedY = l.CenterY
						}
					} else if bareMatched == nil {
						bareMatched = r
						bareMatchedY = l.CenterY
					}
				}
				if r.HasMax {
					ratioCands = append(ratioCands, numericCand{
						reading: r,
						centerY: l.CenterY,
						passIdx: passIdx,
					})
				}
				if singleLineCand == nil && len(lines) == 1 && (r.HasMax || r.HasPercent) {
					singleLineCand = &numericCand{
						reading: r,
						centerY: l.CenterY,
						passIdx: passIdx,
					}
				}
			}
		}
		return false
	})

	if matched != nil {
		return t.commit(matched, matchedY, true, true, now)
	}

	// Priority 1b: cross-pass same-row fusion (keyword row from one pass + crisp ratio from another pass)
	if len(kwRowYs) > 0 && len(ratioCands) > 0 {
		var best *numericCand
		bestDist := 7.5
		for _, ky := range kwRowYs {
			for i := range ratioCands {
				c := &ratioCands[i]
				d := math.Abs(c.centerY - ky)
				if d <= bestDist && (best == nil || c.passIdx < best.passIdx || (c.passIdx == best.passIdx && d < bestDist)) {
					best = c
					bestDist = d
				}
			}
		}
		if best != nil {
			return t.commit(best.reading, best.centerY, true, true, now)
		}
	}

	// Priority 2: exact confirmed Max match (e.g. "/2181" or "/462") when label is occluded
	if t.hasConfirmedMax && len(ratioCands) > 0 {
		var best *numericCand
		bestDist := math.MaxFloat64
		for i := range ratioCands {
			c := &ratioCands[i]
			if math.Abs(c.reading.Max-t.confirmedMax) <= 1.0 {
				dist := 0.0
				if t.hasConfirmedY {
					dist = math.Abs(c.centerY - t.confirmedY)
				}
				if best == nil || dist < bestDist || (dist == bestDist && c.passIdx < best.passIdx) {
					best = c
					bestDist = dist
				}
			}
		}
		if best != nil {
			return t.commit(best.reading, best.centerY, true, false, now)
		}
	}

	// Priority 3: tight single-line crop (no label present in ROI)
	if singleLineCand != nil {
		return t.commit(singleLineCand.reading, singleLineCand.centerY, true, !t.hasConfirmedMax, now)
	}

	// Priority 4: confirmed Y-row continuity if Max changed on the exact frame label was occluded
	if t.hasConfirmedY && len(ratioCands) > 0 {
		var best *numericCand
		bestDist := 9.0
		for i := range ratioCands {
			c := &ratioCands[i]
			dist := math.Abs(c.centerY - t.confirmedY)
			if dist <= bestDist {
				if t.hasConfirmedMax && (c.reading.Max < t.confirmedMax*0.5 || c.reading.Max > t.confirmedMax*2.0) {
					continue
				}
				best = c
				bestDist = dist
			}
		}
		if best != nil {
			return t.commit(best.reading, best.centerY, true, false, now)
		}
	}

	if bareMatched != nil && !t.hasConfirmedMax {
		return t.commit(bareMatched, bareMatchedY, true, false, now)
	}

	// Priority 5: brief transient grace period (prevents "--" flicker during 1-4 frame flashes)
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
