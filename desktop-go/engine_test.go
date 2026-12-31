package main

import (
	"encoding/binary"
	"encoding/json"
	"image"
	_ "image/png"
	"math/rand"
	"os"
	"testing"
	"time"
)

func buildPatchedDummyExe(t *testing.T, cfg AppConfig) []byte {
	t.Helper()
	payload, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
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

func loadPNGAsBGRA(t *testing.T, path string) ([]byte, int, int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	buf := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			off := (y*w + x) * 4
			buf[off] = byte(bl >> 8)
			buf[off+1] = byte(g >> 8)
			buf[off+2] = byte(r >> 8)
			buf[off+3] = byte(a >> 8)
		}
	}
	return buf, w, h
}

// compositeRealHudOntoBg extracts the actual outlined HUD glyphs (interior + real 1-2px dark outline)
// from a real game screenshot and composites them cleanly onto any synthetic background function.
func compositeRealHudOntoBg(srcBGRA []byte, w, h int, bgAt func(x, y int) (r, g, b byte)) []byte {
	baseMask := PreprocessBoundedOutline(srcBGRA, w, h)
	_, cleanGlyphs := extractComponentsAndCleanBin(baseMask, w, h)

	// Dilate kept glyph mask by 2px, keeping glyph interior AND genuine dark outline pixels (luma <= 125),
	// without dragging stray bright gray stone pixels from the original background.
	hudMask := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if cleanGlyphs[y*w+x] == 0 {
				continue
			}
			hudMask[y*w+x] = 1
			for dy := -2; dy <= 2; dy++ {
				ny := y + dy
				if ny < 0 || ny >= h {
					continue
				}
				for dx := -2; dx <= 2; dx++ {
					nx := x + dx
					if nx < 0 || nx >= w {
						continue
					}
					nIdx := ny*w + nx
					if cleanGlyphs[nIdx] == 1 {
						hudMask[nIdx] = 1
						continue
					}
					off := nIdx * 4
					luma := 0.2126*float64(srcBGRA[off+2]) + 0.7152*float64(srcBGRA[off+1]) + 0.0722*float64(srcBGRA[off])
					if absInt(dx) <= 1 && absInt(dy) <= 1 {
						// Always keep the immediate 1px anti-aliased outline ring intact
						hudMask[nIdx] = 1
					} else if luma <= 95.0 {
						// Keep genuine 2nd-pixel dark outline, never 165-luma stone background
						hudMask[nIdx] = 1
					}
				}
			}
		}
	}

	out := make([]byte, len(srcBGRA))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			off := idx * 4
			if hudMask[idx] == 1 {
				copy(out[off:off+4], srcBGRA[off:off+4])
			} else {
				r, g, b := bgAt(x, y)
				out[off] = b
				out[off+1] = g
				out[off+2] = r
				out[off+3] = 255
			}
		}
	}
	return out
}

func TestRealGameScreenshotsLifeAndMana(t *testing.T) {
	rec := DefaultConfig().Recognition

	lifeBGRA, lw, lh := loadPNGAsBGRA(t, "../public/assets/aistudio/image_164fb27b.png")
	lifeBin := PreprocessOutlinedText(lifeBGRA, lw, lh)
	lifeLines := RecognizeLinesFromBinary(lifeBin, lw, lh)
	t.Logf("Real Life ROI recognized lines: %#v", lifeLines)

	manaBGRA, mw, mh := loadPNGAsBGRA(t, "../public/assets/aistudio/image_c4785f61.png")
	manaBin := PreprocessOutlinedText(manaBGRA, mw, mh)
	manaLines := RecognizeLinesFromBinary(manaBin, mw, mh)
	t.Logf("Real Mana ROI recognized lines: %#v", manaLines)

	life := RecognizeSingleVitalFromBGRA(lifeBGRA, lw, lh, rec, "life")
	if life == nil || life.Current != 2181 || life.Max != 2181 {
		t.Fatalf("expected Life 2181/2181 from real game screenshot, got %+v (lines=%#v)", life, lifeLines)
	}

	mana := RecognizeSingleVitalFromBGRA(manaBGRA, mw, mh, rec, "mana")
	if mana == nil || mana.Current != 462 || mana.Max != 462 {
		t.Fatalf("expected Mana 462/462 from real game screenshot, got %+v (lines=%#v)", mana, manaLines)
	}
}

