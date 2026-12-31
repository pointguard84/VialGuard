//go:build windows

package main

import (
	"fmt"
	"math"
	"math/rand"
	"runtime"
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
	idBtnLifeROI   = 201
	idBtnManaROI   = 202
	idBtnUpdate    = 203
	idBtnToggle    = 204

	wmUpdateStatus = WM_APP + 1
	wmSyncStopped  = WM_APP + 2
	wmUpdateDone   = WM_APP + 3
)

type desktopApp struct {
	hInstance uintptr
	hwnd      uintptr
	dpiScale  float64

	fontRegular  uintptr
	fontSemiBold uintptr
	fontTitle    uintptr
	fontMono     uintptr

	brushBg           uintptr
	brushCard         uintptr
	brushInput        uintptr
	brushBtnSec       uintptr
	brushBtnSecDown   uintptr
	brushBtnLife      uintptr
	brushBtnLifeDown  uintptr
	brushBtnMana      uintptr
	brushBtnManaDown  uintptr
	brushBtnBlue      uintptr
	brushBtnBlueDown  uintptr
	brushBtnRed       uintptr
	brushBtnRedDown   uintptr

	penCardBorder  uintptr
	penInputBorder uintptr
	penBtnBorder   uintptr
	penLifeBorder  uintptr
	penManaBorder  uintptr

	cardRect   RECT
	inputRects []RECT

	headerControls map[uintptr]bool
	mutedControls  map[uintptr]bool

	lblTitle     uintptr
	lblStatus    uintptr
	lblLifeRoi   uintptr
	lblManaRoi   uintptr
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
	btnLifeROI   uintptr
	btnManaROI   uintptr
	btnUpdate    uintptr
	btnToggle    uintptr

	cfgMu           sync.RWMutex
	cfg             AppConfig
	roiEpoch        atomic.Int64
	running         atomic.Bool
	updating        atomic.Bool
	statusHoldUntil atomic.Int64
	statusMu        sync.Mutex
	statusText      string
}

var app *desktopApp

func (a *desktopApp) sc(px int) int32 {
	return int32(math.Round(float64(px) * a.dpiScale))
}

