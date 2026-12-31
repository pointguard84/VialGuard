package main

import (
	"encoding/binary"
	"encoding/json"
	"math/rand"
	"testing"
)

func buildPatchedDummyExe(t *testing.T, cfg AppConfig) []byte {
	t.Helper()
	payload, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	// Simulate PE binary prefix ("MZ...") + trailer
	out := append([]byte{}, []byte("MZ\x90\x00DUMMY_PE_PAYLOAD")...)
	out = append(out, []byte(EmbeddedConfigMagic)...)
	lenBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBuf, uint32(len(payload)))
	out = append(out, lenBuf...)
	out = append(out, payload...)
	out = append(out, lenBuf...)
	out = append(out, []byte(EmbeddedConfigFooter)...)
	return out
}

func renderTextToBGRA(lines []string, bgR, bgG, bgB, fgR, fgG, fgB byte) ([]byte, int, int) {
	scale := 2
	charW := 5 * scale
	charH := 7 * scale
	gapX := 2 * scale
	lineStep := charH + 8
	w := 260
	h := len(lines)*lineStep + 24

	buf := make([]byte, w*h*4)
	for i := 0; i < w*h; i++ {
		buf[i*4] = bgB
		buf[i*4+1] = bgG
		buf[i*4+2] = bgR
		buf[i*4+3] = 255
	}

	for li, line := range lines {
		curX := 12
		baseY := 10 + li*lineStep
		for _, ch := range line {
			if ch == ' ' {
				curX += charW
				continue
			}
			tmpl, ok := glyphTemplates[ch]
			if !ok {
				curX += charW + gapX
				continue
			}
			for ty := 0; ty < 7; ty++ {
				for tx := 0; tx < 5; tx++ {
					if tmpl[ty][tx] == '1' {
						for sy := 0; sy < scale; sy++ {
							for sx := 0; sx < scale; sx++ {
								px := curX + tx*scale + sx
								py := baseY + ty*scale + sy
								if px >= 0 && px < w && py >= 0 && py < h {
									off := (py*w + px) * 4
									buf[off] = fgB
									buf[off+1] = fgG
									buf[off+2] = fgR
								}
							}
						}
					}
				}
			}
			curX += charW + gapX
		}
	}
	return buf, w, h
}

func TestExtractEmbeddedConfigRoundTrip(t *testing.T) {
	cfg := DefaultConfig()
	cfg.TargetProcess = "CustomRPG.exe"
	cfg.LifeRule.Key = "Q"
	cfg.LifeRule.ThresholdValue = 62
	cfg.ROI = RoiRect{X: 120, Y: 40, Width: 210, Height: 88}

	patched := buildPatchedDummyExe(t, cfg)
	extracted, err := ExtractEmbeddedConfig(patched)
	if err != nil {
		t.Fatalf("expected clean extraction, got error: %v", err)
	}
	if extracted.TargetProcess != "CustomRPG.exe" || extracted.LifeRule.Key != "Q" || extracted.ROI.X != 120 {
		t.Fatalf("unexpected extracted config: %+v", extracted)
	}
}

func TestTruncatedGaussianHumanTiming(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	seen := map[float64]bool{}
	for i := 0; i < 200; i++ {
		v := SampleTruncatedGaussian(40, 120, rng)
		if v < 40 || v > 120 {
			t.Fatalf("sample out of bounds: %v", v)
		}
		seen[v] = true
	}
	if len(seen) < 10 {
		t.Fatalf("expected randomized human delays, got only %d distinct values", len(seen))
	}
}

func TestRecognizeVitalsDarkAndBrightSwappedLines(t *testing.T) {
	rec := DefaultConfig().Recognition

	// Case 1: Dark dungeon background, swapped lines (Mana on row 0, Life on row 2)
	darkFrame, w, h := renderTextToBGRA([]string{"MANA: 180/600", "LVL 54", "LIFE: 420/1000"}, 18, 22, 30, 244, 246, 250)
	vDark := RecognizeVitalsFromBGRA(darkFrame, w, h, rec)
	if vDark.Life == nil || vDark.Life.Current != 420 || vDark.Life.Max != 1000 {
		t.Fatalf("expected Life 420/1000 on dark bg, got %+v", vDark.Life)
	}
	if vDark.Mana == nil || vDark.Mana.Current != 180 || vDark.Mana.Max != 600 {
		t.Fatalf("expected Mana 180/600 on dark bg, got %+v", vDark.Mana)
	}

	// Case 2: Bright snow background with dark text
	snowFrame, sw, sh := renderTextToBGRA([]string{"HP 35%", "MP 80%"}, 236, 242, 248, 18, 20, 26)
	vSnow := RecognizeVitalsFromBGRA(snowFrame, sw, sh, rec)
	if vSnow.Life == nil || vSnow.Life.Percent != 35 {
		t.Fatalf("expected Life 35%% on snow bg, got %+v", vSnow.Life)
	}
	if vSnow.Mana == nil || vSnow.Mana.Percent != 80 {
		t.Fatalf("expected Mana 80%% on snow bg, got %+v", vSnow.Mana)
	}
}

func TestSemverAndTrustedURLs(t *testing.T) {
	if CompareSemver("v1.2.0", "1.1.9") != 1 {
		t.Fatalf("expected v1.2.0 > 1.1.9")
	}
	if CompareSemver("v1.0.0", "1.0.0") != 0 {
		t.Fatalf("expected v1.0.0 == 1.0.0")
	}
	if !IsTrustedGithubDownloadURL("https://github.com/pointguard84/VialGuard/releases/download/v1.0.1/VialGuard.exe") {
		t.Fatalf("expected github release url to be trusted")
	}
	if IsTrustedGithubDownloadURL("http://github.com/pointguard84/VialGuard/VialGuard.exe") {
		t.Fatalf("expected plain http url to be rejected")
	}
	if IsTrustedGithubDownloadURL("https://evil.example/VialGuard.exe") {
		t.Fatalf("expected untrusted domain to be rejected")
	}
}
