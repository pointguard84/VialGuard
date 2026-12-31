package main

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Privately embedded update source — never shown to end users or written to config.json.
const (
	hiddenUpdateRepo   = "pointguard84/VialGuard"
	hiddenUpdateBranch = "main"
)

type githubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type githubReleasePayload struct {
	TagName string               `json:"tag_name"`
	Assets  []githubReleaseAsset `json:"assets"`
}

type githubContentEntry struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	SHA         string `json:"sha"`
	Size        int64  `json:"size"`
	DownloadURL string `json:"download_url"`
	Type        string `json:"type"`
}

var (
	reDigits     = regexp.MustCompile(`\d+`)
	reAppVersion = regexp.MustCompile(`AppVersion\s*=\s*"([^"]+)"`)
)

func parseVersionParts(v string) []int {
	cleaned := strings.TrimLeft(strings.TrimSpace(v), "vV")
	if cleaned == "" {
		return []int{0, 0, 0}
	}
	matches := reDigits.FindAllString(cleaned, -1)
	if len(matches) == 0 {
		return []int{0, 0, 0}
	}
	out := make([]int, 0, len(matches))
	for _, m := range matches {
		n, _ := strconv.Atoi(m)
		out = append(out, n)
	}
	return out
}

func CompareSemver(a, b string) int {
	pa := parseVersionParts(a)
	pb := parseVersionParts(b)
	maxLen := len(pa)
	if len(pb) > maxLen {
		maxLen = len(pb)
	}
	for i := 0; i < maxLen; i++ {
		va, vb := 0, 0
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va > vb {
			return 1
		}
		if va < vb {
			return -1
		}
	}
	return 0
}

func IsTrustedGithubDownloadURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "github.com" ||
		host == "api.github.com" ||
		host == "raw.githubusercontent.com" ||
		strings.HasSuffix(host, ".githubusercontent.com")
}