func main() {
	// CRITICAL: Win32 window message queues are strictly OS-thread-affine.
	// Without LockOSThread, Go migrates main() across OS threads causing instant "Keine Rückmeldung" hangs!
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	procSetProcessDPIAware.Call()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	cfg := LoadConfig()

	app = &desktopApp{
		hInstance:      hInst,
		dpiScale:       getSystemDPIScale(),
		cfg:            cfg,
		statusText:     "Bereit",
		headerControls: make(map[uintptr]bool),
		mutedControls:  make(map[uintptr]bool),
	}

	app.fontRegular = createUIFont("Segoe UI", app.sc(15), 400)
	app.fontSemiBold = createUIFont("Segoe UI", app.sc(15), 600)
	app.fontTitle = createUIFont("Segoe UI", app.sc(22), 600)
	app.fontMono = createUIFont("Consolas", app.sc(13), 400)

	app.brushBg, _, _ = procCreateSolidBrush.Call(rgb(11, 13, 17))
	app.brushCard, _, _ = procCreateSolidBrush.Call(rgb(18, 21, 28))
	app.brushInput, _, _ = procCreateSolidBrush.Call(rgb(11, 13, 17))
	app.brushBtnSec, _, _ = procCreateSolidBrush.Call(rgb(26, 31, 42))
	app.brushBtnSecDown, _, _ = procCreateSolidBrush.Call(rgb(36, 43, 58))
	app.brushBtnLife, _, _ = procCreateSolidBrush.Call(rgb(42, 22, 27))
	app.brushBtnLifeDown, _, _ = procCreateSolidBrush.Call(rgb(58, 28, 34))
	app.brushBtnMana, _, _ = procCreateSolidBrush.Call(rgb(21, 33, 56))
	app.brushBtnManaDown, _, _ = procCreateSolidBrush.Call(rgb(29, 46, 78))
	app.brushBtnBlue, _, _ = procCreateSolidBrush.Call(rgb(37, 99, 235))
	app.brushBtnBlueDown, _, _ = procCreateSolidBrush.Call(rgb(29, 78, 216))
	app.brushBtnRed, _, _ = procCreateSolidBrush.Call(rgb(220, 38, 38))
	app.brushBtnRedDown, _, _ = procCreateSolidBrush.Call(rgb(185, 28, 28))

	app.penCardBorder, _, _ = procCreatePen.Call(PS_SOLID, 1, rgb(36, 43, 56))
	app.penInputBorder, _, _ = procCreatePen.Call(PS_SOLID, 1, rgb(48, 58, 76))
	app.penBtnBorder, _, _ = procCreatePen.Call(PS_SOLID, 1, rgb(52, 63, 82))
	app.penLifeBorder, _, _ = procCreatePen.Call(PS_SOLID, 1, rgb(185, 58, 68))
	app.penManaBorder, _, _ = procCreatePen.Call(PS_SOLID, 1, rgb(59, 130, 246))

	defer procDeleteObject.Call(app.fontRegular)
	defer procDeleteObject.Call(app.fontSemiBold)
	defer procDeleteObject.Call(app.fontTitle)
	defer procDeleteObject.Call(app.fontMono)
	defer procDeleteObject.Call(app.brushBg)
	defer procDeleteObject.Call(app.brushCard)
	defer procDeleteObject.Call(app.brushInput)
	defer procDeleteObject.Call(app.brushBtnSec)
	defer procDeleteObject.Call(app.brushBtnSecDown)
	defer procDeleteObject.Call(app.brushBtnLife)
	defer procDeleteObject.Call(app.brushBtnLifeDown)
	defer procDeleteObject.Call(app.brushBtnMana)
	defer procDeleteObject.Call(app.brushBtnManaDown)
	defer procDeleteObject.Call(app.brushBtnBlue)
	defer procDeleteObject.Call(app.brushBtnBlueDown)
	defer procDeleteObject.Call(app.brushBtnRed)
	defer procDeleteObject.Call(app.brushBtnRedDown)
	defer procDeleteObject.Call(app.penCardBorder)
	defer procDeleteObject.Call(app.penInputBorder)
	defer procDeleteObject.Call(app.penBtnBorder)
	defer procDeleteObject.Call(app.penLifeBorder)
	defer procDeleteObject.Call(app.penManaBorder)

	bigIcon, smallIcon := LoadEmbeddedAppIcons(hInst)

	className := utf16Ptr("VialGuardMainWindow")
	arrowCursor, _, _ := procLoadCursorW.Call(0, IDC_ARROW)
	wc := WNDCLASSEXW{
		CbSize:        uint32(unsafe.Sizeof(WNDCLASSEXW{})),
		LpfnWndProc:   syscall.NewCallback(mainWndProc),
		HInstance:     hInst,
		HIcon:         bigIcon,
		HIconSm:       smallIcon,
		HCursor:       arrowCursor,
		HbrBackground: app.brushBg,
		LpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	winW := app.sc(620)
	winH := app.sc(682)
	scrW, _, _ := procGetSystemMetrics.Call(SM_CXSCREEN)
	scrH, _, _ := procGetSystemMetrics.Call(SM_CYSCREEN)
	posX := maxInt(40, (int(scrW)-int(winW))/2)
	posY := maxInt(40, (int(scrH)-int(winH))/2)

	winTitle := fmt.Sprintf("VialGuard v%s", strings.TrimLeft(cfg.Updater.CurrentVersion, "vV"))
	hwnd, _, _ := procCreateWindowExW.Call(
		WS_EX_CONTROLPARENT,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(utf16Ptr(winTitle))),
		WS_OVERLAPPED|WS_CAPTION|WS_SYSMENU|WS_MINIMIZEBOX|WS_CLIPCHILDREN,
		uintptr(posX), uintptr(posY), uintptr(winW), uintptr(winH),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return
	}
	app.hwnd = hwnd

	if bigIcon != 0 {
		procSendMessageW.Call(hwnd, WM_SETICON, ICON_BIG, bigIcon)
	}
	if smallIcon != 0 {
		procSendMessageW.Call(hwnd, WM_SETICON, ICON_SMALL, smallIcon)
	}

	// Enable native dark title bar on Windows 10 & Windows 11
	var darkMode int32 = 1
	hr, _, _ := procDwmSetWindowAttribute.Call(hwnd, DWMWA_USE_IMMERSIVE_DARK_MODE, uintptr(unsafe.Pointer(&darkMode)), 4)
	if hr != 0 {
		procDwmSetWindowAttribute.Call(hwnd, DWMWA_USE_IMMERSIVE_DARK_MODE_OLD, uintptr(unsafe.Pointer(&darkMode)), 4)
	}
	procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOZORDER|SWP_FRAMECHANGED)

	app.buildControls(hwnd)
	procShowWindow.Call(hwnd, SW_SHOW)
	procUpdateWindow.Call(hwnd)

	var m MSG
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		isDlg, _, _ := procIsDialogMessageW.Call(hwnd, uintptr(unsafe.Pointer(&m)))
		if isDlg == 0 {
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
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

func (a *desktopApp) createStatic(parent uintptr, text string, x, y, w, h int32, font uintptr, extraStyle uintptr) uintptr {
	ctrl, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr("STATIC"))),
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		WS_CHILD|WS_VISIBLE|extraStyle,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent, 0, a.hInstance, 0,
	)
	procSendMessageW.Call(ctrl, WM_SETFONT, font, 1)
	return ctrl
}