func TestAllBackgroundsStressLifeAndMana(t *testing.T) {
	rec := DefaultConfig().Recognition
	lifeOrig, lw, lh := loadPNGAsBGRA(t, "../public/assets/aistudio/image_164fb27b.png")
	manaOrig, mw, mh := loadPNGAsBGRA(t, "../public/assets/aistudio/image_c4785f61.png")

	scenarios := []struct {
		name string
		bg   func(x, y int) (r, g, b byte)
	}{
		{"pure_white_snow", func(x, y int) (byte, byte, byte) { return 255, 255, 255 }},
		{"bright_yellow_flash", func(x, y int) (byte, byte, byte) { return 255, 245, 184 }},
		{"pitch_black_dungeon", func(x, y int) (byte, byte, byte) { return 6, 8, 12 }},
		{"bright_red_fire", func(x, y int) (byte, byte, byte) { return 220, 38, 38 }},
		{"bright_cyan_ice", func(x, y int) (byte, byte, byte) { return 103, 232, 249 }},
		{"half_black_half_white", func(x, y int) (byte, byte, byte) {
			if x < 140 {
				return 8, 10, 14
			}
			return 255, 255, 255
		}},
		{"bw_vertical_stripes", func(x, y int) (byte, byte, byte) {
			if (x/24)%2 == 0 {
				return 12, 14, 18
			}
			return 248, 248, 248
		}},
	}

	start := time.Now()
	for _, sc := range scenarios {
		lifeFrame := compositeRealHudOntoBg(lifeOrig, lw, lh, sc.bg)
		life := RecognizeSingleVitalFromBGRA(lifeFrame, lw, lh, rec, "life")
		if life == nil || life.Current != 2181 || life.Max != 2181 {
			l1 := RecognizeLinesFromBinary(PreprocessBoundedOutline(lifeFrame, lw, lh), lw, lh)
			l2 := RecognizeLinesFromBinary(PreprocessDarkOutlineOnBrightBg(lifeFrame, lw, lh), lw, lh)
			l3 := RecognizeLinesFromBinary(PreprocessPureBrightText(lifeFrame, lw, lh), lw, lh)
			t.Fatalf("[%s] expected Life 2181/2181, got %+v (p1=%#v p2=%#v p3=%#v)", sc.name, life, l1, l2, l3)
		}

		manaFrame := compositeRealHudOntoBg(manaOrig, mw, mh, sc.bg)
		mana := RecognizeSingleVitalFromBGRA(manaFrame, mw, mh, rec, "mana")
		if mana == nil || mana.Current != 462 || mana.Max != 462 {
			m1 := RecognizeLinesFromBinary(PreprocessBoundedOutline(manaFrame, mw, mh), mw, mh)
			m2 := RecognizeLinesFromBinary(PreprocessDarkOutlineOnBrightBg(manaFrame, mw, mh), mw, mh)
			m3 := RecognizeLinesFromBinary(PreprocessPureBrightText(manaFrame, mw, mh), mw, mh)
			t.Fatalf("[%s] expected Mana 462/462, got %+v (p1=%#v p2=%#v p3=%#v)", sc.name, mana, m1, m2, m3)
		}
	}
	avgMs := float64(time.Since(start).Milliseconds()) / float64(len(scenarios)*2)
	t.Logf("All %d extreme background scenarios PASSED for both Life & Mana (avg %.2f ms/frame)", len(scenarios), avgMs)
}

func TestFaintOutlineOnWhiteAndAdditiveBloom(t *testing.T) {
	rec := DefaultConfig().Recognition
	lifeOrig, lw, lh := loadPNGAsBGRA(t, "../public/assets/aistudio/image_164fb27b.png")

	// 1. Pure white background with lightened/faint gray outline (dark outline lifted by +55 to mid-gray ~65..135)
	faintWhite := compositeRealHudOntoBg(lifeOrig, lw, lh, func(x, y int) (byte, byte, byte) { return 252, 252, 252 })
	for i := 0; i+3 < len(faintWhite); i += 4 {
		b, g, r := int(faintWhite[i]), int(faintWhite[i+1]), int(faintWhite[i+2])
		if r < 90 && g < 90 && b < 90 {
			faintWhite[i] = byte(minInt(255, b+55))
			faintWhite[i+1] = byte(minInt(255, g+55))
			faintWhite[i+2] = byte(minInt(255, r+55))
		}
	}
	if r := RecognizeSingleVitalFromBGRA(faintWhite, lw, lh, rec, "life"); r == nil || r.Current != 2181 || r.Max != 2181 {
		l1 := RecognizeLinesFromBinary(PreprocessBoundedOutline(faintWhite, lw, lh), lw, lh)
		l2 := RecognizeLinesFromBinary(PreprocessDarkOutlineOnBrightBg(faintWhite, lw, lh), lw, lh)
		l3 := RecognizeLinesFromBinary(PreprocessPureBrightText(faintWhite, lw, lh), lw, lh)
		t.Fatalf("[faint_outline_white] expected Life 2181/2181, got %+v (p1=%#v p2=%#v p3=%#v)", r, l1, l2, l3)
	}

	// 2. Additive blue spell bloom over dark background (outline washed out to mid-blue luma ~100)
	bloomFrame := compositeRealHudOntoBg(lifeOrig, lw, lh, func(x, y int) (byte, byte, byte) { return 30, 55, 115 })
	for i := 0; i+3 < len(bloomFrame); i += 4 {
		bloomFrame[i] = byte(minInt(255, int(bloomFrame[i])+70))
		bloomFrame[i+1] = byte(minInt(255, int(bloomFrame[i+1])+45))
		bloomFrame[i+2] = byte(minInt(255, int(bloomFrame[i+2])+30))
	}
	if r := RecognizeSingleVitalFromBGRA(bloomFrame, lw, lh, rec, "life"); r == nil || r.Current != 2181 || r.Max != 2181 {
		l1 := RecognizeLinesFromBinary(PreprocessBoundedOutline(bloomFrame, lw, lh), lw, lh)
		l2 := RecognizeLinesFromBinary(PreprocessDarkOutlineOnBrightBg(bloomFrame, lw, lh), lw, lh)
		l3 := RecognizeLinesFromBinary(PreprocessPureBrightText(bloomFrame, lw, lh), lw, lh)
		t.Fatalf("[additive_spell_bloom] expected Life 2181/2181, got %+v (p1=%#v p2=%#v p3=%#v)", r, l1, l2, l3)
	}
}

