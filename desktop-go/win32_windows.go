//go:build windows

package main

import (
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modGdi32    = syscall.NewLazyDLL("gdi32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modDwmapi   = syscall.NewLazyDLL("dwmapi.dll")

	procRegisterClassExW           = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW            = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW             = modUser32.NewProc("DefWindowProcW")
	procGetMessageW                = modUser32.NewProc("GetMessageW")
	procTranslateMessage           = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW           = modUser32.NewProc("DispatchMessageW")
	procIsDialogMessageW           = modUser32.NewProc("IsDialogMessageW")
	procPostQuitMessage            = modUser32.NewProc("PostQuitMessage")
	procPostMessageW               = modUser32.NewProc("PostMessageW")
	procSendMessageW               = modUser32.NewProc("SendMessageW")
	procSetWindowTextW             = modUser32.NewProc("SetWindowTextW")
	procGetWindowTextW             = modUser32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW       = modUser32.NewProc("GetWindowTextLengthW")
	procShowWindow                 = modUser32.NewProc("ShowWindow")
	procUpdateWindow               = modUser32.NewProc("UpdateWindow")
	procDestroyWindow              = modUser32.NewProc("DestroyWindow")
	procSetWindowPos               = modUser32.NewProc("SetWindowPos")
	procLoadCursorW                = modUser32.NewProc("LoadCursorW")
	procLoadImageW                 = modUser32.NewProc("LoadImageW")
	procGetForegroundWindow        = modUser32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId   = modUser32.NewProc("GetWindowThreadProcessId")
	procSendInput                  = modUser32.NewProc("SendInput")
	procMapVirtualKeyW             = modUser32.NewProc("MapVirtualKeyW")
	procGetAsyncKeyState           = modUser32.NewProc("GetAsyncKeyState")
	procGetDC                      = modUser32.NewProc("GetDC")
	procReleaseDC                  = modUser32.NewProc("ReleaseDC")
	procGetSystemMetrics           = modUser32.NewProc("GetSystemMetrics")
	procSetLayeredWindowAttributes = modUser32.NewProc("SetLayeredWindowAttributes")
	procSetCapture                 = modUser32.NewProc("SetCapture")
	procReleaseCapture             = modUser32.NewProc("ReleaseCapture")
	procInvalidateRect             = modUser32.NewProc("InvalidateRect")
	procBeginPaint                 = modUser32.NewProc("BeginPaint")
	procEndPaint                   = modUser32.NewProc("EndPaint")
	procFillRect                   = modUser32.NewProc("FillRect")
	procFrameRect                  = modUser32.NewProc("FrameRect")
	procDrawTextW                  = modUser32.NewProc("DrawTextW")
	procSetProcessDPIAware         = modUser32.NewProc("SetProcessDPIAware")

	procCreateCompatibleDC = modGdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection   = modGdi32.NewProc("CreateDIBSection")
	procSelectObject       = modGdi32.NewProc("SelectObject")
	procBitBlt             = modGdi32.NewProc("BitBlt")
	procDeleteObject       = modGdi32.NewProc("DeleteObject")
	procDeleteDC           = modGdi32.NewProc("DeleteDC")
	procCreateSolidBrush   = modGdi32.NewProc("CreateSolidBrush")
	procCreatePen          = modGdi32.NewProc("CreatePen")
	procRoundRect          = modGdi32.NewProc("RoundRect")
	procCreateFontW        = modGdi32.NewProc("CreateFontW")
	procSetTextColor       = modGdi32.NewProc("SetTextColor")
	procSetBkColor         = modGdi32.NewProc("SetBkColor")
	procSetBkMode          = modGdi32.NewProc("SetBkMode")
	procGetDeviceCaps      = modGdi32.NewProc("GetDeviceCaps")

	procGetModuleHandleW           = modKernel32.NewProc("GetModuleHandleW")
	procOpenProcess                = modKernel32.NewProc("OpenProcess")
	procQueryFullProcessImageNameW = modKernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle                = modKernel32.NewProc("CloseHandle")

	procDwmSetWindowAttribute = modDwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	WS_OVERLAPPED  = 0x00000000
	WS_CAPTION     = 0x00C00000
	WS_SYSMENU     = 0x00080000
	WS_MINIMIZEBOX = 0x00020000
	WS_VISIBLE     = 0x10000000
	WS_CHILD       = 0x40000000
	WS_TABSTOP     = 0x00010000
	WS_BORDER      = 0x00800000
	WS_POPUP       = 0x80000000
	WS_CLIPCHILDREN = 0x02000000

	WS_EX_TOPMOST       = 0x00000008
	WS_EX_LAYERED       = 0x00080000
	WS_EX_CONTROLPARENT = 0x00010000

	SS_RIGHT        = 0x0002
	ES_AUTOHSCROLL  = 0x0080
	BS_PUSHBUTTON   = 0x00000000
	BS_AUTOCHECKBOX = 0x00000003
	BS_OWNERDRAW    = 0x0000000B
	BM_GETCHECK     = 0x00F0
	BM_SETCHECK     = 0x00F1
	BST_CHECKED     = 1

	ODS_SELECTED = 0x0001
	ODS_FOCUS    = 0x0010

	DT_CENTER     = 0x00000001
	DT_VCENTER    = 0x00000004
	DT_SINGLELINE = 0x00000020

	WM_DESTROY        = 0x0002
	WM_PAINT          = 0x000F
	WM_CLOSE          = 0x0010
	WM_ERASEBKGND     = 0x0014
	WM_DRAWITEM       = 0x002B
	WM_SETFONT        = 0x0030
	WM_SETICON        = 0x0080
	WM_KEYDOWN        = 0x0100
	WM_COMMAND        = 0x0111
	WM_CTLCOLOREDIT   = 0x0133
	WM_CTLCOLORBTN    = 0x0135
	WM_CTLCOLORSTATIC = 0x0138
	WM_MOUSEMOVE      = 0x0200
	WM_LBUTTONDOWN    = 0x0201
	WM_LBUTTONUP      = 0x0202
	WM_APP            = 0x8000

	SW_SHOW = 5

	SWP_NOSIZE       = 0x0001
	SWP_NOMOVE       = 0x0002
	SWP_NOZORDER     = 0x0004
	SWP_FRAMECHANGED = 0x0020

	IDC_ARROW = 32512
	IDC_CROSS = 32515

	IMAGE_ICON     = 1
	ICON_SMALL     = 0
	ICON_BIG       = 1
	LR_DEFAULTSIZE = 0x0040

	SM_CXSCREEN        = 0
	SM_CYSCREEN        = 1
	SM_XVIRTUALSCREEN  = 76
	SM_YVIRTUALSCREEN  = 77
	SM_CXVIRTUALSCREEN = 78
	SM_CYVIRTUALSCREEN = 79

	LOGPIXELSX = 88

	LWA_ALPHA      = 0x00000002
	SRCCOPY        = 0x00CC0020
	BI_RGB         = 0
	DIB_RGB_COLORS = 0

	PS_SOLID    = 0
	TRANSPARENT = 1
	OPAQUE      = 2

	INPUT_KEYBOARD     = 1
	KEYEVENTF_KEYUP    = 0x0002
	KEYEVENTF_SCANCODE = 0x0008
	MAPVK_VK_TO_VSC    = 0

	PROCESS_QUERY_LIMITED_INFORMATION = 0x1000
	DWMWA_USE_IMMERSIVE_DARK_MODE     = 20
	DWMWA_USE_IMMERSIVE_DARK_MODE_OLD = 19
	VK_ESCAPE                         = 0x1B
)

type WNDCLASSEXW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type POINT struct {
	X, Y int32
}

type RECT struct {
	Left, Top, Right, Bottom int32
}

type MSG struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
}