func (a *desktopApp) createEdit(parent uintptr, text string, x, y, w, h int32, id uintptr) uintptr {
	padX := a.sc(7)
	padY := a.sc(5)
	ctrl, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr("EDIT"))),
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		WS_CHILD|WS_VISIBLE|WS_TABSTOP|ES_AUTOHSCROLL,
		uintptr(x+padX), uintptr(y+padY), uintptr(w-padX*2), uintptr(h-padY*2),
		parent, id, a.hInstance, 0,
	)
	procSendMessageW.Call(ctrl, WM_SETFONT, a.fontMono, 1)
	a.inputRects = append(a.inputRects, RECT{Left: x, Top: y, Right: x + w, Bottom: y + h})
	return ctrl
}

func (a *desktopApp) createOwnerDrawButton(parent uintptr, text string, x, y, w, h int32, id uintptr) uintptr {
	ctrl, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr("BUTTON"))),
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		WS_CHILD|WS_VISIBLE|WS_TABSTOP|BS_OWNERDRAW,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent, id, a.hInstance, 0,
	)
	procSendMessageW.Call(ctrl, WM_SETFONT, a.fontSemiBold, 1)
	return ctrl
}

func formatLifeRoiText(r RoiRect) string {
	return fmt.Sprintf("Life-Fenster:   X=%d   Y=%d   B=%d   H=%d", r.X, r.Y, r.Width, r.Height)
}

func formatManaRoiText(r RoiRect) string {
	return fmt.Sprintf("Mana-Fenster:   X=%d   Y=%d   B=%d   H=%d", r.X, r.Y, r.Width, r.Height)
}