func TestVitalTrackerNoFlickerAndOccludedLabel(t *testing.T) {
	rec := DefaultConfig().Recognition
	lifeOrig, lw, lh := loadPNGAsBGRA(t, "../public/assets/aistudio/image_164fb27b.png")
	tracker := NewVitalTracker("life")
	t0 := time.Now()

	// Frame 1: normal read locks confirmedMax=2181 & confirmedY
	r1 := tracker.UpdateFromBGRA(lifeOrig, lw, lh, rec, t0)
	if r1 == nil || r1.Current != 2181 || r1.Max != 2181 {
		t.Fatalf("Frame 1 expected 2181/2181, got %+v", r1)
	}

	// Frame 2: bright white spell particle completely covers the word "Life" (x < 92, y < 75) on pure white bg
	occluded := compositeRealHudOntoBg(lifeOrig, lw, lh, func(x, y int) (byte, byte, byte) { return 255, 255, 255 })
	for y := 0; y < minInt(75, lh); y++ {
		for x := 0; x < minInt(92, lw); x++ {
			off := (y*lw + x) * 4
			occluded[off], occluded[off+1], occluded[off+2], occluded[off+3] = 255, 255, 255, 255
		}
	}
	r2 := tracker.UpdateFromBGRA(occluded, lw, lh, rec, t0.Add(30*time.Millisecond))
	if r2 == nil || r2.Current != 2181 || r2.Max != 2181 || tracker.inGrace {
		t.Fatalf("Frame 2 (occluded 'Life' label) expected direct Max/Y-locked 2181/2181 without grace, got %+v (inGrace=%v)", r2, tracker.inGrace)
	}

	// Frame 3: 100% solid white blinding flash for 150ms -> ZERO "--" flicker!
	solidWhite := make([]byte, len(lifeOrig))
	for i := range solidWhite {
		solidWhite[i] = 255
	}
	r3 := tracker.UpdateFromBGRA(solidWhite, lw, lh, rec, t0.Add(180*time.Millisecond))
	if r3 == nil || r3.Current != 2181 || !tracker.inGrace {
		t.Fatalf("Frame 3 (brief 150ms blinding flash) expected grace hold 2181/2181, got %+v (inGrace=%v)", r3, tracker.inGrace)
	}

	// Frame 4: prolonged unreadable solid white (> 450ms grace) -> cleanly clears to nil ("--")
	r4 := tracker.UpdateFromBGRA(solidWhite, lw, lh, rec, t0.Add(700*time.Millisecond))
	if r4 != nil {
		t.Fatalf("Frame 4 (sustained >450ms blank) expected nil, got %+v", r4)
	}
}

func TestGermanThousandsSeparatorsAndDecimals(t *testing.T) {
	r1 := ExtractNumericFromLine("Life 2.181/2.181", true)
	if r1 == nil || r1.Current != 2181 || r1.Max != 2181 || r1.Percent != 100 {
		t.Fatalf("expected 2181/2181, got %+v", r1)
	}
	r2 := ExtractNumericFromLine("Life 950/2.181", true)
	if r2 == nil || r2.Current != 950 || r2.Max != 2181 || r2.Percent < 43 || r2.Percent > 44 {
		t.Fatalf("expected 950/2181 (~43.6%%), got %+v", r2)
	}
	r3 := ExtractNumericFromLine("HP 38.5%", true)
	if r3 == nil || r3.Percent != 38.5 {
		t.Fatalf("expected 38.5%%, got %+v", r3)
	}
}

