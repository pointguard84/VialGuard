//go:build windows

package main

import (
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	idEditProc     = 101
	idEditTitle    = 102
	idEditHpThresh = 103
	idEditHpKey    = 104
	idEditHpCd     = 105
	idEditMpThresh = 106
	idEditMpKey    = 107
	idEditMpCd     = 108
	idEditStopKey  = 109
	idChkFocus     = 110
	idBtnROI       = 201
	idBtnUpdate    = 202
	idBtnToggle    = 203

	wmUpdateStatus = WM_APP + 1
	wmSyncStopped  = WM_APP + 2
)

type desktopApp struct {
	hInstance uintptr
	hwnd      uintptr

	fontRegular uintptr
	fontBold    uintptr
	fontMono    uintptr
	brushBg     uintptr
	brushCard   uintptr
	brushInput  uintptr

	lblStatus    uintptr
	lblRoi       uintptr
	editProc     uintptr
	editTitle    uintptr
	editHpThresh uintptr
	editHpKey    uintptr
	editHpCd     uintptr
	editMpThresh uintptr
	editMpKey    uintptr
	editMpCd     uintptr
	editStopKey  uintptr
	chkFocus     uintptr
	btnROI       uintptr
	btnUpdate    uintptr
	btnToggle    uintptr

	cfgMu       sync.RWMutex
	cfg         AppConfig
	running     atomic.Bool
	statusMu    sync.Mutex
	statusText  string
}

var app *desktopApp

func main() {
	procSetProcessDPIAware.Call()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	cfg := LoadConfig()

	app = &desktopApp{
		hInstance:  hInst,
		cfg:        cfg,
		statusText: "Bereit",
	}

	app.fontRegular = createUIFont("Segoe UI", 16, 400)
	app.fontBold = createUIFont("Segoe UI", 22, 600)
	app.fontMono = createUIFont("Consolas", 15, 400)
	app.brushBg, _, _ = procCreateSolidBrush.Call(rgb(11, 13, 17))
	app.brushCard, _, _ = procCreateSolidBrush.Call(rgb(18, 21, 28))
	app.brushInput, _, _ = procCreateSolidBrush.Call(rgb(14, 17, 23))

	defer procDeleteObject.Call(app.fontRegular)
	defer procDeleteObject.Call(app.fontBold)
	defer procDeleteObject.Call(app.fontMono)
	defer procDeleteObject.Call(app.brushBg)
	defer procDeleteObject.Call(app.brushCard)
	defer procDeleteObject.Call(app.brushInput)

	className := utf16Ptr("VialGuardMainWindow")
	arrowCursor, _, _ := procLoadCursorW.Call(0, IDC_ARROW)
	wc := WNDCLASSEXW{
		CbSize:        uint32(unsafe.Sizeof(WNDCLASSEXW{})),
		LpfnWndProc:   syscall.NewCallback(mainWndProc),
		HInstance:     hInst,
		HCursor:       arrowCursor,
		HbrBackground: app.brushBg,
		LpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	winTitle := fmt.Sprintf("VialGuard v%s", strings.TrimLeft(cfg.Updater.CurrentVersion, "vV"))
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(utf16Ptr(winTitle))),
		WS_OVERLAPPED|WS_CAPTION|WS_SYSMENU|WS_MINIMIZEBOX|WS_VISIBLE,
		180, 120, 560, 585,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return
	}
	app.hwnd = hwnd

	// Enable Windows 10/11 native dark title bar
	var darkMode int32 = 1
	procDwmSetWindowAttribute.Call(hwnd, DWMWA_USE_IMMERSIVE_DARK_MODE, uintptr(unsafe.Pointer(&darkMode)), 4)

	app.buildControls(hwnd)
	procShowWindow.Call(hwnd, SW_SHOW)
	procUpdateWindow.Call(hwnd)

	var m MSG
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func createUIFont(name string, height int32, weight int32) uintptr {
	f, _, _ := procCreateFontW.Call(
		uintptr(-height),
		0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(utf16Ptr(name))),
	)
	return f
}

func (a *desktopApp) createStatic(parent uintptr, text string, x, y, w, h int32, font uintptr) uintptr {
	ctrl, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr("STATIC"))),
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		WS_CHILD|WS_VISIBLE,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent, 0, a.hInstance, 0,
	)
	procSendMessageW.Call(ctrl, WM_SETFONT, font, 1)
	return ctrl
}