// ComputeGitBlobSHA1 computes the exact Git blob SHA-1 ("blob <len>\0<bytes>") matching GitHub API's entry.sha.
func ComputeGitBlobSHA1(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// ParseAppVersionFromSource extracts AppVersion = "x.y.z" from desktop-go/config.go text.
func ParseAppVersionFromSource(src string) string {
	m := reAppVersion.FindStringSubmatch(src)
	if len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// ShouldApplyBranchUpdate prevents downgrades while allowing both version bumps and same-version hotfix pushes on main.
func ShouldApplyBranchUpdate(localVer, remoteVer, localBlobSHA, remoteBlobSHA string) bool {
	if remoteBlobSHA == "" {
		return false
	}
	if localBlobSHA != "" && strings.EqualFold(localBlobSHA, remoteBlobSHA) {
		return false
	}
	if remoteVer != "" {
		cmp := CompareSemver(remoteVer, localVer)
		if cmp < 0 {
			return false
		}
		if cmp > 0 {
			return true
		}
	}
	// Same version (or unknown remote version) with a different binary hash => hotfix pushed to main
	return true
}

func newGithubRequest(urlStr string) (*http.Request, error) {
	req, err := http.NewRequest("GET", urlStr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "VialGuard-Updater")
	req.Header.Set("Cache-Control", "no-cache")
	return req, nil
}

type updateCandidate struct {
	versionLabel   string
	downloadURL    string
	expectedSHA256 string
	expectedGitSHA string
}

func checkReleaseCandidate(client *http.Client, currentVer, preferredExe string) (*updateCandidate, bool) {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", hiddenUpdateRepo)
	req, err := newGithubRequest(apiURL)
	if err != nil {
		return nil, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, false
	}

	var release githubReleasePayload
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil || strings.TrimSpace(release.TagName) == "" {
		return nil, false
	}

	if CompareSemver(release.TagName, currentVer) <= 0 {
		return nil, true // reached releases, already >= release version
	}

	var exeAsset *githubReleaseAsset
	var shaAsset *githubReleaseAsset
	for i := range release.Assets {
		a := &release.Assets[i]
		lowName := strings.ToLower(a.Name)
		if lowName == "sha256sums.txt" {
			shaAsset = a
		}
		if lowName == preferredExe {
			exeAsset = a
		}
	}
	if exeAsset == nil {
		for i := range release.Assets {
			if strings.HasSuffix(strings.ToLower(release.Assets[i].Name), ".exe") {
				exeAsset = &release.Assets[i]
				break
			}
		}
	}
	if exeAsset == nil || !IsTrustedGithubDownloadURL(exeAsset.BrowserDownloadURL) {
		return nil, false
	}

	expectedSHA256 := ""
	if shaAsset != nil && IsTrustedGithubDownloadURL(shaAsset.BrowserDownloadURL) {
		if sReq, err := newGithubRequest(shaAsset.BrowserDownloadURL); err == nil {
			if sResp, err := client.Do(sReq); err == nil {
				body, _ := io.ReadAll(io.LimitReader(sResp.Body, 32*1024))
				sResp.Body.Close()
				for _, line := range strings.Split(string(body), "\n") {
					fields := strings.Fields(line)
					if len(fields) >= 2 && strings.EqualFold(fields[len(fields)-1], exeAsset.Name) {
						expectedSHA256 = strings.ToLower(fields[0])
						break
					}
				}
			}
		}
	}

	return &updateCandidate{
		versionLabel:   strings.TrimLeft(strings.TrimSpace(release.TagName), "vV"),
		downloadURL:    exeAsset.BrowserDownloadURL,
		expectedSHA256: expectedSHA256,
	}, true
}

func checkMainBranchCandidate(client *http.Client, currentVer, preferredExe, localBlobSHA string) (*updateCandidate, bool, error) {
	dirURL := fmt.Sprintf("https://api.github.com/repos/%s/contents/public?ref=%s", hiddenUpdateRepo, hiddenUpdateBranch)
	req, err := newGithubRequest(dirURL)
	if err != nil {
		return nil, false, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	var entries []githubContentEntry
	if err := json.NewDecoder(resp.Body).Decode(&entries); err != nil {
		return nil, false, err
	}

	var exeEntry *githubContentEntry
	for i := range entries {
		e := &entries[i]
		if e.Type != "file" {
			continue
		}
		if strings.EqualFold(e.Name, preferredExe) {
			exeEntry = e
			break
		}
	}
	if exeEntry == nil {
		for i := range entries {
			e := &entries[i]
			if e.Type == "file" && strings.HasSuffix(strings.ToLower(e.Name), ".exe") {
				exeEntry = e
				break
			}
		}
	}
	if exeEntry == nil {
		return nil, true, nil
	}

	dlURL := strings.TrimSpace(exeEntry.DownloadURL)
	if dlURL == "" {
		dlURL = fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s", hiddenUpdateRepo, hiddenUpdateBranch, exeEntry.Path)
	}
	if !IsTrustedGithubDownloadURL(dlURL) {
		return nil, true, nil
	}

	// Fetch remote AppVersion from desktop-go/config.go (tiny text file) to prevent downgrading
	remoteVer := ""
	verURL := fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/desktop-go/config.go", hiddenUpdateRepo, hiddenUpdateBranch)
	if vReq, err := newGithubRequest(verURL); err == nil {
		if vResp, err := client.Do(vReq); err == nil {
			if vResp.StatusCode == http.StatusOK {
				body, _ := io.ReadAll(io.LimitReader(vResp.Body, 32*1024))
				remoteVer = ParseAppVersionFromSource(string(body))
			}
			vResp.Body.Close()
		}
	}

	if !ShouldApplyBranchUpdate(currentVer, remoteVer, localBlobSHA, exeEntry.SHA) {
		return nil, true, nil
	}

	label := remoteVer
	if label == "" {
		shortSHA := exeEntry.SHA
		if len(shortSHA) > 7 {
			shortSHA = shortSHA[:7]
		}
		label = fmt.Sprintf("%s (%s)", currentVer, shortSHA)
	}

	return &updateCandidate{
		versionLabel:   label,
		downloadURL:    dlURL,
		expectedGitSHA: strings.ToLower(exeEntry.SHA),
	}, true, nil
}

// CheckAndApplyUpdate silently checks GitHub Releases first and falls back to the pushed
// public/VialGuard.exe on the main branch, verifies integrity, and atomically restarts the app.
func CheckAndApplyUpdate(cfg *AppConfig, onStatus func(string), onBeforeRestart func()) {
	onStatus("Prüfe auf Updates...")

	client := &http.Client{Timeout: 20 * time.Second}
	currentVer := strings.TrimLeft(strings.TrimSpace(AppVersion), "vV")
	if currentVer == "" {
		currentVer = strings.TrimLeft(strings.TrimSpace(cfg.Updater.CurrentVersion), "vV")
	}

	preferred := strings.ToLower(strings.TrimSpace(cfg.Updater.ExeAssetName))
	if preferred == "" {
		preferred = "vialguard.exe"
	}

	exePath, exeErr := os.Executable()
	localBlobSHA := ""
	if exeErr == nil {
		if rawSelf, err := os.ReadFile(exePath); err == nil {
			baseSelf := StripEmbeddedConfigTrailer(rawSelf)
			localBlobSHA = ComputeGitBlobSHA1(baseSelf)
		}
	}

	// Tier 1: GitHub Releases (if tags/releases are published)
	candidate, _ := checkReleaseCandidate(client, currentVer, preferred)

	// Tier 2: Direct main branch public/VialGuard.exe (works immediately after every GitHub push!)
	if candidate == nil {
		branchCand, reached, err := checkMainBranchCandidate(client, currentVer, preferred, localBlobSHA)
		if err != nil && !reached {
			onStatus("Keine Verbindung zum Update-Dienst.")
			return
		}
		candidate = branchCand
	}

	if candidate == nil {
		onStatus(fmt.Sprintf("Bereits aktuell (v%s).", currentVer))
		return
	}

	if exeErr != nil || exePath == "" {
		onStatus("Programmpfad nicht ermittelbar.")
		return
	}

	onStatus(fmt.Sprintf("Lade Update v%s...", candidate.versionLabel))

	dlClient := &http.Client{Timeout: 120 * time.Second}
	dlReq, err := newGithubRequest(candidate.downloadURL)
	if err != nil {
		onStatus("Update-Download fehlgeschlagen.")
		return
	}
	dlResp, err := dlClient.Do(dlReq)
	if err != nil || dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
		if dlResp != nil {
			dlResp.Body.Close()
		}
		onStatus("Download des Updates fehlgeschlagen.")
		return
	}
	payload, readErr := io.ReadAll(io.LimitReader(dlResp.Body, 80*1024*1024))
	dlResp.Body.Close()
	if readErr != nil || len(payload) < 4096 || !bytes.HasPrefix(payload, []byte("MZ")) {
		onStatus("Ungültige Update-Datei empfangen.")
		return
	}

	if candidate.expectedSHA256 != "" {
		sum256 := sha256.Sum256(payload)
		if !strings.EqualFold(hex.EncodeToString(sum256[:]), candidate.expectedSHA256) {
			onStatus("Prüfsumme ungültig — abgebrochen.")
			return
		}
	}

	if candidate.expectedGitSHA != "" {
		gotGitSHA := ComputeGitBlobSHA1(payload)
		if !strings.EqualFold(gotGitSHA, candidate.expectedGitSHA) {
			onStatus("Datei-Prüfsumme ungültig — abgebrochen.")
			return
		}
	}

	stagedPath := exePath + ".new"
	if err := os.WriteFile(stagedPath, payload, 0755); err != nil {
		onStatus("Keine Schreibrechte im Programmordner.")
		return
	}

	// Persist current user settings to config.json beside the exe before swapping
	cfg.Updater.CurrentVersion = strings.TrimLeft(candidate.versionLabel, "vV")
	_ = SaveConfig(*cfg)

	if runtime.GOOS == "windows" {
		onStatus(fmt.Sprintf("Installiere v%s & starte neu...", candidate.versionLabel))
		if onBeforeRestart != nil {
			onBeforeRestart()
		}
		if err := swapAndRestartWindowsExe(exePath, stagedPath); err != nil {
			_ = os.Remove(stagedPath)
			onStatus("Neustart nach Update fehlgeschlagen.")
			return
		}
		time.Sleep(250 * time.Millisecond)
		os.Exit(0)
	}
}
