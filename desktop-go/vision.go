package main

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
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

// PreprocessOutlinedText isolates white/silver HUD glyphs that have a 1-2px dark outline
// on ANY background — including bright speckled stone, snow, lava, or dark dungeons.
func PreprocessOutlinedText(bgra []byte, w, h int) []uint8 {
	out := make([]uint8, w*h)
	if w <= 0 || h <= 0 || len(bgra) < w*h*4 {
		return out
	}

	luma := make([]float64, w*h)
	sat := make([]float64, w*h)
	dark70 := make([]int, w*h)
	dark45 := make([]int, w*h)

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
		if y <= 70.0 {
			dark70[idx] = 1
		}
		if y <= 45.0 {
			dark45[idx] = 1
		}
	}

	// Build 2D integral images for O(1) 5x5 dark-outline checks
	stride := w + 1
	int70 := make([]int, stride*(h+1))
	int45 := make([]int, stride*(h+1))
	for y := 0; y < h; y++ {
		s70, s45 := 0, 0
		for x := 0; x < w; x++ {
			s70 += dark70[y*w+x]
			s45 += dark45[y*w+x]
			int70[(y+1)*stride+(x+1)] = int70[y*stride+(x+1)] + s70
			int45[(y+1)*stride+(x+1)] = int45[y*stride+(x+1)] + s45
		}
	}
	boxSum := func(ii []int, x, y, r int) int {
		x0, y0 := maxInt(0, x-r), maxInt(0, y-r)
		x1, y1 := minInt(w-1, x+r), minInt(h-1, y+r)
		return ii[(y1+1)*stride+(x1+1)] - ii[y0*stride+(x1+1)] - ii[(y1+1)*stride+x0] + ii[y0*stride+x0]
	}

	// Pass 1: High-confidence pure-white digit/value seeds + crisp black-outlined silver label cores
	whiteQueue := make([]int, 0, 1024)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			l := luma[idx]
			s := sat[idx]
			if s > 0.22 {
				continue
			}

			// Pure bright white glyph interior (numbers like 2.181/2.181, 462/462)
			if l >= 210.0 && boxSum(int70, x, y, 2) >= 1 {
				out[idx] = 1
				whiteQueue = append(whiteQueue, idx)
				continue
			}

			// Silver/light-gray outlined label interior (Life, Mana, Shield, Ward, Spirit)
			// Requires tight dark black outline (<=45) within 2px on both sides (left+right or top+bottom)
			if l >= 166.0 && s <= 0.16 && boxSum(int45, x, y, 2) >= 3 {
				hasL := (x >= 1 && dark45[idx-1] == 1) || (x >= 2 && dark45[idx-2] == 1)
				hasR := (x+1 < w && dark45[idx+1] == 1) || (x+2 < w && dark45[idx+2] == 1)
				hasU := (y >= 1 && dark45[idx-w] == 1) || (y >= 2 && dark45[idx-2*w] == 1)
				hasD := (y+1 < h && dark45[idx+w] == 1) || (y+2 < h && dark45[idx+2*w] == 1)
				if (hasL && hasR) || (hasU && hasD) || (boxSum(int45, x, y, 2) >= 5) {
					out[idx] = 1
				}
			}
		}
	}

	// Pass 2a: Hysteresis growth from pure-white digit seeds across 1px anti-aliased strokes
	for head := 0; head < len(whiteQueue); head++ {
		cur := whiteQueue[head]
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
				if out[nIdx] != 0 {
					continue
				}
				if luma[nIdx] >= 184.0 && sat[nIdx] <= 0.20 && boxSum(int70, nx, ny, 2) >= 2 {
					out[nIdx] = 1
					whiteQueue = append(whiteQueue, nIdx)
				}
			}
		}
	}

	// Pass 2b: Outline-safe 1px gap closing strictly inside glyph strokes (never crosses dark outline <= 55)
	closed := make([]uint8, w*h)
	copy(closed, out)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			idx := y*w + x
			if out[idx] != 0 || luma[idx] < 142.0 || sat[idx] > 0.20 {
				continue
			}
			if (out[idx-1] == 1 && out[idx+1] == 1) || (out[idx-w] == 1 && out[idx+w] == 1) {
				closed[idx] = 1
			}
		}
	}

	return closed
}