func (a *desktopApp) createEdit(parent uintptr, text string, x, y, w, h int32, id uintptr) uintptr {
	ctrl, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr("EDIT"))),
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		WS_CHILD|WS_VISIBLE|WS_TABSTOP|WS_BORDER|ES_AUTOHSCROLL,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent, id, a.hInstance, 0,
	)
	procSendMessageW.Call(ctrl, WM_SETFONT, a.fontMono, 1)
	return ctrl
}

func (a *desktopApp) createButton(parent uintptr, text string, x, y, w, h int32, id uintptr) uintptr {
	ctrl, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr("BUTTON"))),
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		WS_CHILD|WS_VISIBLE|WS_TABSTOP|BS_PUSHBUTTON,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent, id, a.hInstance, 0,
	)
	procSendMessageW.Call(ctrl, WM_SETFONT, a.fontRegular, 1)
	return ctrl
}

func (a *desktopApp) buildControls(hwnd uintptr) {
	cfg := a.getConfig()

	a.createStatic(hwnd, fmt.Sprintf("VialGuard v%s", strings.TrimLeft(cfg.Updater.CurrentVersion, "vV")), 24, 18, 220, 28, a.fontBold)
	a.lblStatus = a.createStatic(hwnd, "Bereit", 240, 23, 290, 22, a.fontRegular)

	y := int32(64)
	rowStep := int32(38)
	addRow := func(label, val string, id uintptr) uintptr {
		a.createStatic(hwnd, label, 24, y+4, 250, 22, a.fontRegular)
		ed := a.createEdit(hwnd, val, 290, y, 240, 26, id)
		y += rowStep
		return ed
	}

	a.editProc = addRow("Ziel-Prozess (.exe)", cfg.TargetProcess, idEditProc)
	a.editTitle = addRow("Fenstertitel (optional)", cfg.TargetWindowTitle, idEditTitle)
	a.editHpThresh = addRow(fmt.Sprintf("Heiltrank Schwellwert (%s)", thresholdUnit(cfg.LifeRule.ThresholdMode)), strconv.FormatFloat(cfg.LifeRule.ThresholdValue, 'f', -1, 64), idEditHpThresh)
	a.editHpKey = addRow("Heiltrank Taste", cfg.LifeRule.Key, idEditHpKey)
	a.editHpCd = addRow("Heiltrank Cooldown (Min-Max ms)", fmt.Sprintf("%d-%d", cfg.LifeRule.CooldownMinMs, cfg.LifeRule.CooldownMaxMs), idEditHpCd)
	a.editMpThresh = addRow(fmt.Sprintf("Manatrank Schwellwert (%s)", thresholdUnit(cfg.ManaRule.ThresholdMode)), strconv.FormatFloat(cfg.ManaRule.ThresholdValue, 'f', -1, 64), idEditMpThresh)
	a.editMpKey = addRow("Manatrank Taste", cfg.ManaRule.Key, idEditMpKey)
	a.editMpCd = addRow("Manatrank Cooldown (Min-Max ms)", fmt.Sprintf("%d-%d", cfg.ManaRule.CooldownMinMs, cfg.ManaRule.CooldownMaxMs), idEditMpCd)
	a.editStopKey = addRow("Not-Aus Taste (Global)", cfg.EmergencyStopKey, idEditStopKey)

	a.chkFocus, _, _ = procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr("BUTTON"))),
		uintptr(unsafe.Pointer(utf16Ptr("Sofort automatisch pausieren bei Fokusverlust"))),
		WS_CHILD|WS_VISIBLE|WS_TABSTOP|BS_AUTOCHECKBOX,
		24, uintptr(y+4), 460, 24,
		hwnd, idChkFocus, a.hInstance, 0,
	)
	procSendMessageW.Call(a.chkFocus, WM_SETFONT, a.fontRegular, 1)
	if cfg.PauseOnFocusLoss {
		procSendMessageW.Call(a.chkFocus, BM_SETCHECK, BST_CHECKED, 0)
	}
	y += 38

	a.lblRoi = a.createStatic(
		hwnd,
		fmt.Sprintf("Lesefenster (ROI): X=%d  Y=%d  B=%d  H=%d", cfg.ROI.X, cfg.ROI.Y, cfg.ROI.Width, cfg.ROI.Height),
		24, y, 506, 22, a.fontMono,
	)
	y += 36

	a.btnROI = a.createButton(hwnd, "Lesefenster definieren", 24, y, 162, 36, idBtnROI)
	a.btnUpdate = a.createButton(hwnd, "Nach Updates suchen", 196, y, 162, 36, idBtnUpdate)
	a.btnToggle = a.createButton(hwnd, "Starten", 368, y, 162, 36, idBtnToggle)
}