func TestExtractEmbeddedConfigDualROIAndAuto100Ms(t *testing.T) {
	cfg := DefaultConfig()
	cfg.TargetProcess = "PathOfExileSteam.exe"
	cfg.LifeRule.Key = "1"
	cfg.LifeRule.CooldownMinMs = 400
	cfg.LifeROI = RoiRect{X: 53, Y: 1009, Width: 232, Height: 145}
	cfg.ManaROI = RoiRect{X: 1640, Y: 1009, Width: 232, Height: 145}

	patched := buildPatchedDummyExe(t, cfg)
	extracted, err := ExtractEmbeddedConfig(patched)
	if err != nil {
		t.Fatalf("expected clean extraction, got error: %v", err)
	}
	if extracted.TargetProcess != "PathOfExileSteam.exe" || extracted.LifeROI.X != 53 || extracted.ManaROI.X != 1640 {
		t.Fatalf("unexpected dual ROI config: %+v", extracted)
	}
	if extracted.LifeRule.CooldownMinMs != 400 || extracted.LifeRule.CooldownMaxMs != 500 {
		t.Fatalf("expected automatic +100ms window [400, 500], got [%d, %d]", extracted.LifeRule.CooldownMinMs, extracted.LifeRule.CooldownMaxMs)
	}
}

func TestAutoRandom100MsTiming(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	seen := map[float64]bool{}
	for i := 0; i < 200; i++ {
		v := SampleMinPlusRandom100Ms(400, rng)
		if v < 400 || v > 500 {
			t.Fatalf("sample out of [400, 500] bounds: %v", v)
		}
		seen[v] = true
	}
	if len(seen) < 10 {
		t.Fatalf("expected varied random delays, got only %d distinct values", len(seen))
	}
}

func TestSemverAndTrustedURLs(t *testing.T) {
	if CompareSemver("v1.2.0", "1.1.9") != 1 {
		t.Fatalf("expected v1.2.0 > 1.1.9")
	}
	if CompareSemver("v1.1.0", "1.1.0") != 0 {
		t.Fatalf("expected v1.1.0 == 1.1.0")
	}
	if !IsTrustedGithubDownloadURL("https://github.com/pointguard84/VialGuard/releases/download/v1.1.0/VialGuard.exe") {
		t.Fatalf("expected github release url to be trusted")
	}
	if IsTrustedGithubDownloadURL("https://evil.example/VialGuard.exe") {
		t.Fatalf("expected untrusted domain to be rejected")
	}
}

func TestMainBranchUpdaterLogic(t *testing.T) {
	// Git blob SHA-1 of "hello\n" is well-known: ce013625030ba8dba906f756967f9e9ca394464a
	if got := ComputeGitBlobSHA1([]byte("hello\n")); got != "ce013625030ba8dba906f756967f9e9ca394464a" {
		t.Fatalf("unexpected git blob sha1: %s", got)
	}

	// Stripping embedded config trailer recovers exact base binary bytes for SHA comparison
	base := []byte("MZ_BASE_EXE_BYTES_1234567890")
	payload := []byte(`{"targetProcess":"Game.exe"}`)
	var combined []byte
	combined = append(combined, base...)
	combined = append(combined, []byte(EmbeddedConfigMagic)...)
	lenBuf := make([]byte, 4)
	lenBuf[3] = byte(len(payload))
	combined = append(combined, lenBuf...)
	combined = append(combined, payload...)
	combined = append(combined, lenBuf...)
	combined = append(combined, []byte(EmbeddedConfigFooter)...)

	stripped := StripEmbeddedConfigTrailer(combined)
	if ComputeGitBlobSHA1(stripped) != ComputeGitBlobSHA1(base) {
		t.Fatalf("stripped binary hash does not match original base binary")
	}

	if got := ParseAppVersionFromSource(`const AppVersion = "1.2.3"`); got != "1.2.3" {
		t.Fatalf("failed to parse AppVersion, got %q", got)
	}

	// Must never downgrade if local is newer than remote
	if ShouldApplyBranchUpdate("1.1.0", "1.0.0", "aaa", "bbb") {
		t.Fatalf("must not downgrade from 1.1.0 to 1.0.0")
	}
	// Must update when remote version is newer
	if !ShouldApplyBranchUpdate("1.0.0", "1.1.0", "aaa", "bbb") {
		t.Fatalf("must update from 1.0.0 to 1.1.0")
	}
	// Must update on same version when binary hash changed (hotfix push to main)
	if !ShouldApplyBranchUpdate("1.1.0", "1.1.0", "aaa", "bbb") {
		t.Fatalf("must update same-version hotfix when blob SHA differs")
	}
	// Must NOT update when binary hash is identical
	if ShouldApplyBranchUpdate("1.1.0", "1.1.0", "aaa", "aaa") {
		t.Fatalf("must not update when blob SHA matches")
	}
}