// PreprocessBGRA produces a binary foreground mask (1 = glyph ink, 0 = background)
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
	x0, y0, x1, y1 int
	area           int
}

func (g glyphBox) width() int  { return g.x1 - g.x0 + 1 }
func (g glyphBox) height() int { return g.y1 - g.y0 + 1 }
func (g glyphBox) cy() float64 { return float64(g.y0+g.y1) / 2.0 }

// extractComponents finds 8-connected foreground components and merges split i-dots or splits wide touched pairs.
func extractComponents(bin []uint8, w, h int) []glyphBox {
	visited := make([]uint8, w*h)
	queue := make([]int, 0, 256)
	var comps []glyphBox

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if bin[idx] == 0 || visited[idx] != 0 {
				continue
			}
			visited[idx] = 1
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
						if bin[nIdx] > 0 && visited[nIdx] == 0 {
							visited[nIdx] = 1
							queue = append(queue, nIdx)
						}
					}
				}
			}

			bw := maxX - minX + 1
			bh := maxY - minY + 1
			// Keep real glyphs AND small punctuation dots (e.g., thousands separator "." or "i" dot)
			if area >= 3 && bh <= h-2 && bw <= w/2 {
				comps = append(comps, glyphBox{x0: minX, y0: minY, x1: maxX, y1: maxY, area: area})
			}
		}
	}

	// Filter out tiny isolated stone-speckle noise & micro-slivers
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

	// Merge i-dots sitting directly above a narrow vertical stem, and keep non-overlapping baseline dots
	for _, dot := range smallDots {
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
				merged = true
				break
			}
		}
		if !merged {
			// Must sit strictly BETWEEN two real glyphs (not overlapping any glyph's X span)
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
				realGlyphs = append(realGlyphs, dot)
			}
		}
	}

	return realGlyphs
}

// splitTouchedGlyph recursively splits overly wide merged glyphs (e.g. "28" touching by 1px) at their vertical valley.
func splitTouchedGlyph(bin []uint8, imgW int, g glyphBox, medianH float64) []glyphBox {
	if float64(g.width()) <= float64(g.height())*1.25 || g.width() < 14 {
		return []glyphBox{g}
	}
	// Search middle 50% of width for minimum column ink count
	startX := g.x0 + g.width()/4
	endX := g.x1 - g.width()/4
	bestX := -1
	bestInk := 1 << 30
	for x := startX; x <= endX; x++ {
		ink := 0
		for y := g.y0; y <= g.y1; y++ {
			if bin[y*imgW+x] > 0 {
				ink++
			}
		}
		if ink < bestInk {
			bestInk = ink
			bestX = x
		}
	}
	if bestX <= g.x0+2 || bestX >= g.x1-2 || float64(bestInk) > float64(g.height())*0.35 {
		return []glyphBox{g}
	}
	left := trimBox(bin, imgW, g.x0, g.y0, bestX-1, g.y1)
	right := trimBox(bin, imgW, bestX+1, g.y0, g.x1, g.y1)
	var res []glyphBox
	if left.area >= 4 {
		res = append(res, splitTouchedGlyph(bin, imgW, left, medianH)...)
	}
	if right.area >= 4 {
		res = append(res, splitTouchedGlyph(bin, imgW, right, medianH)...)
	}
	if len(res) == 0 {
		return []glyphBox{g}
	}
	return res
}