func thresholdUnit(mode string) string {
	if mode == "absolute" {
		return "Wert"
	}
	return "%"
}

func (a *desktopApp) getConfig() AppConfig {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.cfg
}

func (a *desktopApp) setStatus(msg string) {
	a.statusMu.Lock()
	a.statusText = msg
	a.statusMu.Unlock()
	if a.hwnd != 0 {
		procPostMessageW.Call(a.hwnd, wmUpdateStatus, 0, 0)
	}
}

func (a *desktopApp) syncFormToConfig() AppConfig {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()

	a.cfg.TargetProcess = strings.TrimSpace(getWindowText(a.editProc))
	a.cfg.TargetWindowTitle = strings.TrimSpace(getWindowText(a.editTitle))
	if v, err := strconv.ParseFloat(strings.TrimSpace(getWindowText(a.editHpThresh)), 64); err == nil {
		a.cfg.LifeRule.ThresholdValue = v
	}
	if k := strings.TrimSpace(getWindowText(a.editHpKey)); k != "" {
		a.cfg.LifeRule.Key = k
	}
	parseRange(getWindowText(a.editHpCd), &a.cfg.LifeRule.CooldownMinMs, &a.cfg.LifeRule.CooldownMaxMs)

	if v, err := strconv.ParseFloat(strings.TrimSpace(getWindowText(a.editMpThresh)), 64); err == nil {
		a.cfg.ManaRule.ThresholdValue = v
	}
	if k := strings.TrimSpace(getWindowText(a.editMpKey)); k != "" {
		a.cfg.ManaRule.Key = k
	}
	parseRange(getWindowText(a.editMpCd), &a.cfg.ManaRule.CooldownMinMs, &a.cfg.ManaRule.CooldownMaxMs)

	if sk := strings.TrimSpace(getWindowText(a.editStopKey)); sk != "" {
		a.cfg.EmergencyStopKey = sk
	}
	chk, _, _ := procSendMessageW.Call(a.chkFocus, BM_GETCHECK, 0, 0)
	a.cfg.PauseOnFocusLoss = chk == BST_CHECKED

	_ = SaveConfig(a.cfg)
	return a.cfg
}

func parseRange(raw string, minOut, maxOut *int) {
	parts := strings.Split(raw, "-")
	if len(parts) != 2 {
		return
	}
	a, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	b, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 == nil && err2 == nil && a >= 0 && b >= 0 {
		*minOut = minInt(a, b)
		*maxOut = maxInt(a, b)
	}
}

func (a *desktopApp) toggleMonitor() {
	if a.running.Load() {
		a.running.Store(false)
		setWindowText(a.btnToggle, "Starten")
		a.setStatus("Gestoppt")
		return
	}
	a.syncFormToConfig()
	a.running.Store(true)
	setWindowText(a.btnToggle, "Stoppen")
	a.setStatus("Ueberwachung gestartet...")
	go a.monitorLoop()
}

