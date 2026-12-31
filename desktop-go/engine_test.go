package main

import (
	"encoding/binary"
	"encoding/json"
	"image"
	_ "image/png"
	"math/rand"
	"os"
	"testing"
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