func trimBox(bin []uint8, imgW, x0, y0, x1, y1 int) glyphBox {
	minX, maxX, minY, maxY := x1, x0, y1, y0
	area := 0
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if bin[y*imgW+x] > 0 {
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
	return glyphBox{x0: minX, y0: minY, x1: maxX, y1: maxY, area: area}
}

// RecognizeLinesFromBinary clusters connected components into horizontal text rows
// (independent of vertical line order) and classifies each glyph.
func RecognizeLinesFromBinary(bin []uint8, w, h int) []string {
	if w <= 0 || h <= 0 || len(bin) < w*h {
		return nil
	}

	rawComps := extractComponents(bin, w, h)
	if len(rawComps) == 0 {
		return nil
	}

	// Estimate median character height for robust row grouping and wide-glyph splitting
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
		comps = append(comps, splitTouchedGlyph(bin, w, c, medianH)...)
	}

	// Sort by vertical center and cluster into text rows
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

	var lines []string
	for _, row := range rows {
		if len(row.boxes) < 2 {
			continue
		}
		sort.Slice(row.boxes, func(i, j int) bool {
			return row.boxes[i].x0 < row.boxes[j].x0
		})

		spaceThreshold := math.Max(4.0, medianH*0.48)
		var words [][]glyphBox
		curWord := []glyphBox{row.boxes[0]}
		for i := 1; i < len(row.boxes); i++ {
			gap := float64(row.boxes[i].x0 - row.boxes[i-1].x1)
			if gap >= spaceThreshold {
				words = append(words, curWord)
				curWord = []glyphBox{row.boxes[i]}
			} else {
				curWord = append(curWord, row.boxes[i])
			}
		}
		words = append(words, curWord)

		var lineParts []string
		for wi, word := range words {
			charMode := 0
			if len(words) >= 2 {
				if wi == len(words)-1 {
					charMode = 1 // numeric value zone
				} else {
					charMode = 2 // label text zone (letters only)
				}
			}
			var sb strings.Builder
			for _, gb := range word {
				ch := classifyGlyphBox(bin, w, gb, medianH, charMode)
				if ch != 0 {
					sb.WriteRune(ch)
				}
			}
			tok := sb.String()
			if tok != "" {
				lineParts = append(lineParts, tok)
			}
		}
		if len(lineParts) > 0 {
			lines = append(lines, strings.Join(lineParts, " "))
		}
	}

	return lines
}

func classifyGlyphBox(bin []uint8, imgW int, gb glyphBox, medianH float64, charMode int) rune {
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

	aspect := float64(gw) / float64(gh)
	if aspect < 0.32 {
		if charMode == 1 {
			topRight, botLeft := 0, 0
			midY := (gb.y0 + gb.y1) / 2
			midX := (gb.x0 + gb.x1) / 2
			for y := gb.y0; y <= midY; y++ {
				for x := midX; x <= gb.x1; x++ {
					if bin[y*imgW+x] > 0 {
						topRight++
					}
				}
			}
			for y := midY; y <= gb.y1; y++ {
				for x := gb.x0; x <= midX; x++ {
					if bin[y*imgW+x] > 0 {
						botLeft++
					}
				}
			}
			if gw >= 4 && topRight > 0 && botLeft > 0 && topRight+botLeft > gb.area*7/10 {
				return '/'
			}
			return '1'
		}
		return 'i'
	}

	// Resample glyph box to 7x9 grid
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
					if bin[y*imgW+x] > 0 {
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

	// Measure bottom-left ink density (rows 7..8, cols 0..2) to reliably separate '2'/'3' from '1'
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

		// Aspect-ratio & shape priors for crisp digit separation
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
	reTrailingVal = regexp.MustCompile(`[:=\-\s]+([0-9OoQqIl|!SsBbZz.,\s/%]+)$`)
	reThousands   = regexp.MustCompile(`(\d)[.,](\d{3})(?:\b|[^0-9])`)
	reRatio       = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*/\s*(\d+(?:\.\d+)?)`)
	rePercent     = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*%`)
	reSingle      = regexp.MustCompile(`(\d+(?:\.\d+)?)`)
)

