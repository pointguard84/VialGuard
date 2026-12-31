import type { AppConfig } from './types';
import { normalizeGithubRepoSlug } from './githubUpdater';

export interface DesktopExportBundle {
  pythonApp: string;
  configJson: string;
  buildExeBat: string;
  githubWorkflowYml: string;
  requirementsTxt: string;
}

/**
 * Generates a complete, log-free Windows desktop application bundle:
 * - vialguard_app.py: Native minimalist desktop GUI with DXCam ROI capture, pixel-diff skip gate,
 *   OpenCV adaptive contrast + RapidOCR, Win32 instant foreground pause, Gaussian human delays,
 *   transparent ROI selector, AND a 1-click GitHub Auto-Updater (.exe & branch push).
 * - config.json: Live-synced settings from the GUI.
 * - build_exe.bat: One-click Windows PyInstaller script creating standalone dist\VialGuard.exe.
 * - .github/workflows/release-exe.yml: Automatic Windows .exe build & GitHub Release publisher on git push.
 * - requirements.txt: Local Python runtime & build dependencies.
 */
export function generateDesktopBundle(config: AppConfig): DesktopExportBundle {
  const safeRepo = normalizeGithubRepoSlug(config.updater.githubRepo) ?? 'dein-name/vialguard';
  const safeBranch = config.updater.branch.trim() || 'main';
  const safeVersion = config.updater.currentVersion.trim() || '1.0.0';
  const safeExeName = (config.updater.exeAssetName.trim() || 'VialGuard.exe').replace(/[^A-Za-z0-9_.-]/g, '');

  const configPayload = {
    profileName: config.profileName,
    targetProcess: config.targetProcess,
    targetWindowTitle: config.targetWindowTitle,
    pauseOnFocusLoss: config.pauseOnFocusLoss,
    emergencyStopKey: config.emergencyStopKey,
    roi: config.roi,
    lifeRule: config.lifeRule,
    manaRule: config.manaRule,
    recognition: config.recognition,
    updater: {
      githubRepo: safeRepo,
      branch: safeBranch,
      currentVersion: safeVersion,
      channel: config.updater.channel,
      exeAssetName: safeExeName,
    },
  };

  const configJson = JSON.stringify(configPayload, null, 2);

  const requirementsTxt = [
    'customtkinter>=5.2.2',
    'dxcam>=0.0.5',
    'mss>=9.0.1',
    'numpy>=1.26.0',
    'opencv-python>=4.9.0',
    'rapidocr-onnxruntime>=1.3.20',
    'psutil>=5.9.8',
    'pywin32>=306',
    'pydirectinput-rgx>=2.1.0',
  ].join('\n');

  const buildExeBat = `@echo off
title VialGuard — Windows EXE Builder
cd /d "%~dp0"
echo [1/3] Richte lokale Python-Build-Umgebung ein...
if not exist ".venv" (
    python -m venv .venv
)
call .venv\\Scripts\\activate.bat
pip install --upgrade pip >nul
pip install -r requirements.txt pyinstaller

echo [2/3] Kompiliere fertige ${safeExeName} (ohne Konsolenfenster)...
pyinstaller --noconfirm --clean --onefile --windowed ^
    --name "${safeExeName.replace(/\.exe$/i, '')}" ^
    --collect-all customtkinter ^
    --collect-all rapidocr_onnxruntime ^
    vialguard_app.py

echo [3/3] Kopiere config.json neben die EXE...
copy /Y config.json dist\\config.json >nul
echo.
echo Fertig! Deine eigenstaendige Desktop-App liegt unter: dist\\${safeExeName}
explorer dist
pause
`;

  const githubWorkflowYml = `name: Build & Release Windows EXE

on:
  push:
    branches: ["${safeBranch}"]
    tags: ["v*"]
  workflow_dispatch:

permissions:
  contents: write

jobs:
  build-windows-exe:
    runs-on: windows-latest
    steps:
      - name: Repository auschecken
        uses: actions/checkout@v4

      - name: Python 3.11 einrichten
        uses: actions/setup-python@v5
        with:
          python-version: "3.11"

      - name: Abhaengigkeiten & PyInstaller installieren
        run: |
          python -m pip install --upgrade pip
          pip install -r requirements.txt pyinstaller

      - name: Version aus config.json lesen
        id: meta
        shell: pwsh
        run: |
          $cfg = Get-Content -Raw config.json | ConvertFrom-Json
          $ver = $cfg.updater.currentVersion
          if (-not $ver) { $ver = "1.0.0" }
          if ($env:GITHUB_REF_TYPE -eq "tag") {
            $tag = $env:GITHUB_REF_NAME
          } else {
            $tag = "v$ver-$($env:GITHUB_RUN_NUMBER)"
          }
          echo "tag=$tag" >> $env:GITHUB_OUTPUT

      - name: Eigenstaendige ${safeExeName} bauen
        run: |
          pyinstaller --noconfirm --clean --onefile --windowed --name "${safeExeName.replace(/\.exe$/i, '')}" --collect-all customtkinter --collect-all rapidocr_onnxruntime vialguard_app.py

      - name: SHA256-Pruefsumme erzeugen
        shell: pwsh
        run: |
          $hash = (Get-FileHash -Algorithm SHA256 "dist\\${safeExeName}").Hash.ToLower()
          "$hash  ${safeExeName}" | Out-File -Encoding ascii "dist\\SHA256SUMS.txt"

      - name: GitHub Release mit fertiger EXE veroeffentlichen
        uses: softprops/action-gh-release@v2
        with:
          tag_name: \${{ steps.meta.outputs.tag }}
          name: VialGuard \${{ steps.meta.outputs.tag }}
          make_latest: true
          files: |
            dist/${safeExeName}
            dist/SHA256SUMS.txt
`;

  const pythonApp = `"""
VialGuard v${safeVersion} — Performante Desktop-App fuer automatische Heil- & Manatraenke
Ziel-App: ${config.targetProcess} (${config.targetWindowTitle})
GitHub-Updater: ${safeRepo}

Performance & Architektur (ohne Log-Dateien / Null Speicherballast):
- GPU-beschleunigte ROI-Erfassung (DXCam / MSS Fallback) mit <1% CPU-Last
- Pixel-Diff-Gate: OCR laeuft nur bei echter Aenderung im Lesefenster -> instant Reaktion
- Adaptiver OpenCV-Kontrastfilter (LAB + CLAHE + Morphologische Hintergrund-Subtraktion)
- Variable Zeilenerkennung fuer Life/Mana in beliebiger Reihenfolge
- Sofortige automatische Pause bei Fokusverlust (Win32 GetForegroundWindow + psutil)
- Menschliche Verzoegerung (abgeschnittene Normalverteilung)
- 1-Klick GitHub Auto-Updater (ersetzt laufende .exe oder .py automatisch & startet neu)
"""

import hashlib
import json
import os
import random
import re
import subprocess
import sys
import tempfile
import threading
import time
import tkinter as tk
import urllib.parse
import urllib.request
from dataclasses import dataclass
from typing import List, Optional, Tuple

import customtkinter as ctk
import cv2
import mss
import numpy as np
import psutil

try:
    import dxcam
    HAS_DXCAM = True
except Exception:
    HAS_DXCAM = False

try:
    import win32gui
    import win32process
    HAS_WIN32 = True
except Exception:
    HAS_WIN32 = False

try:
    import pydirectinput
    pydirectinput.PAUSE = 0.0
    HAS_DIRECTINPUT = True
except Exception:
    HAS_DIRECTINPUT = False

try:
    from rapidocr_onnxruntime import RapidOCR
    HAS_RAPIDOCR = True
except Exception:
    HAS_RAPIDOCR = False

APP_VERSION = "${safeVersion}"
BASE_DIR = os.path.dirname(sys.executable) if getattr(sys, "frozen", False) else os.path.dirname(os.path.abspath(__file__))
CONFIG_PATH = os.path.join(BASE_DIR, "config.json")

DEFAULT_CONFIG = json.loads(r'''${configJson}''')
REPO_SLUG_RE = re.compile(r"^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$")


def load_config() -> dict:
    if os.path.exists(CONFIG_PATH):
        with open(CONFIG_PATH, "r", encoding="utf-8") as f:
            loaded = json.load(f)
        merged = DEFAULT_CONFIG.copy()
        merged.update(loaded)
        merged["updater"] = {**DEFAULT_CONFIG["updater"], **loaded.get("updater", {})}
        return merged
    with open(CONFIG_PATH, "w", encoding="utf-8") as f:
        json.dump(DEFAULT_CONFIG, f, indent=2, ensure_ascii=False)
    return DEFAULT_CONFIG.copy()


def save_config(cfg: dict) -> None:
    with open(CONFIG_PATH, "w", encoding="utf-8") as f:
        json.dump(cfg, f, indent=2, ensure_ascii=False)


def parse_version_tuple(version_str: str) -> Tuple[int, ...]:
    cleaned = version_str.strip().lstrip("vV")
    nums = []
    for part in re.split(r"[.-]", cleaned):
        m = re.match(r"(\\d+)", part)
        if m:
            nums.append(int(m.group(1)))
    return tuple(nums) if nums else (0, 0, 0)


def is_trusted_github_url(url: str) -> bool:
    parsed = urllib.parse.urlparse(url)
    if parsed.scheme != "https":
        return False
    host = (parsed.hostname or "").lower()
    return host in ("github.com", "api.github.com", "raw.githubusercontent.com") or host.endswith(".githubusercontent.com")


class GitHubAutoUpdater:
    """Checks GitHub Releases / Branch and atomically updates the running .exe or .py on button press."""

    def __init__(self, cfg: dict):
        self.cfg = cfg

    def _get_repo(self) -> Optional[str]:
        repo = (self.cfg.get("updater", {}).get("githubRepo") or "").strip()
        repo = re.sub(r"^https?://(www\\.)?github\\.com/", "", repo).rstrip("/").removesuffix(".git")
        return repo if REPO_SLUG_RE.match(repo) else None

    def check_and_apply(self, on_progress) -> None:
        repo = self._get_repo()
        if not repo:
            on_progress("Updater: Ungueltiges GitHub-Repository in config.json.")
            return

        updater_cfg = self.cfg.get("updater", {})
        channel = updater_cfg.get("channel", "releases-exe")
        exe_name = updater_cfg.get("exeAssetName", "${safeExeName}")
        branch = updater_cfg.get("branch", "${safeBranch}")
        is_frozen = getattr(sys, "frozen", False)

        try:
            if is_frozen or channel == "releases-exe":
                self._update_from_release(repo, exe_name, is_frozen, on_progress)
            else:
                self._update_script_from_branch(repo, branch, on_progress)
        except Exception as exc:
            on_progress(f"Update fehlgeschlagen: {exc}")

    def _update_from_release(self, repo: str, exe_name: str, is_frozen: bool, on_progress) -> None:
        on_progress(f"Pruefe GitHub Releases ({repo})...")
        api_url = f"https://api.github.com/repos/{repo}/releases/latest"
        req = urllib.request.Request(api_url, headers={"Accept": "application/vnd.github+json", "User-Agent": "VialGuard-Updater"})
        with urllib.request.urlopen(req, timeout=12) as resp:
            release = json.loads(resp.read().decode("utf-8"))

        latest_tag = str(release.get("tag_name") or "").strip()
        if not latest_tag:
            on_progress("Kein GitHub-Release gefunden.")
            return

        if parse_version_tuple(latest_tag) <= parse_version_tuple(APP_VERSION):
            on_progress(f"Bereits aktuell (v{APP_VERSION}).")
            return

        assets = release.get("assets") or []
        target_asset = next((a for a in assets if a.get("name", "").lower() == exe_name.lower()), None)
        if target_asset is None:
            target_asset = next((a for a in assets if a.get("name", "").lower().endswith(".exe")), None)

        if target_asset is None:
            if not is_frozen:
                self._update_script_from_branch(repo, self.cfg.get("updater", {}).get("branch", "main"), on_progress)
                return
            on_progress(f"Release {latest_tag} enthaelt keine .exe Datei.")
            return

        download_url = str(target_asset.get("browser_download_url") or "")
        if not is_trusted_github_url(download_url):
            on_progress("Abgebrochen: Download-URL nicht vertrauenswuerdig.")
            return

        # Optional SHA256 verification if SHA256SUMS.txt is attached
        expected_sha256 = None
        sha_asset = next((a for a in assets if a.get("name", "").lower() == "sha256sums.txt"), None)
        if sha_asset and is_trusted_github_url(str(sha_asset.get("browser_download_url") or "")):
            with urllib.request.urlopen(sha_asset["browser_download_url"], timeout=10) as sresp:
                for line in sresp.read().decode("utf-8", errors="ignore").splitlines():
                    parts = line.strip().split()
                    if len(parts) >= 2 and parts[-1].lower() == target_asset["name"].lower():
                        expected_sha256 = parts[0].lower()

        on_progress(f"Lade {latest_tag} herunter...")
        dest_dir = BASE_DIR
        target_exe_path = sys.executable if is_frozen else os.path.join(dest_dir, target_asset["name"])
        staged_path = target_exe_path + ".new"

        hasher = hashlib.sha256()
        dl_req = urllib.request.Request(download_url, headers={"User-Agent": "VialGuard-Updater"})
        with urllib.request.urlopen(dl_req, timeout=60) as resp, open(staged_path, "wb") as out_f:
            while True:
                chunk = resp.read(65536)
                if not chunk:
                    break
                hasher.update(chunk)
                out_f.write(chunk)

        if expected_sha256 and hasher.hexdigest().lower() != expected_sha256:
            os.remove(staged_path)
            on_progress("Pruefsumme ungueltig — Update abgebrochen.")
            return

        self.cfg["updater"]["currentVersion"] = latest_tag.lstrip("vV")
        save_config(self.cfg)

        if is_frozen:
            on_progress(f"Installiere {latest_tag} & starte neu...")
            self._swap_and_restart_exe(target_exe_path, staged_path)
        else:
            os.replace(staged_path, target_exe_path)
            on_progress(f"{target_asset['name']} ({latest_tag}) heruntergeladen.")

    def _update_script_from_branch(self, repo: str, branch: str, on_progress) -> None:
        raw_url = f"https://raw.githubusercontent.com/{repo}/{branch}/vialguard_app.py"
        if not is_trusted_github_url(raw_url):
            on_progress("Ungueltige GitHub-URL.")
            return
        on_progress(f"Lade aktuellen Stand von {repo} ({branch})...")
        req = urllib.request.Request(raw_url, headers={"User-Agent": "VialGuard-Updater"})
        with urllib.request.urlopen(req, timeout=15) as resp:
            new_source = resp.read()
        script_path = os.path.abspath(__file__)
        tmp_path = script_path + ".new"
        with open(tmp_path, "wb") as f:
            f.write(new_source)
        os.replace(tmp_path, script_path)
        on_progress("Update installiert — starte neu...")
        os.execv(sys.executable, [sys.executable, script_path])

    def _swap_and_restart_exe(self, current_exe: str, staged_exe: str) -> None:
        pid = os.getpid()
        bat_path = os.path.join(tempfile.gettempdir(), f"vialguard_update_{pid}.bat")
        bat_content = (
            "@echo off\\r\\n"
            f":wait\\r\\n"
            f"tasklist /FI \"PID eq {pid}\" 2>NUL | find /I \"{pid}\" >NUL\\r\\n"
            "if not errorlevel 1 (timeout /t 1 /nobreak >NUL & goto wait)\\r\\n"
            f"move /Y \"{staged_exe}\" \"{current_exe}\" >NUL\\r\\n"
            f"start \"\" \"{current_exe}\"\\r\\n"
            "del \"%~f0\"\\r\\n"
        )
        with open(bat_path, "w", encoding="ascii") as f:
            f.write(bat_content)
        subprocess.Popen(["cmd", "/c", bat_path], creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0))
        os._exit(0)


def sample_human_ms(min_ms: float, max_ms: float) -> float:
    low, high = min(min_ms, max_ms), max(min_ms, max_ms)
    if high - low <= 0.1:
        return low
    mean = (low + high) / 2.0
    std = (high - low) / 4.2
    val = random.gauss(mean, std)
    return max(low, min(high, val))


def get_foreground_process_and_title() -> Tuple[str, str]:
    if not HAS_WIN32:
        return ("", "")
    hwnd = win32gui.GetForegroundWindow()
    if not hwnd:
        return ("", "")
    title = win32gui.GetWindowText(hwnd) or ""
    try:
        _, pid = win32process.GetWindowThreadProcessId(hwnd)
        proc_name = psutil.Process(pid).name()
    except Exception:
        proc_name = ""
    return (proc_name, title)


def is_target_app_focused(cfg: dict) -> bool:
    if not cfg.get("pauseOnFocusLoss", True):
        return True
    proc_name, title = get_foreground_process_and_title()
    target_proc = (cfg.get("targetProcess") or "").strip().lower()
    target_title = (cfg.get("targetWindowTitle") or "").strip().lower()
    if target_proc and proc_name.lower() == target_proc:
        return True
    if target_title and target_title in title.lower():
        return True
    return False


def preprocess_roi_for_ocr(frame_bgr: np.ndarray, mode: str) -> np.ndarray:
    upscaled = cv2.resize(frame_bgr, None, fx=2.0, fy=2.0, interpolation=cv2.INTER_CUBIC)
    lab = cv2.cvtColor(upscaled, cv2.COLOR_BGR2LAB)
    l_channel, _, _ = cv2.split(lab)
    clahe = cv2.createCLAHE(clipLimit=3.0, tileGridSize=(8, 8))
    enhanced = clahe.apply(l_channel)

    mean_luma = float(np.mean(enhanced))
    bright_bg = mean_luma > 135.0

    if mode == "morphological-outline":
        kernel = cv2.getStructuringElement(cv2.MORPH_RECT, (11, 11))
        isolated = cv2.morphologyEx(enhanced, cv2.MORPH_BLACKHAT if bright_bg else cv2.MORPH_TOPHAT, kernel)
        _, binary = cv2.threshold(isolated, 0, 255, cv2.THRESH_BINARY_INV + cv2.THRESH_OTSU)
        return binary

    if mode == "luma-isolation":
        hsv = cv2.cvtColor(upscaled, cv2.COLOR_BGR2HSV)
        sat, val = hsv[:, :, 1], hsv[:, :, 2]
        mask = ((val < 70) & (sat < 85)) if bright_bg else ((val > 195) & (sat < 70))
        return np.where(mask, 0, 255).astype(np.uint8)

    if mode == "high-contrast-binary":
        flag = cv2.THRESH_BINARY if bright_bg else cv2.THRESH_BINARY_INV
        _, binary = cv2.threshold(enhanced, 0, 255, flag + cv2.THRESH_OTSU)
        return binary

    c_val = 9 if bright_bg else -9
    thresh_type = cv2.THRESH_BINARY if bright_bg else cv2.THRESH_BINARY_INV
    return cv2.adaptiveThreshold(enhanced, 255, cv2.ADAPTIVE_THRESH_GAUSSIAN_C, thresh_type, 19, c_val)


def normalize_numeric_ocr(raw: str) -> str:
    return raw.translate(str.maketrans("OoQqIl|!SsBbZz,", "00001111558822."))


@dataclass
class VitalValue:
    current: float
    maximum: Optional[float]
    percent: Optional[float]


def extract_number_from_line(line: str, fix_noise: bool = True) -> Optional[VitalValue]:
    m_val = re.search(r"[:=\\-\\s]+([0-9OoQqIl|!SsBbZz.,\\s/%]+)$", line)
    candidate = m_val.group(1) if m_val else line
    cleaned = normalize_numeric_ocr(candidate) if fix_noise else candidate

    ratio = re.search(r"(\\d+(?:\\.\\d+)?)\\s*/\\s*(\\d+(?:\\.\\d+)?)", cleaned)
    if ratio:
        cur, mx = float(ratio.group(1)), float(ratio.group(2))
        if mx > 0:
            return VitalValue(cur, mx, round(max(0.0, min(100.0, (cur / mx) * 100.0)), 1))

    pct_m = re.search(r"(\\d+(?:\\.\\d+)?)\\s*%", cleaned)
    if pct_m:
        pct = float(pct_m.group(1))
        if 0.0 <= pct <= 100.0:
            return VitalValue(pct, 100.0, pct)

    single = re.search(r"(\\d+(?:\\.\\d+)?)", cleaned)
    if single:
        return VitalValue(float(single.group(1)), None, None)
    return None


def parse_vitals(lines: List[str], rec_cfg: dict) -> Tuple[Optional[VitalValue], Optional[VitalValue]]:
    life_kws = [k.strip().lower() for k in rec_cfg.get("lifeKeywords", ["life", "hp", "leben"])]
    mana_kws = [k.strip().lower() for k in rec_cfg.get("manaKeywords", ["mana", "mp"])]
    fix_noise = rec_cfg.get("ocrNoiseCorrection", True)
    life, mana = None, None

    for raw in lines:
        text = raw.strip()
        if not text:
            continue
        low = text.lower()
        if life is None and any(re.search(rf"(^|[^a-z]){re.escape(k)}([^a-z]|$)", low) for k in life_kws if k):
            life = extract_number_from_line(text, fix_noise)
            continue
        if mana is None and any(re.search(rf"(^|[^a-z]){re.escape(k)}([^a-z]|$)", low) for k in mana_kws if k):
            mana = extract_number_from_line(text, fix_noise)
            continue
    return life, mana


def is_below_threshold(reading: Optional[VitalValue], rule: dict) -> bool:
    if reading is None:
        return False
    threshold = float(rule.get("thresholdValue", 50))
    if rule.get("thresholdMode", "percent") == "absolute":
        return reading.current <= threshold
    return reading.percent is not None and reading.percent <= threshold


def press_key_human(key: str, hold_ms: float) -> None:
    if not HAS_DIRECTINPUT:
        return
    normalized = key.strip().lower()
    pydirectinput.keyDown(normalized)
    time.sleep(hold_ms / 1000.0)
    pydirectinput.keyUp(normalized)


class ROISelectorOverlay:
    def __init__(self, on_selected):
        self.on_selected = on_selected
        self.root = tk.Toplevel()
        self.root.attributes("-fullscreen", True)
        self.root.attributes("-alpha", 0.30)
        self.root.attributes("-topmost", True)
        self.root.configure(background="#0B0D11")
        self.canvas = tk.Canvas(self.root, cursor="cross", bg="#0B0D11", highlightthickness=0)
        self.canvas.pack(fill=tk.BOTH, expand=True)
        self.start_x = 0
        self.start_y = 0
        self.rect_id = None
        self.canvas.bind("<ButtonPress-1>", self._on_press)
        self.canvas.bind("<B1-Motion>", self._on_drag)
        self.canvas.bind("<ButtonRelease-1>", self._on_release)
        self.root.bind("<Escape>", lambda _: self.root.destroy())

    def _on_press(self, event):
        self.start_x, self.start_y = event.x, event.y
        self.rect_id = self.canvas.create_rectangle(
            self.start_x, self.start_y, self.start_x, self.start_y, outline="#3B82F6", width=2
        )

    def _on_drag(self, event):
        if self.rect_id:
            self.canvas.coords(self.rect_id, self.start_x, self.start_y, event.x, event.y)

    def _on_release(self, event):
        x = min(self.start_x, event.x)
        y = min(self.start_y, event.y)
        w = max(20, abs(event.x - self.start_x))
        h = max(20, abs(event.y - self.start_y))
        self.root.destroy()
        self.on_selected({"x": int(x), "y": int(y), "width": int(w), "height": int(h)})


class PotionMonitorEngine:
    def __init__(self, cfg: dict, on_status):
        self.cfg = cfg
        self.on_status = on_status
        self.running = False
        self._thread: Optional[threading.Thread] = None
        self.ocr = RapidOCR() if HAS_RAPIDOCR else None
        self.camera = dxcam.create(output_color="BGR") if HAS_DXCAM else None
        self.life_cd_until = 0.0
        self.mana_cd_until = 0.0
        self.prev_frame: Optional[np.ndarray] = None

    def start(self):
        if self.running:
            return
        self.running = True
        self._thread = threading.Thread(target=self._loop, daemon=True)
        self._thread.start()

    def stop(self):
        self.running = False

    def _grab_roi(self, sct: mss.mss) -> Optional[np.ndarray]:
        roi = self.cfg["roi"]
        left, top = int(roi["x"]), int(roi["y"])
        width, height = max(16, int(roi["width"])), max(16, int(roi["height"]))
        if self.camera is not None:
            frame = self.camera.grab(region=(left, top, left + width, top + height))
            if frame is not None:
                return frame
        shot = sct.grab({"left": left, "top": top, "width": width, "height": height})
        return np.array(shot)[:, :, :3]

    def _trigger_async(self, rule: dict):
        delay_ms = sample_human_ms(rule["reactionDelayMinMs"], rule["reactionDelayMaxMs"])
        hold_ms = sample_human_ms(rule["keyHoldMinMs"], rule["keyHoldMaxMs"])
        time.sleep(delay_ms / 1000.0)
        if not self.running or not is_target_app_focused(self.cfg):
            return
        press_key_human(rule["key"], hold_ms)

    def _loop(self):
        with mss.mss() as sct:
            while self.running:
                poll_s = max(0.01, self.cfg["recognition"].get("pollIntervalMs", 25) / 1000.0)

                if not is_target_app_focused(self.cfg):
                    self.on_status("Pausiert — nicht im Vordergrund")
                    time.sleep(0.08)
                    continue

                frame = self._grab_roi(sct)
                if frame is None:
                    time.sleep(poll_s)
                    continue

                diff_thresh = float(self.cfg["recognition"].get("diffThreshold", 2.5))
                if self.prev_frame is not None and self.prev_frame.shape == frame.shape:
                    if float(np.mean(cv2.absdiff(frame, self.prev_frame))) < diff_thresh:
                        time.sleep(poll_s)
                        continue
                self.prev_frame = frame.copy()

                processed = preprocess_roi_for_ocr(
                    frame, self.cfg["recognition"].get("preprocessMode", "adaptive-contrast")
                )
                lines: List[str] = []
                if self.ocr is not None:
                    result, _ = self.ocr(processed)
                    if result:
                        lines = [entry[1] for entry in result]

                life, mana = parse_vitals(lines, self.cfg["recognition"])
                now = time.monotonic()

                life_rule = self.cfg["lifeRule"]
                if life_rule.get("enabled") and now >= self.life_cd_until and is_below_threshold(life, life_rule):
                    self.life_cd_until = now + (sample_human_ms(life_rule["cooldownMinMs"], life_rule["cooldownMaxMs"]) / 1000.0)
                    threading.Thread(target=self._trigger_async, args=(life_rule,), daemon=True).start()

                mana_rule = self.cfg["manaRule"]
                if mana_rule.get("enabled") and now >= self.mana_cd_until and is_below_threshold(mana, mana_rule):
                    self.mana_cd_until = now + (sample_human_ms(mana_rule["cooldownMinMs"], mana_rule["cooldownMaxMs"]) / 1000.0)
                    threading.Thread(target=self._trigger_async, args=(mana_rule,), daemon=True).start()

                hp_str = f"{life.current:.0f}" + (f"/{life.maximum:.0f}" if life.maximum else "") if life else "--"
                mp_str = f"{mana.current:.0f}" + (f"/{mana.maximum:.0f}" if mana.maximum else "") if mana else "--"
                self.on_status(f"Aktiv — Life {hp_str} | Mana {mp_str}")
                time.sleep(poll_s)


class VialGuardDesktopApp(ctk.CTk):
    def __init__(self):
        super().__init__()
        ctk.set_appearance_mode("dark")
        self.title(f"VialGuard v{APP_VERSION}")
        self.geometry("540x670")
        self.configure(fg_color="#0B0D11")

        self.cfg = load_config()
        self.engine = PotionMonitorEngine(self.cfg, self._update_status)
        self.updater = GitHubAutoUpdater(self.cfg)
        self._build_ui()

    def _build_ui(self):
        header = ctk.CTkFrame(self, fg_color="transparent")
        header.pack(fill="x", padx=24, pady=(20, 10))
        ctk.CTkLabel(header, text=f"VialGuard v{APP_VERSION}", font=("Segoe UI", 19, "bold"), text_color="#F1F4F8").pack(side="left")
        self.status_lbl = ctk.CTkLabel(header, text="Bereit", font=("Segoe UI", 12), text_color="#94A0B4")
        self.status_lbl.pack(side="right")

        form = ctk.CTkFrame(self, fg_color="#12151C", corner_radius=12, border_width=1, border_color="#232936")
        form.pack(fill="both", expand=True, padx=24, pady=8)

        self.proc_entry = self._add_row(form, "Ziel-Prozess (.exe)", self.cfg["targetProcess"])
        self.hp_thresh = self._add_row(form, "Heiltrank Schwellwert", str(self.cfg["lifeRule"]["thresholdValue"]))
        self.hp_key = self._add_row(form, "Heiltrank Taste", self.cfg["lifeRule"]["key"])
        self.hp_cd = self._add_row(
            form,
            "Heiltrank Cooldown (Min-Max ms)",
            f"{self.cfg['lifeRule']['cooldownMinMs']}-{self.cfg['lifeRule']['cooldownMaxMs']}",
        )
        self.mp_thresh = self._add_row(form, "Manatrank Schwellwert", str(self.cfg["manaRule"]["thresholdValue"]))
        self.mp_key = self._add_row(form, "Manatrank Taste", self.cfg["manaRule"]["key"])
        self.mp_cd = self._add_row(
            form,
            "Manatrank Cooldown (Min-Max ms)",
            f"{self.cfg['manaRule']['cooldownMinMs']}-{self.cfg['manaRule']['cooldownMaxMs']}",
        )
        self.repo_entry = self._add_row(form, "GitHub Repo (Updater)", self.cfg["updater"]["githubRepo"])

        roi = self.cfg["roi"]
        self.roi_lbl = ctk.CTkLabel(
            form,
            text=f"Lesefenster (ROI): X={roi['x']}  Y={roi['y']}  B={roi['width']}  H={roi['height']}",
            font=("Consolas", 12),
            text_color="#94A0B4",
        )
        self.roi_lbl.pack(anchor="w", padx=18, pady=(14, 12))

        btns = ctk.CTkFrame(self, fg_color="transparent")
        btns.pack(fill="x", padx=24, pady=(8, 8))
        ctk.CTkButton(btns, text="Lesefenster definieren", fg_color="#1A1E28", hover_color="#252B3A", command=self._select_roi).pack(side="left", expand=True, fill="x", padx=(0, 6))
        ctk.CTkButton(btns, text="GitHub Update", fg_color="#1A1E28", hover_color="#252B3A", command=self._run_update).pack(side="left", expand=True, fill="x", padx=6)
        self.toggle_btn = ctk.CTkButton(btns, text="Starten", fg_color="#2563EB", hover_color="#1D4ED8", command=self._toggle_engine)
        self.toggle_btn.pack(side="right", expand=True, fill="x", padx=(6, 0))

    def _add_row(self, parent, label: str, value: str) -> ctk.CTkEntry:
        row = ctk.CTkFrame(parent, fg_color="transparent")
        row.pack(fill="x", padx=18, pady=(11, 0))
        ctk.CTkLabel(row, text=label, font=("Segoe UI", 12), text_color="#CBD5E1").pack(side="left")
        entry = ctk.CTkEntry(row, width=196, fg_color="#0B0D11", border_color="#262D3D")
        entry.insert(0, value)
        entry.pack(side="right")
        return entry

    def _sync_form_to_config(self):
        self.cfg["targetProcess"] = self.proc_entry.get().strip()
        self.cfg["lifeRule"]["thresholdValue"] = float(self.hp_thresh.get() or 50)
        self.cfg["lifeRule"]["key"] = self.hp_key.get().strip() or "1"
        self.cfg["manaRule"]["thresholdValue"] = float(self.mp_thresh.get() or 35)
        self.cfg["manaRule"]["key"] = self.mp_key.get().strip() or "2"
        self.cfg["updater"]["githubRepo"] = self.repo_entry.get().strip()
        for entry, rule in ((self.hp_cd, self.cfg["lifeRule"]), (self.mp_cd, self.cfg["manaRule"])):
            parts = entry.get().split("-")
            if len(parts) == 2:
                rule["cooldownMinMs"] = int(parts[0].strip())
                rule["cooldownMaxMs"] = int(parts[1].strip())
        save_config(self.cfg)

    def _select_roi(self):
        def on_roi(rect):
            self.cfg["roi"] = rect
            save_config(self.cfg)
            self.roi_lbl.configure(text=f"Lesefenster (ROI): X={rect['x']}  Y={rect['y']}  B={rect['width']}  H={rect['height']}")
        ROISelectorOverlay(on_roi)

    def _run_update(self):
        self._sync_form_to_config()
        self.updater.cfg = self.cfg
        threading.Thread(target=self.updater.check_and_apply, args=(self._update_status,), daemon=True).start()

    def _toggle_engine(self):
        if self.engine.running:
            self.engine.stop()
            self.toggle_btn.configure(text="Starten", fg_color="#2563EB")
            self._update_status("Gestoppt")
        else:
            self._sync_form_to_config()
            self.engine.cfg = self.cfg
            self.engine.start()
            self.toggle_btn.configure(text="Stoppen", fg_color="#DC2626")

    def _update_status(self, message: str):
        self.after(0, lambda: self.status_lbl.configure(text=message))


if __name__ == "__main__":
    app = VialGuardDesktopApp()
    app.mainloop()
`;

  return {
    pythonApp,
    configJson,
    buildExeBat,
    githubWorkflowYml,
    requirementsTxt,
  };
}