type PAINTSTRUCT struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     RECT
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type DRAWITEMSTRUCT struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HwndItem   uintptr
	HDC        uintptr
	RcItem     RECT
	ItemData   uintptr
}

type BITMAPINFOHEADER struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type BITMAPINFO struct {
	BmiHeader BITMAPINFOHEADER
	BmiColors [1]uint32
}

// Win32 INPUT struct for 64-bit Windows (40 bytes total)
type KEYBDINPUT struct {
	WVk         uint16
	WScan       uint16
	DwFlags     uint32
	Time        uint32
	_pad        uint32
	DwExtraInfo uintptr
}

type INPUT struct {
	Type uint32
	_pad uint32
	Ki   KEYBDINPUT
	_ext [8]byte
}

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func rgb(r, g, b byte) uintptr {
	return uintptr(r) | (uintptr(g) << 8) | (uintptr(b) << 16)
}

// LoadEmbeddedAppIcons loads the high-res 32x32 and 16x16 app icons embedded via rsrc_windows_amd64.syso.
func LoadEmbeddedAppIcons(hInst uintptr) (bigIcon, smallIcon uintptr) {
	for id := uintptr(1); id <= 12; id++ {
		if bigIcon == 0 {
			h, _, _ := procLoadImageW.Call(hInst, id, IMAGE_ICON, 32, 32, 0)
			if h != 0 {
				bigIcon = h
			}
		}
		if smallIcon == 0 {
			h, _, _ := procLoadImageW.Call(hInst, id, IMAGE_ICON, 16, 16, 0)
			if h != 0 {
				smallIcon = h
			}
		}
		if bigIcon != 0 && smallIcon != 0 {
			break
		}
	}
	if bigIcon == 0 {
		for id := uintptr(1); id <= 12; id++ {
			h, _, _ := procLoadImageW.Call(hInst, id, IMAGE_ICON, 0, 0, LR_DEFAULTSIZE)
			if h != 0 {
				bigIcon = h
				if smallIcon == 0 {
					smallIcon = h
				}
				break
			}
		}
	}
	return bigIcon, smallIcon
}