func (a *desktopApp) monitorLoop() {
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	var prevFrame []byte
	var lifeCdUntil time.Time
	var manaCdUntil time.Time

	for a.running.Load() {
		cfg := a.getConfig()
		pollMs := cfg.Recognition.PollIntervalMs
		if pollMs < 12 {
			pollMs = 25
		}

		// Global emergency stop key check
		if cfg.EmergencyStopKey != "" && IsVirtualKeyPressed(cfg.EmergencyStopKey) {
			a.running.Store(false)
			a.setStatus("Not-Aus ausgeloest")
			procPostMessageW.Call(a.hwnd, wmSyncStopped, 0, 0)
			return
		}

		// Instant auto-pause when chosen app is not in foreground
		if !IsTargetAppFocused(cfg) {
			a.setStatus("Pausiert — Ziel-App nicht im Vordergrund")
			time.Sleep(75 * time.Millisecond)
			continue
		}

		frame := GrabROIBGRA(cfg.ROI)
		if frame == nil {
			time.Sleep(time.Duration(pollMs) * time.Millisecond)
			continue
		}

		// Pixel-diff skip gate -> near-0% CPU when unchanged, instant reaction on change
		diff := ComputeRegionDiffScore(prevFrame, frame)
		if prevFrame != nil && diff < cfg.Recognition.DiffThreshold {
			time.Sleep(time.Duration(pollMs) * time.Millisecond)
			continue
		}
		prevFrame = frame

		vitals := RecognizeVitalsFromBGRA(frame, cfg.ROI.Width, cfg.ROI.Height, cfg.Recognition)
		now := time.Now()

		if EvaluateThreshold(vitals.Life, cfg.LifeRule) && now.After(lifeCdUntil) {
			cdMs := SampleTruncatedGaussian(float64(cfg.LifeRule.CooldownMinMs), float64(cfg.LifeRule.CooldownMaxMs), rng)
			lifeCdUntil = now.Add(time.Duration(cdMs) * time.Millisecond)
			delayMs := SampleTruncatedGaussian(float64(cfg.LifeRule.ReactionDelayMinMs), float64(cfg.LifeRule.ReactionDelayMaxMs), rng)
			holdMs := SampleTruncatedGaussian(float64(cfg.LifeRule.KeyHoldMinMs), float64(cfg.LifeRule.KeyHoldMaxMs), rng)
			go a.triggerHumanKey(cfg.LifeRule.Key, delayMs, holdMs)
		}

		if EvaluateThreshold(vitals.Mana, cfg.ManaRule) && now.After(manaCdUntil) {
			cdMs := SampleTruncatedGaussian(float64(cfg.ManaRule.CooldownMinMs), float64(cfg.ManaRule.CooldownMaxMs), rng)
			manaCdUntil = now.Add(time.Duration(cdMs) * time.Millisecond)
			delayMs := SampleTruncatedGaussian(float64(cfg.ManaRule.ReactionDelayMinMs), float64(cfg.ManaRule.ReactionDelayMaxMs), rng)
			holdMs := SampleTruncatedGaussian(float64(cfg.ManaRule.KeyHoldMinMs), float64(cfg.ManaRule.KeyHoldMaxMs), rng)
			go a.triggerHumanKey(cfg.ManaRule.Key, delayMs, holdMs)
		}

		hpStr := formatVital(vitals.Life)
		mpStr := formatVital(vitals.Mana)
		a.setStatus(fmt.Sprintf("Aktiv — Life %s | Mana %s", hpStr, mpStr))

		time.Sleep(time.Duration(pollMs) * time.Millisecond)
	}
}

func (a *desktopApp) triggerHumanKey(key string, delayMs, holdMs float64) {
	if delayMs > 0 {
		time.Sleep(time.Duration(delayMs) * time.Millisecond)
	}
	if !a.running.Load() || !IsTargetAppFocused(a.getConfig()) {
		return
	}
	SendKeyHuman(key, holdMs)
}

func formatVital(r *VitalReading) string {
	if r == nil {
		return "--"
	}
	if r.HasMax {
		return fmt.Sprintf("%.0f/%.0f", r.Current, r.Max)
	}
	return fmt.Sprintf("%.0f", r.Current)
}

func mainWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_CTLCOLORSTATIC:
		procSetTextColor.Call(wParam, rgb(226, 232, 240))
		procSetBkColor.Call(wParam, rgb(11, 13, 17))
		procSetBkMode.Call(wParam, TRANSPARENT)
		return app.brushBg
	case WM_CTLCOLOREDIT:
		procSetTextColor.Call(wParam, rgb(241, 244, 248))
		procSetBkColor.Call(wParam, rgb(14, 17, 23))
		return app.brushInput
	case WM_CTLCOLORBTN:
		procSetTextColor.Call(wParam, rgb(241, 244, 248))
		procSetBkColor.Call(wParam, rgb(11, 13, 17))
		return app.brushBg
	case wmUpdateStatus:
		app.statusMu.Lock()
		txt := app.statusText
		app.statusMu.Unlock()
		setWindowText(app.lblStatus, txt)
		return 0
	case wmSyncStopped:
		setWindowText(app.btnToggle, "Starten")
		return 0
	case WM_COMMAND:
		id := wParam & 0xFFFF
		switch id {
		case idBtnROI:
			rect, ok := RunROISelectorOverlay(app.hInstance)
			if ok {
				app.cfgMu.Lock()
				app.cfg.ROI = rect
				_ = SaveConfig(app.cfg)
				app.cfgMu.Unlock()
				setWindowText(app.lblRoi, fmt.Sprintf("Lesefenster (ROI): X=%d  Y=%d  B=%d  H=%d", rect.X, rect.Y, rect.Width, rect.Height))
				app.setStatus("Lesefenster aktualisiert")
			}
		case idBtnUpdate:
			cfg := app.syncFormToConfig()
			go CheckAndApplyUpdate(&cfg, app.setStatus)
		case idBtnToggle:
			app.toggleMonitor()
		}
		return 0
	case WM_CLOSE:
		app.running.Store(false)
		app.syncFormToConfig()
		procDestroyWindow.Call(hwnd)
		return 0
	case WM_DESTROY:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}
