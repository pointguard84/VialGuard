package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Privately embedded update source — never shown to end users or written to config.json.
const hiddenUpdateRepo = "pointguard84/VialGuard"

type githubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type githubReleasePayload struct {
	TagName string               `json:"tag_name"`
	Assets  []githubReleaseAsset `json:"assets"`
}

var reDigits = regexp.MustCompile(`\d+`)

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

// CheckAndApplyUpdate silently queries the embedded release channel, verifies SHA256 if present,
// downloads the new executable, and atomically replaces & restarts the running Windows binary.
func CheckAndApplyUpdate(cfg *AppConfig, onStatus func(string)) {
	onStatus("Pruefe auf Updates...")

	client := &http.Client{Timeout: 20 * time.Second}
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", hiddenUpdateRepo)
	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		onStatus("Update-Pruefung fehlgeschlagen.")
		return
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "VialGuard-Updater")

	resp, err := client.Do(req)
	if err != nil {
		onStatus("Keine Verbindung zum Update-Dienst.")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		onStatus("Kein neues Update verfuegbar.")
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		onStatus("Update-Dienst momentan nicht erreichbar.")
		return
	}

	var release githubReleasePayload
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil || strings.TrimSpace(release.TagName) == "" {
		onStatus("Kein neues Update verfuegbar.")
		return
	}

	currentVer := cfg.Updater.CurrentVersion
	if currentVer == "" {
		currentVer = AppVersion
	}
	if CompareSemver(release.TagName, currentVer) <= 0 {
		onStatus(fmt.Sprintf("Bereits aktuell (v%s).", strings.TrimLeft(currentVer, "vV")))
		return
	}

	preferred := strings.ToLower(strings.TrimSpace(cfg.Updater.ExeAssetName))
	if preferred == "" {
		preferred = "vialguard.exe"
	}

	var exeAsset *githubReleaseAsset
	var shaAsset *githubReleaseAsset
	for i := range release.Assets {
		a := &release.Assets[i]
		lowName := strings.ToLower(a.Name)
		if lowName == "sha256sums.txt" {
			shaAsset = a
		}
		if lowName == preferred {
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
		onStatus("Kein gueltiges Update-Paket gefunden.")
		return
	}

	expectedSHA := ""
	if shaAsset != nil && IsTrustedGithubDownloadURL(shaAsset.BrowserDownloadURL) {
		if sResp, err := client.Get(shaAsset.BrowserDownloadURL); err == nil {
			body, _ := io.ReadAll(io.LimitReader(sResp.Body, 32*1024))
			sResp.Body.Close()
			for _, line := range strings.Split(string(body), "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 2 && strings.EqualFold(fields[len(fields)-1], exeAsset.Name) {
					expectedSHA = strings.ToLower(fields[0])
					break
				}
			}
		}
	}

	onStatus(fmt.Sprintf("Lade Update %s...", release.TagName))

	exePath, err := os.Executable()
	if err != nil {
		onStatus("Konnte Programmpfad nicht ermitteln.")
		return
	}
	stagedPath := exePath + ".new"

	dlClient := &http.Client{Timeout: 90 * time.Second}
	dlResp, err := dlClient.Get(exeAsset.BrowserDownloadURL)
	if err != nil || dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
		onStatus("Download des Updates fehlgeschlagen.")
		return
	}
	defer dlResp.Body.Close()

	outFile, err := os.Create(stagedPath)
	if err != nil {
		onStatus("Keine Schreibrechte fuer Update.")
		return
	}

	hasher := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(outFile, hasher), dlResp.Body)
	outFile.Close()
	if copyErr != nil {
		_ = os.Remove(stagedPath)
		onStatus("Update-Download unterbrochen.")
		return
	}

	if expectedSHA != "" && !strings.EqualFold(hex.EncodeToString(hasher.Sum(nil)), expectedSHA) {
		_ = os.Remove(stagedPath)
		onStatus("Pruefsumme ungueltig — abgebrochen.")
		return
	}

	cfg.Updater.CurrentVersion = strings.TrimLeft(release.TagName, "vV")
	_ = SaveConfig(*cfg)

	if runtime.GOOS == "windows" {
		onStatus(fmt.Sprintf("Installiere %s & starte neu...", release.TagName))
		if err := swapAndRestartWindowsExe(exePath, stagedPath); err != nil {
			onStatus("Neustart nach Update fehlgeschlagen.")
			return
		}
		os.Exit(0)
	}
}

func swapAndRestartWindowsExe(currentExe, stagedExe string) error {
	pid := os.Getpid()
	batPath := filepath.Join(os.TempDir(), fmt.Sprintf("vialguard_update_%d.bat", pid))
	batContent := fmt.Sprintf(
		"@echo off\r\n"+
			":wait\r\n"+
			"tasklist /FI \"PID eq %d\" 2>NUL | find /I \"%d\" >NUL\r\n"+
			"if not errorlevel 1 (timeout /t 1 /nobreak >NUL & goto wait)\r\n"+
			"move /Y \"%s\" \"%s\" >NUL\r\n"+
			"start \"\" \"%s\"\r\n"+
			"del \"%%~f0\"\r\n",
		pid, pid, stagedExe, currentExe, currentExe,
	)
	if err := os.WriteFile(batPath, []byte(batContent), 0644); err != nil {
		return err
	}
	cmd := exec.Command("cmd", "/c", batPath)
	return cmd.Start()
}