func getSystemDPIScale() float64 {
	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return 1.0
	}
	dpi, _, _ := procGetDeviceCaps.Call(hdc, LOGPIXELSX)
	procReleaseDC.Call(0, hdc)
	if dpi < 72 || dpi > 384 {
		return 1.0
	}
	return float64(dpi) / 96.0
}

func getWindowText(hwnd uintptr) string {
	length, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func setWindowText(hwnd uintptr, s string) {
	procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(utf16Ptr(s))))
}

// GetForegroundProcessAndTitle inspects the active Windows foreground app in <0.1ms.
func GetForegroundProcessAndTitle() (string, string) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return "", ""
	}
	title := getWindowText(hwnd)
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return "", title
	}
	hProc, _, _ := procOpenProcess.Call(PROCESS_QUERY_LIMITED_INFORMATION, 0, uintptr(pid))
	if hProc == 0 {
		return "", title
	}
	defer procCloseHandle.Call(hProc)

	buf := make([]uint16, 512)
	size := uint32(len(buf))
	r, _, _ := procQueryFullProcessImageNameW.Call(
		hProc,
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if r == 0 {
		return "", title
	}
	fullPath := syscall.UTF16ToString(buf[:size])
	return filepath.Base(fullPath), title
}

func IsTargetAppFocused(cfg AppConfig) bool {
	if !cfg.PauseOnFocusLoss {
		return true
	}
	procName, title := GetForegroundProcessAndTitle()
	targetProc := strings.ToLower(strings.TrimSpace(cfg.TargetProcess))
	targetTitle := strings.ToLower(strings.TrimSpace(cfg.TargetWindowTitle))

	if targetProc != "" && strings.EqualFold(procName, targetProc) {
		return true
	}
	if targetTitle != "" && strings.Contains(strings.ToLower(title), targetTitle) {
		return true
	}
	return false
}

// GrabROIBGRA captures ONLY the user's ROI rectangle directly from the desktop DC into BGRA bytes.
func GrabROIBGRA(roi RoiRect) []byte {
	w := roi.Width
	h := roi.Height
	if w < 8 || h < 8 {
		return nil
	}

	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil
	}
	defer procDeleteDC.Call(memDC)

	var bi BITMAPINFO
	bi.BmiHeader.BiSize = uint32(unsafe.Sizeof(bi.BmiHeader))
	bi.BmiHeader.BiWidth = int32(w)
	bi.BmiHeader.BiHeight = -int32(h) // top-down DIB
	bi.BmiHeader.BiPlanes = 1
	bi.BmiHeader.BiBitCount = 32
	bi.BmiHeader.BiCompression = BI_RGB

	var bits unsafe.Pointer
	hBmp, _, _ := procCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bi)),
		DIB_RGB_COLORS,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if hBmp == 0 || bits == nil {
		return nil
	}
	defer procDeleteObject.Call(hBmp)

	oldObj, _, _ := procSelectObject.Call(memDC, hBmp)
	defer procSelectObject.Call(memDC, oldObj)

	ok, _, _ := procBitBlt.Call(
		memDC,
		0, 0,
		uintptr(w), uintptr(h),
		screenDC,
		uintptr(roi.X), uintptr(roi.Y),
		SRCCOPY,
	)
	if ok == 0 {
		return nil
	}

	size := w * h * 4
	out := make([]byte, size)
	src := unsafe.Slice((*byte)(bits), size)
	copy(out, src)
	return out
}