func (a *desktopApp) buildControls(hwnd uintptr) {
	cfg := a.getConfig()

	// Top header bar
	a.lblTitle = a.createStatic(hwnd, fmt.Sprintf("VialGuard v%s", strings.TrimLeft(cfg.Updater.CurrentVersion, "vV")), a.sc(24), a.sc(18), a.sc(210), a.sc(28), a.fontTitle, 0)
	a.headerControls[a.lblTitle] = true

	a.lblStatus = a.createStatic(hwnd, "Bereit", a.sc(240), a.sc(24), a.sc(340), a.sc(22), a.fontRegular, SS_RIGHT)
	a.headerControls[a.lblStatus] = true
	a.mutedControls[a.lblStatus] = true

	// Elevated dark card area
	a.cardRect = RECT{
		Left:   a.sc(24),
		Top:    a.sc(58),
		Right:  a.sc(580),
		Bottom: a.sc(524),
	}

	y := 74
	rowStep := 38
	addRow := func(label, val string, id uintptr) uintptr {
		a.createStatic(hwnd, label, a.sc(42), a.sc(y+5), a.sc(274), a.sc(22), a.fontRegular, 0)
		ed := a.createEdit(hwnd, val, a.sc(324), a.sc(y), a.sc(238), a.sc(30), id)
		y += rowStep
		return ed
	}

	a.editProc = addRow("Ziel-Prozess (.exe)", cfg.TargetProcess, idEditProc)
	a.editTitle = addRow("Fenstertitel (optional)", cfg.TargetWindowTitle, idEditTitle)
	a.editHpThresh = addRow(fmt.Sprintf("Heiltrank Schwellwert (%s)", thresholdUnit(cfg.LifeRule.ThresholdMode)), strconv.FormatFloat(cfg.LifeRule.ThresholdValue, 'f', -1, 64), idEditHpThresh)
	a.editHpKey = addRow("Heiltrank Taste", cfg.LifeRule.Key, idEditHpKey)
	a.editHpCd = addRow("Heiltrank Min-Delay (+0–100 ms)", strconv.Itoa(cfg.LifeRule.CooldownMinMs), idEditHpCd)
	a.editMpThresh = addRow(fmt.Sprintf("Manatrank Schwellwert (%s)", thresholdUnit(cfg.ManaRule.ThresholdMode)), strconv.FormatFloat(cfg.ManaRule.ThresholdValue, 'f', -1, 64), idEditMpThresh)
	a.editMpKey = addRow("Manatrank Taste", cfg.ManaRule.Key, idEditMpKey)
	a.editMpCd = addRow("Manatrank Min-Delay (+0–100 ms)", strconv.Itoa(cfg.ManaRule.CooldownMinMs), idEditMpCd)
	a.editStopKey = addRow("Not-Aus Taste (Global)", cfg.EmergencyStopKey, idEditStopKey)

	a.chkFocus, _, _ = procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr("BUTTON"))),
		uintptr(unsafe.Pointer(utf16Ptr("Sofort automatisch pausieren bei Fokusverlust"))),
		WS_CHILD|WS_VISIBLE|WS_TABSTOP|BS_AUTOCHECKBOX,
		uintptr(a.sc(42)), uintptr(a.sc(y+6)), uintptr(a.sc(510)), uintptr(a.sc(24)),
		hwnd, idChkFocus, a.hInstance, 0,
	)
	procSendMessageW.Call(a.chkFocus, WM_SETFONT, a.fontRegular, 1)
	if cfg.PauseOnFocusLoss {
		procSendMessageW.Call(a.chkFocus, BM_SETCHECK, BST_CHECKED, 0)
	}
	y += 38

	a.lblLifeRoi = a.createStatic(hwnd, formatLifeRoiText(cfg.LifeROI), a.sc(42), a.sc(y), a.sc(516), a.sc(20), a.fontMono, 0)
	a.mutedControls[a.lblLifeRoi] = true
	y += 24

	a.lblManaRoi = a.createStatic(hwnd, formatManaRoiText(cfg.ManaROI), a.sc(42), a.sc(y), a.sc(516), a.sc(20), a.fontMono, 0)
	a.mutedControls[a.lblManaRoi] = true

	// Bottom 2x2 action grid
	row1Y := a.sc(538)
	row2Y := a.sc(584)
	btnW := a.sc(272)
	btnH := a.sc(36)
	a.btnLifeROI = a.createOwnerDrawButton(hwnd, "Life-Fenster wählen", a.sc(24), row1Y, btnW, btnH, idBtnLifeROI)
	a.btnManaROI = a.createOwnerDrawButton(hwnd, "Mana-Fenster wählen", a.sc(308), row1Y, btnW, btnH, idBtnManaROI)
	a.btnUpdate = a.createOwnerDrawButton(hwnd, "Nach Updates suchen", a.sc(24), row2Y, btnW, a.sc(38), idBtnUpdate)
	a.btnToggle = a.createOwnerDrawButton(hwnd, "Starten", a.sc(308), row2Y, btnW, a.sc(38), idBtnToggle)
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

func (a *desktopApp) setMonitorStatus(msg string) {
	if a.updating.Load() || time.Now().UnixNano() < a.statusHoldUntil.Load() {
		return
	}
	a.setStatus(msg)
}

func (a *desktopApp) setUpdateStatus(msg string) {
	a.statusHoldUntil.Store(time.Now().Add(5 * time.Second).UnixNano())
	a.setStatus(msg)
}

func parseMinDelayMs(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexAny(s, "-–— "); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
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
	if minMs, ok := parseMinDelayMs(getWindowText(a.editHpCd)); ok {
		a.cfg.LifeRule.CooldownMinMs = minMs
		a.cfg.LifeRule.CooldownMaxMs = minMs + AutoRandomDelayMs
	}

	if v, err := strconv.ParseFloat(strings.TrimSpace(getWindowText(a.editMpThresh)), 64); err == nil {
		a.cfg.ManaRule.ThresholdValue = v
	}
	if k := strings.TrimSpace(getWindowText(a.editMpKey)); k != "" {
		a.cfg.ManaRule.Key = k
	}
	if minMs, ok := parseMinDelayMs(getWindowText(a.editMpCd)); ok {
		a.cfg.ManaRule.CooldownMinMs = minMs
		a.cfg.ManaRule.CooldownMaxMs = minMs + AutoRandomDelayMs
	}

	if sk := strings.TrimSpace(getWindowText(a.editStopKey)); sk != "" {
		a.cfg.EmergencyStopKey = sk
	}
	chk, _, _ := procSendMessageW.Call(a.chkFocus, BM_GETCHECK, 0, 0)
	a.cfg.PauseOnFocusLoss = chk == BST_CHECKED

	_ = SaveConfig(a.cfg)
	return a.cfg
}

