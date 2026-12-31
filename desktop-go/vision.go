package main

import (
	"math"
	"regexp"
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

	// Build integral image (w+1) x (h+1) for O(1) local box mean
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
			default: // adaptive-contrast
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

// 5x7 normalized bitmap templates for crisp game HUD glyphs (0-9, /, %, :, ., and key letters)
var glyphTemplates = map[rune][7]string{
	'0': {
		"01110",
		"10001",
		"10011",
		"10101",
		"11001",
		"10001",
		"01110",
	},
	'1': {
		"00100",
		"01100",
		"00100",
		"00100",
		"00100",
		"00100",
		"01110",
	},
	'2': {
		"01110",
		"10001",
		"00001",
		"00110",
		"01000",
		"10000",
		"11111",
	},
	'3': {
		"11110",
		"00001",
		"00001",
		"01110",
		"00001",
		"00001",
		"11110",
	},
	'4': {
		"00010",
		"00110",
		"01010",
		"10010",
		"11111",
		"00010",
		"00010",
	},
	'5': {
		"11111",
		"10000",
		"11110",
		"00001",
		"00001",
		"10001",
		"01110",
	},
	'6': {
		"01110",
		"10000",
		"11110",
		"10001",
		"10001",
		"10001",
		"01110",
	},
	'7': {
		"11111",
		"00001",
		"00010",
		"00100",
		"01000",
		"01000",
		"01000",
	},
	'8': {
		"01110",
		"10001",
		"10001",
		"01110",
		"10001",
		"10001",
		"01110",
	},
	'9': {
		"01110",
		"10001",
		"10001",
		"01111",
		"00001",
		"00010",
		"01100",
	},
	'/': {
		"00001",
		"00010",
		"00010",
		"00100",
		"01000",
		"01000",
		"10000",
	},
	'%': {
		"11001",
		"11010",
		"00010",
		"00100",
		"01000",
		"01011",
		"10011",
	},
	':': {
		"00000",
		"00100",
		"00100",
		"00000",
		"00100",
		"00100",
		"00000",
	},
	'L': {
		"10000",
		"10000",
		"10000",
		"10000",
		"10000",
		"10000",
		"11111",
	},
	'I': {
		"01110",
		"00100",
		"00100",
		"00100",
		"00100",
		"00100",
		"01110",
	},
	'F': {
		"11111",
		"10000",
		"10000",
		"11110",
		"10000",
		"10000",
		"10000",
	},
	'E': {
		"11111",
		"10000",
		"10000",
		"11110",
		"10000",
		"10000",
		"11111",
	},
	'H': {
		"10001",
		"10001",
		"10001",
		"11111",
		"10001",
		"10001",
		"10001",
	},
	'P': {
		"11110",
		"10001",
		"10001",
		"11110",
		"10000",
		"10000",
		"10000",
	},
	'M': {
		"10001",
		"11011",
		"10101",
		"10101",
		"10001",
		"10001",
		"10001",
	},
	'A': {
		"01110",
		"10001",
		"10001",
		"11111",
		"10001",
		"10001",
		"10001",
	},
	'N': {
		"10001",
		"11001",
		"10101",
		"10011",
		"10001",
		"10001",
		"10001",
	},
	'B': {
		"11110",
		"10001",
		"10001",
		"11110",
		"10001",
		"10001",
		"11110",
	},
	'S': {
		"01111",
		"10000",
		"10000",
		"01110",
		"00001",
		"00001",
		"11110",
	},
	'T': {
		"11111",
		"00100",
		"00100",
		"00100",
		"00100",
		"00100",
		"00100",
	},
}

type band struct {
	start int
	end   int
}

// RecognizeLinesFromBinary segments horizontal text rows (regardless of order)
// and classifies each character via normalized 5x7 correlation.
func RecognizeLinesFromBinary(bin []uint8, w, h int) []string {
	if w <= 0 || h <= 0 || len(bin) < w*h {
		return nil
	}

	// 1. Horizontal projection to find arbitrary text rows
	rowCounts := make([]int, h)
	for y := 0; y < h; y++ {
		cnt := 0
		for x := 0; x < w; x++ {
			if bin[y*w+x] > 0 {
				cnt++
			}
		}
		rowCounts[y] = cnt
	}

	var rowBands []band
	inBand := false
	startY := 0
	for y := 0; y < h; y++ {
		if rowCounts[y] >= 2 {
			if !inBand {
				inBand = true
				startY = y
			}
		} else if inBand {
			if y-startY >= 5 {
				rowBands = append(rowBands, band{start: startY, end: y - 1})
			}
			inBand = false
		}
	}
	if inBand && h-startY >= 5 {
		rowBands = append(rowBands, band{start: startY, end: h - 1})
	}

	var lines []string
	for _, rb := range rowBands {
		// 2. Vertical projection inside row band to find characters
		colCounts := make([]int, w)
		for x := 0; x < w; x++ {
			cnt := 0
			for y := rb.start; y <= rb.end; y++ {
				if bin[y*w+x] > 0 {
					cnt++
				}
			}
			colCounts[x] = cnt
		}

		var charBands []band
		inChar := false
		startX := 0
		for x := 0; x < w; x++ {
			if colCounts[x] > 0 {
				if !inChar {
					inChar = true
					startX = x
				}
			} else if inChar {
				charBands = append(charBands, band{start: startX, end: x - 1})
				inChar = false
			}
		}
		if inChar {
			charBands = append(charBands, band{start: startX, end: w - 1})
		}

		if len(charBands) == 0 {
			continue
		}

		// Estimate average character width for word-space insertion
		totalCharW := 0
		for _, cb := range charBands {
			totalCharW += cb.end - cb.start + 1
		}
		avgCharW := float64(totalCharW) / float64(len(charBands))
		spaceGap := math.Max(3.0, avgCharW*0.72)

		var sb strings.Builder
		prevEnd := -1
		for _, cb := range charBands {
			if prevEnd >= 0 && float64(cb.start-prevEnd-1) >= spaceGap {
				sb.WriteByte(' ')
			}
			ch := classifyGlyph(bin, w, cb.start, rb.start, cb.end, rb.end)
			if ch != 0 {
				sb.WriteRune(ch)
			}
			prevEnd = cb.end
		}
		line := strings.TrimSpace(sb.String())
		if line != "" {
			lines = append(lines, line)
		}
	}

	return lines
}

func classifyGlyph(bin []uint8, imgW, x0, y0, x1, y1 int) rune {
	// Trim vertical whitespace inside this glyph's bounding box
	minY, maxY := y1, y0
	inkPixels := 0
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if bin[y*imgW+x] > 0 {
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
				inkPixels++
			}
		}
	}
	if inkPixels < 2 || maxY < minY {
		return 0
	}

	gw := x1 - x0 + 1
	gh := maxY - minY + 1
	rowH := y1 - y0 + 1

	// Tiny dot near bottom -> '.'
	if gw <= 3 && gh <= 3 && minY > y0+rowH/2 {
		return '.'
	}
	// Very narrow vertical bar -> '1' or ':'
	if gw <= 2 && gh >= 4 {
		// Check if there is a gap in the middle -> ':'
		midY := (minY + maxY) / 2
		midInk := false
		for x := x0; x <= x1; x++ {
			if bin[midY*imgW+x] > 0 {
				midInk = true
			}
		}
		if !midInk {
			return ':'
		}
		return '1'
	}

	// Resample glyph box to 5x7 grid
	var sample [7][5]float64
	for ty := 0; ty < 7; ty++ {
		sy0 := minY + (ty*gh)/7
		sy1 := minY + ((ty+1)*gh)/7
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for tx := 0; tx < 5; tx++ {
			sx0 := x0 + (tx*gw)/5
			sx1 := x0 + ((tx+1)*gw)/5
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			hits := 0
			total := 0
			for y := sy0; y < sy1 && y <= maxY; y++ {
				for x := sx0; x < sx1 && x <= x1; x++ {
					if bin[y*imgW+x] > 0 {
						hits++
					}
					total++
				}
			}
			if total > 0 && float64(hits)/float64(total) >= 0.35 {
				sample[ty][tx] = 1.0
			}
		}
	}

	bestRune := rune(0)
	bestScore := -1e9
	for r, tmpl := range glyphTemplates {
		var inter, union, match float64
		for ty := 0; ty < 7; ty++ {
			for tx := 0; tx < 5; tx++ {
				tVal := 0.0
				if tmpl[ty][tx] == '1' {
					tVal = 1.0
				}
				sVal := sample[ty][tx]
				if tVal == sVal {
					match += 1.0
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
		score := iou*0.68 + (match/35.0)*0.32
		if score > bestScore {
			bestScore = score
			bestRune = r
		}
	}

	if bestScore < 0.42 {
		return 0
	}
	return bestRune
}

var (
	reTrailingVal = regexp.MustCompile(`[:=\-\s]+([0-9OoQqIl|!SsBbZz.,\s/%]+)$`)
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
		",", ".",
	)
	return replacer.Replace(raw)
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

func matchesAnyKeyword(line string, keywords []string) bool {
	low := strings.ToLower(line)
	for _, kw := range keywords {
		k := strings.ToLower(strings.TrimSpace(kw))
		if k == "" {
			continue
		}
		if strings.Contains(low, k) {
			return true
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

// RecognizeVitalsFromBGRA runs adaptive background-invariant thresholding,
// variable-line segmentation, glyph recognition, and HP/Mana parsing end-to-end.
func RecognizeVitalsFromBGRA(bgra []byte, w, h int, rec RecognitionConfig) ParsedVitals {
	bin := PreprocessBGRA(bgra, w, h, rec.PreprocessMode)
	lines := RecognizeLinesFromBinary(bin, w, h)
	return ParseVitalsFromLines(lines, rec)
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