func KeyNameToVK(key string) uint16 {
	k := strings.ToUpper(strings.TrimSpace(key))
	if len(k) == 1 {
		ch := k[0]
		if (ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'Z') {
			return uint16(ch)
		}
	}
	switch k {
	case "F1":
		return 0x70
	case "F2":
		return 0x71
	case "F3":
		return 0x72
	case "F4":
		return 0x73
	case "F5":
		return 0x74
	case "F6":
		return 0x75
	case "F7":
		return 0x76
	case "F8":
		return 0x77
	case "F9":
		return 0x78
	case "F10":
		return 0x79
	case "F11":
		return 0x7A
	case "F12":
		return 0x7B
	case "SPACE", "LEERTASTE":
		return 0x20
	case "TAB":
		return 0x09
	case "SHIFT":
		return 0x10
	case "CTRL", "STRG":
		return 0x11
	case "ALT":
		return 0x12
	case "ENTER":
		return 0x0D
	case "ESC", "ESCAPE":
		return 0x1B
	}
	return 0
}

func IsVirtualKeyPressed(key string) bool {
	vk := KeyNameToVK(key)
	if vk == 0 {
		return false
	}
	state, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return (state & 0x8000) != 0
}

// SendKeyHuman sends a hardware-scancode keyboard press + randomized hold + release via SendInput.
func SendKeyHuman(key string, holdMs float64) {
	vk := KeyNameToVK(key)
	if vk == 0 {
		return
	}
	scan, _, _ := procMapVirtualKeyW.Call(uintptr(vk), MAPVK_VK_TO_VSC)

	down := INPUT{
		Type: INPUT_KEYBOARD,
		Ki: KEYBDINPUT{
			WVk:     vk,
			WScan:   uint16(scan),
			DwFlags: KEYEVENTF_SCANCODE,
		},
	}
	up := INPUT{
		Type: INPUT_KEYBOARD,
		Ki: KEYBDINPUT{
			WVk:     vk,
			WScan:   uint16(scan),
			DwFlags: KEYEVENTF_SCANCODE | KEYEVENTF_KEYUP,
		},
	}

	procSendInput.Call(1, uintptr(unsafe.Pointer(&down)), unsafe.Sizeof(down))
	if holdMs > 0 {
		time.Sleep(time.Duration(holdMs) * time.Millisecond)
	}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&up)), unsafe.Sizeof(up))
}

// Fullscreen translucent drag-to-select ROI overlay (runs cleanly on the locked UI thread without calling PostQuitMessage)
type roiOverlayState struct {
	dragging bool
	closed   bool
	startX   int32
	startY   int32
	currX    int32
	currY    int32
	virtX    int32
	virtY    int32
	selected bool
	result   RoiRect
	bgBrush  uintptr
	boxBrush uintptr
	brdBrush uintptr
}

var activeOverlay *roiOverlayState
var overlayClassRegistered bool

func roiOverlayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	st := activeOverlay
	switch msg {
	case WM_KEYDOWN:
		if wParam == VK_ESCAPE {
			procDestroyWindow.Call(hwnd)
			return 0
		}
	case WM_LBUTTONDOWN:
		if st != nil {
			st.dragging = true
			st.startX = int32(int16(lParam & 0xFFFF))
			st.startY = int32(int16((lParam >> 16) & 0xFFFF))
			st.currX = st.startX
			st.currY = st.startY
			procSetCapture.Call(hwnd)
			procInvalidateRect.Call(hwnd, 0, 1)
		}
		return 0
	case WM_MOUSEMOVE:
		if st != nil && st.dragging {
			st.currX = int32(int16(lParam & 0xFFFF))
			st.currY = int32(int16((lParam >> 16) & 0xFFFF))
			procInvalidateRect.Call(hwnd, 0, 1)
		}
		return 0
	case WM_LBUTTONUP:
		if st != nil && st.dragging {
			st.dragging = false
			procReleaseCapture.Call()
			x0 := minInt(int(st.startX), int(st.currX))
			y0 := minInt(int(st.startY), int(st.currY))
			w := maxInt(24, absInt(int(st.currX-st.startX)))
			h := maxInt(24, absInt(int(st.currY-st.startY)))
			st.result = RoiRect{
				X:      int(st.virtX) + x0,
				Y:      int(st.virtY) + y0,
				Width:  w,
				Height: h,
			}
			st.selected = true
			procDestroyWindow.Call(hwnd)
		}
		return 0
	case WM_PAINT:
		var ps PAINTSTRUCT
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if st != nil {
			procFillRect.Call(hdc, uintptr(unsafe.Pointer(&ps.RcPaint)), st.bgBrush)
			if st.dragging {
				rc := RECT{
					Left:   int32(minInt(int(st.startX), int(st.currX))),
					Top:    int32(minInt(int(st.startY), int(st.currY))),
					Right:  int32(maxInt(int(st.startX), int(st.currX))),
					Bottom: int32(maxInt(int(st.startY), int(st.currY))),
				}
				procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), st.boxBrush)
				procFrameRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), st.brdBrush)
				rcInner := RECT{Left: rc.Left + 1, Top: rc.Top + 1, Right: rc.Right - 1, Bottom: rc.Bottom - 1}
				procFrameRect.Call(hdc, uintptr(unsafe.Pointer(&rcInner)), st.brdBrush)
			}
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_DESTROY:
		if st != nil {
			st.closed = true
		}
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func RunROISelectorOverlay(hInstance uintptr, accentR, accentG, accentB byte, title string) (RoiRect, bool) {
	className := utf16Ptr("VialGuardROIOverlay")
	if !overlayClassRegistered {
		crossCursor, _, _ := procLoadCursorW.Call(0, IDC_CROSS)
		wc := WNDCLASSEXW{
			CbSize:        uint32(unsafe.Sizeof(WNDCLASSEXW{})),
			LpfnWndProc:   syscall.NewCallback(roiOverlayWndProc),
			HInstance:     hInstance,
			HCursor:       crossCursor,
			LpszClassName: className,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		overlayClassRegistered = true
	}

	vx, _, _ := procGetSystemMetrics.Call(SM_XVIRTUALSCREEN)
	vy, _, _ := procGetSystemMetrics.Call(SM_YVIRTUALSCREEN)
	vw, _, _ := procGetSystemMetrics.Call(SM_CXVIRTUALSCREEN)
	vh, _, _ := procGetSystemMetrics.Call(SM_CYVIRTUALSCREEN)

	bgBrush, _, _ := procCreateSolidBrush.Call(rgb(11, 13, 17))
	boxBrush, _, _ := procCreateSolidBrush.Call(rgb(accentR/2, accentG/2, accentB/2))
	brdBrush, _, _ := procCreateSolidBrush.Call(rgb(accentR, accentG, accentB))
	defer procDeleteObject.Call(bgBrush)
	defer procDeleteObject.Call(boxBrush)
	defer procDeleteObject.Call(brdBrush)

	activeOverlay = &roiOverlayState{
		virtX:    int32(vx),
		virtY:    int32(vy),
		bgBrush:  bgBrush,
		boxBrush: boxBrush,
		brdBrush: brdBrush,
	}
	defer func() { activeOverlay = nil }()

	if title == "" {
		title = "VialGuard Lesefenster"
	}
	hwnd, _, _ := procCreateWindowExW.Call(
		WS_EX_TOPMOST|WS_EX_LAYERED,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(utf16Ptr(title))),
		WS_POPUP|WS_VISIBLE,
		vx, vy, vw, vh,
		0, 0, hInstance, 0,
	)
	if hwnd == 0 {
		return RoiRect{}, false
	}

	procSetLayeredWindowAttributes.Call(hwnd, 0, 100, LWA_ALPHA)
	procShowWindow.Call(hwnd, SW_SHOW)
	procUpdateWindow.Call(hwnd)

	var m MSG
	for activeOverlay != nil && !activeOverlay.closed {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	return activeOverlay.result, activeOverlay.selected
}