func NormalizeNumericOcrToken(raw string) string {
	replacer := strings.NewReplacer(
		"O", "0", "o", "0", "Q", "0", "q", "0",
		"I", "1", "l", "1", "|", "1", "!", "1",
		"S", "5", "s", "5",
		"B", "8", "b", "8",
		"Z", "2", "z", "2",
	)
	out := replacer.Replace(raw)
	// Strip German/US thousands separators like 2.181 or 12,450 (while keeping decimals like 38.5%)
	for i := 0; i < 3; i++ {
		next := reThousands.ReplaceAllStringFunc(out, func(m string) string {
			// m looks like "2.181/" or "2.181" -> strip the separator at index 1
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
	labelWord := ""
	if len(fields) > 0 {
		labelWord = strings.TrimFunc(fields[0], func(r rune) bool {
			return r < 'a' || r > 'z'
		})
	}
	// Normalize common outlined serif M-splits ("iw"/"wi"/"in" -> "m")
	normLabel := strings.NewReplacer("iw", "m", "wi", "m").Replace(labelWord)

	for _, kw := range keywords {
		k := strings.ToLower(strings.TrimSpace(kw))
		if k == "" {
			continue
		}
		// Short 2-3 letter keywords (HP, MP, SP, LP) must match the whole label token
		// so words like "Spirit" never falsely match "SP".
		if len(k) <= 3 {
			if normLabel == k || labelWord == k {
				return true
			}
			for _, f := range fields {
				cleanF := strings.TrimFunc(f, func(r rune) bool { return r < 'a' || r > 'z' })
				if cleanF == k {
					return true
				}
			}
			continue
		}
		if strings.Contains(low, k) || strings.Contains(normLabel, k) {
			return true
		}
		if len(normLabel) >= 3 && absInt(len(normLabel)-len(k)) <= 1 {
			if editDistance(normLabel, k) <= 1 {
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
			if r := ExtractNumericFromLine(line, rec.OcrNoiseCorrection); r != nil {
				r.LineIndex = idx
				out.Life = r
				continue
			}
		}
		if out.Mana == nil && matchesAnyKeyword(line, rec.ManaKeywords) {
			if r := ExtractNumericFromLine(line, rec.OcrNoiseCorrection); r != nil {
				r.LineIndex = idx
				out.Mana = r
				continue
			}
		}
	}
	return out
}

// RecognizeVitalsFromBGRA runs Pass A (outlined HUD text — works on speckled stone, lava, snow, dark)
// and falls back to Pass B (integral-image adaptive local contrast for flat non-outlined text).
func RecognizeVitalsFromBGRA(bgra []byte, w, h int, rec RecognitionConfig) ParsedVitals {
	outlinedBin := PreprocessOutlinedText(bgra, w, h)
	outlinedLines := RecognizeLinesFromBinary(outlinedBin, w, h)
	res := ParseVitalsFromLines(outlinedLines, rec)
	if res.Life != nil && res.Mana != nil {
		return res
	}

	adaptiveBin := PreprocessBGRA(bgra, w, h, rec.PreprocessMode)
	adaptiveLines := RecognizeLinesFromBinary(adaptiveBin, w, h)
	fallback := ParseVitalsFromLines(adaptiveLines, rec)
	if res.Life == nil {
		res.Life = fallback.Life
	}
	if res.Mana == nil {
		res.Mana = fallback.Mana
	}
	return res
}

// RecognizeSingleVitalFromBGRA reads a dedicated Life OR Mana ROI box.
// If the ROI contains multiple lines (like Life + Shield + Ward), it finds the matching keyword line;
// if the user crops strictly around the number itself (no label), it gracefully falls back to the first valid ratio/percent!
func RecognizeSingleVitalFromBGRA(bgra []byte, w, h int, rec RecognitionConfig, target string) *VitalReading {
	tryBin := func(bin []uint8) *VitalReading {
		lines := RecognizeLinesFromBinary(bin, w, h)
		parsed := ParseVitalsFromLines(lines, rec)
		if target == "life" && parsed.Life != nil {
			return parsed.Life
		}
		if target == "mana" && parsed.Mana != nil {
			return parsed.Mana
		}
		// Fallback ONLY if the ROI has a single line (user cropped just the number "2.181/2.181")
		if len(lines) == 1 {
			return ExtractNumericFromLine(lines[0], rec.OcrNoiseCorrection)
		}
		return nil
	}

	if r := tryBin(PreprocessOutlinedText(bgra, w, h)); r != nil {
		return r
	}
	return tryBin(PreprocessBGRA(bgra, w, h, rec.PreprocessMode))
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