func (a *desktopApp) toggleMonitor() {
	if a.running.Load() {
		a.running.Store(false)
		setWindowText(a.btnToggle, "Starten")
		procInvalidateRect.Call(a.btnToggle, 0, 1)
		a.setStatus("Gestoppt")
		return
	}
	a.syncFormToConfig()
	a.running.Store(true)
	setWindowText(a.btnToggle, "Stoppen")
	procInvalidateRect.Call(a.btnToggle, 0, 1)
	a.setStatus("Überwachung gestartet...")
	go a.monitorLoop()
}

func (a *desktopApp) monitorLoop() {
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	lifeTracker := NewVitalTracker("life")
	manaTracker := NewVitalTracker("mana")
	var prevLifeFrame []byte
	var prevManaFrame []byte
	var lastLife *VitalReading
	var lastMana *VitalReading
	var lastEpoch int64 = -1
	var lifeCdUntil time.Time
	var manaCdUntil time.Time
	wasPaused := false

	for a.running.Load() {
		cfg := a.getConfig()
		pollMs := cfg.Recognition.PollIntervalMs
		if pollMs < 12 {
			pollMs = 25
		}

		// Reset cached frames & trackers whenever user re-selects a ROI window
		if ep := a.roiEpoch.Load(); ep != lastEpoch {
			lastEpoch = ep
			prevLifeFrame = nil
			prevManaFrame = nil
			lastLife = nil
			lastMana = nil
			lifeTracker.Reset()
			manaTracker.Reset()
		}

		// Global emergency stop key check
		if cfg.EmergencyStopKey != "" && IsVirtualKeyPressed(cfg.EmergencyStopKey) {
			a.running.Store(false)
			a.setStatus("Not-Aus ausgelöst")
			procPostMessageW.Call(a.hwnd, wmSyncStopped, 0, 0)
			return
		}

		// Instant auto-pause when chosen app is not in foreground
		if !IsTargetAppFocused(cfg) {
			wasPaused = true
			a.setMonitorStatus("Pausiert — nicht im Vordergrund")
			time.Sleep(75 * time.Millisecond)
			continue
		}

		now := time.Now()
		changed := wasPaused
		wasPaused = false

		// 1. Dedicated Life ROI with instant changed-pixel diff gate + zero-flapping tracker
		if lifeFrame := GrabROIBGRA(cfg.LifeROI); lifeFrame != nil {
			if prevLifeFrame == nil || HasSignificantFrameChange(prevLifeFrame, lifeFrame, cfg.Recognition.DiffThreshold) || lifeTracker.NeedsRefresh() {
				prevLifeFrame = lifeFrame
				lastLife = lifeTracker.UpdateFromBGRA(lifeFrame, cfg.LifeROI.Width, cfg.LifeROI.Height, cfg.Recognition, now)
				changed = true
			}
		}

		// 2. Dedicated Mana ROI with instant changed-pixel diff gate + zero-flapping tracker
		if manaFrame := GrabROIBGRA(cfg.ManaROI); manaFrame != nil {
			if prevManaFrame == nil || HasSignificantFrameChange(prevManaFrame, manaFrame, cfg.Recognition.DiffThreshold) || manaTracker.NeedsRefresh() {
				prevManaFrame = manaFrame
				lastMana = manaTracker.UpdateFromBGRA(manaFrame, cfg.ManaROI.Width, cfg.ManaROI.Height, cfg.Recognition, now)
				changed = true
			}
		}

		// Trigger Life potion immediately with subtle micro-jitter, enforcing Min-Delay + automatic 0..100ms cooldown
		if EvaluateThreshold(lastLife, cfg.LifeRule) && now.After(lifeCdUntil) {
			cdMs := SampleMinPlusRandom100Ms(cfg.LifeRule.CooldownMinMs, rng)
			lifeCdUntil = now.Add(time.Duration(cdMs) * time.Millisecond)
			delayMs := SampleTruncatedGaussian(4, 22, rng)
			holdMs := SampleTruncatedGaussian(float64(cfg.LifeRule.KeyHoldMinMs), float64(cfg.LifeRule.KeyHoldMaxMs), rng)
			go a.triggerHumanKey(cfg.LifeRule.Key, delayMs, holdMs)
		}

		// Trigger Mana potion immediately with subtle micro-jitter, enforcing Min-Delay + automatic 0..100ms cooldown
		if EvaluateThreshold(lastMana, cfg.ManaRule) && now.After(manaCdUntil) {
			cdMs := SampleMinPlusRandom100Ms(cfg.ManaRule.CooldownMinMs, rng)
			manaCdUntil = now.Add(time.Duration(cdMs) * time.Millisecond)
			delayMs := SampleTruncatedGaussian(4, 22, rng)
			holdMs := SampleTruncatedGaussian(float64(cfg.ManaRule.KeyHoldMinMs), float64(cfg.ManaRule.KeyHoldMaxMs), rng)
			go a.triggerHumanKey(cfg.ManaRule.Key, delayMs, holdMs)
		}

		if changed {
			hpStr := formatVital(lastLife)
			mpStr := formatVital(lastMana)
			a.setMonitorStatus(fmt.Sprintf("Aktiv — Life %s | Mana %s", hpStr, mpStr))
		}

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

func (a *desktopApp) drawOwnerButton(dis *DRAWITEMSTRUCT) {
	hdc := dis.HDC
	rc := dis.RcItem
	pressed := (dis.ItemState & ODS_SELECTED) != 0

	// Clear outer button area with main background first so rounded corners look seamless
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), a.brushBg)

	var fillBrush uintptr
	var borderPen uintptr
	var textColor uintptr

	switch dis.CtlID {
	case idBtnToggle:
		if a.running.Load() {
			if pressed {
				fillBrush = a.brushBtnRedDown
			} else {
				fillBrush = a.brushBtnRed
			}
		} else {
			if pressed {
				fillBrush = a.brushBtnBlueDown
			} else {
				fillBrush = a.brushBtnBlue
			}
		}
		borderPen = a.penCardBorder
		textColor = rgb(255, 255, 255)
	case idBtnLifeROI:
		if pressed {
			fillBrush = a.brushBtnLifeDown
		} else {
			fillBrush = a.brushBtnLife
		}
		borderPen = a.penLifeBorder
		textColor = rgb(254, 226, 226)
	case idBtnManaROI:
		if pressed {
			fillBrush = a.brushBtnManaDown
		} else {
			fillBrush = a.brushBtnMana
		}
		borderPen = a.penManaBorder
		textColor = rgb(219, 234, 254)
	default:
		if pressed {
			fillBrush = a.brushBtnSecDown
		} else {
			fillBrush = a.brushBtnSec
		}
		borderPen = a.penBtnBorder
		textColor = rgb(241, 244, 248)
	}

	oldBrush, _, _ := procSelectObject.Call(hdc, fillBrush)
	oldPen, _, _ := procSelectObject.Call(hdc, borderPen)
	radius := a.sc(8)
	procRoundRect.Call(
		hdc,
		uintptr(rc.Left), uintptr(rc.Top),
		uintptr(rc.Right), uintptr(rc.Bottom),
		uintptr(radius), uintptr(radius),
	)
	procSelectObject.Call(hdc, oldBrush)
	procSelectObject.Call(hdc, oldPen)

	text := getWindowText(dis.HwndItem)
	oldFont, _, _ := procSelectObject.Call(hdc, a.fontSemiBold)
	procSetBkMode.Call(hdc, TRANSPARENT)
	procSetTextColor.Call(hdc, textColor)
	procDrawTextW.Call(
		hdc,
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		^uintptr(0), // -1 (null-terminated)
		uintptr(unsafe.Pointer(&rc)),
		DT_CENTER|DT_VCENTER|DT_SINGLELINE,
	)
	procSelectObject.Call(hdc, oldFont)
}

func mainWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if app == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}

	switch msg {
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		var ps PAINTSTRUCT
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		procFillRect.Call(hdc, uintptr(unsafe.Pointer(&ps.RcPaint)), app.brushBg)

		// Draw elevated dark card panel
		oldBrush, _, _ := procSelectObject.Call(hdc, app.brushCard)
		oldPen, _, _ := procSelectObject.Call(hdc, app.penCardBorder)
		rCard := app.sc(10)
		procRoundRect.Call(
			hdc,
			uintptr(app.cardRect.Left), uintptr(app.cardRect.Top),
			uintptr(app.cardRect.Right), uintptr(app.cardRect.Bottom),
			uintptr(rCard), uintptr(rCard),
		)

		// Draw crisp dark bordered containers around every Edit input
		procSelectObject.Call(hdc, app.brushInput)
		procSelectObject.Call(hdc, app.penInputBorder)
		rInput := app.sc(6)
		for _, rc := range app.inputRects {
			procRoundRect.Call(
				hdc,
				uintptr(rc.Left), uintptr(rc.Top),
				uintptr(rc.Right), uintptr(rc.Bottom),
				uintptr(rInput), uintptr(rInput),
			)
		}

		procSelectObject.Call(hdc, oldBrush)
		procSelectObject.Call(hdc, oldPen)
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_DRAWITEM:
		if lParam != 0 {
			dis := (*DRAWITEMSTRUCT)(unsafe.Pointer(lParam))
			app.drawOwnerButton(dis)
			return 1
		}
	case WM_CTLCOLORSTATIC:
		ctrl := lParam
		if app.mutedControls[ctrl] {
			procSetTextColor.Call(wParam, rgb(148, 160, 180))
		} else {
			procSetTextColor.Call(wParam, rgb(226, 232, 240))
		}
		procSetBkMode.Call(wParam, OPAQUE)
		if app.headerControls[ctrl] {
			procSetBkColor.Call(wParam, rgb(11, 13, 17))
			return app.brushBg
		}
		procSetBkColor.Call(wParam, rgb(18, 21, 28))
		return app.brushCard
	case WM_CTLCOLOREDIT:
		procSetTextColor.Call(wParam, rgb(241, 244, 248))
		procSetBkColor.Call(wParam, rgb(11, 13, 17))
		return app.brushInput
	case WM_CTLCOLORBTN:
		procSetTextColor.Call(wParam, rgb(226, 232, 240))
		procSetBkColor.Call(wParam, rgb(18, 21, 28))
		return app.brushCard
	case wmUpdateStatus:
		app.statusMu.Lock()
		txt := app.statusText
		app.statusMu.Unlock()
		setWindowText(app.lblStatus, txt)
		return 0
	case wmSyncStopped:
		setWindowText(app.btnToggle, "Starten")
		procInvalidateRect.Call(app.btnToggle, 0, 1)
		return 0
	case wmUpdateDone:
		setWindowText(app.btnUpdate, "Nach Updates suchen")
		procInvalidateRect.Call(app.btnUpdate, 0, 1)
		return 0
	case WM_COMMAND:
		id := wParam & 0xFFFF
		switch id {
		case idBtnLifeROI:
			rect, ok := RunROISelectorOverlay(app.hInstance, 239, 68, 68, "VialGuard — Life-Fenster markieren")
			if ok {
				app.cfgMu.Lock()
				app.cfg.LifeROI = rect
				_ = SaveConfig(app.cfg)
				app.cfgMu.Unlock()
				app.roiEpoch.Add(1)
				setWindowText(app.lblLifeRoi, formatLifeRoiText(rect))
				app.setUpdateStatus("Life-Fenster aktualisiert")
			}
		case idBtnManaROI:
			rect, ok := RunROISelectorOverlay(app.hInstance, 59, 130, 246, "VialGuard — Mana-Fenster markieren")
			if ok {
				app.cfgMu.Lock()
				app.cfg.ManaROI = rect
				_ = SaveConfig(app.cfg)
				app.cfgMu.Unlock()
				app.roiEpoch.Add(1)
				setWindowText(app.lblManaRoi, formatManaRoiText(rect))
				app.setUpdateStatus("Mana-Fenster aktualisiert")
			}
		case idBtnUpdate:
			if app.updating.CompareAndSwap(false, true) {
				setWindowText(app.btnUpdate, "Prüfe Updates...")
				procInvalidateRect.Call(app.btnUpdate, 0, 1)
				cfg := app.syncFormToConfig()
				go func(c AppConfig) {
					defer func() {
						app.updating.Store(false)
						procPostMessageW.Call(app.hwnd, wmUpdateDone, 0, 0)
					}()
					CheckAndApplyUpdate(&c, app.setUpdateStatus, func() {
						app.running.Store(false)
					})
				}(cfg)
			}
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
