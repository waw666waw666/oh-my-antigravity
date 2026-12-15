//go:build windows

package ui

import (
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	comctl32 = syscall.NewLazyDLL("comctl32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	uxtheme  = syscall.NewLazyDLL("uxtheme.dll")

	procGetModuleHandleW              = kernel32.NewProc("GetModuleHandleW")
	procCreateMutexW                  = kernel32.NewProc("CreateMutexW")
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetDpiForWindow               = user32.NewProc("GetDpiForWindow")
	procRegisterClassExW              = user32.NewProc("RegisterClassExW")
	procCreateWindowExW               = user32.NewProc("CreateWindowExW")
	procDefWindowProcW                = user32.NewProc("DefWindowProcW")
	procShowWindow                    = user32.NewProc("ShowWindow")
	procUpdateWindow                  = user32.NewProc("UpdateWindow")
	procInvalidateRect                = user32.NewProc("InvalidateRect")
	procRedrawWindow                  = user32.NewProc("RedrawWindow")
	procGetClientRect                 = user32.NewProc("GetClientRect")
	procAdjustWindowRectEx            = user32.NewProc("AdjustWindowRectEx")
	procAdjustWindowRectExForDpi      = user32.NewProc("AdjustWindowRectExForDpi")
	procSetWindowPos                  = user32.NewProc("SetWindowPos")
	procMonitorFromWindow             = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")
	procMoveWindow                    = user32.NewProc("MoveWindow")
	procDestroyWindow                 = user32.NewProc("DestroyWindow")
	procPostQuitMessage               = user32.NewProc("PostQuitMessage")
	procGetMessageW                   = user32.NewProc("GetMessageW")
	procTranslateMessage              = user32.NewProc("TranslateMessage")
	procDispatchMessageW              = user32.NewProc("DispatchMessageW")
	procIsDialogMessageW              = user32.NewProc("IsDialogMessageW")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procSendMessageW                  = user32.NewProc("SendMessageW")
	procSetWindowTextW                = user32.NewProc("SetWindowTextW")
	procGetWindowTextLengthW          = user32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW                = user32.NewProc("GetWindowTextW")
	procEnableWindow                  = user32.NewProc("EnableWindow")
	procMessageBoxW                   = user32.NewProc("MessageBoxW")
	procLoadIconW                     = user32.NewProc("LoadIconW")
	procLoadImageW                    = user32.NewProc("LoadImageW")
	procLoadCursorW                   = user32.NewProc("LoadCursorW")
	procGetDC                         = user32.NewProc("GetDC")
	procReleaseDC                     = user32.NewProc("ReleaseDC")
	procGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	procSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	procFindWindowW                   = user32.NewProc("FindWindowW")
	procCreatePopupMenu               = user32.NewProc("CreatePopupMenu")
	procAppendMenuW                   = user32.NewProc("AppendMenuW")
	procTrackPopupMenu                = user32.NewProc("TrackPopupMenu")
	procDestroyMenu                   = user32.NewProc("DestroyMenu")
	procGetCursorPos                  = user32.NewProc("GetCursorPos")
	procBeginPaint                    = user32.NewProc("BeginPaint")
	procEndPaint                      = user32.NewProc("EndPaint")
	procFillRect                      = user32.NewProc("FillRect")
	procDrawTextW                     = user32.NewProc("DrawTextW")

	procCreateFontW             = gdi32.NewProc("CreateFontW")
	procCreateCompatibleDC      = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap  = gdi32.NewProc("CreateCompatibleBitmap")
	procDeleteDC                = gdi32.NewProc("DeleteDC")
	procSetDIBits               = gdi32.NewProc("SetDIBits")
	procBitBlt                  = gdi32.NewProc("BitBlt")
	procCreateSolidBrush        = gdi32.NewProc("CreateSolidBrush")
	procCreatePen        = gdi32.NewProc("CreatePen")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procRoundRect        = gdi32.NewProc("RoundRect")
	procEllipse          = gdi32.NewProc("Ellipse")
	procMoveToEx         = gdi32.NewProc("MoveToEx")
	procLineTo           = gdi32.NewProc("LineTo")
	procSetBkMode        = gdi32.NewProc("SetBkMode")
	procSetBkColor       = gdi32.NewProc("SetBkColor")
	procSetTextColor     = gdi32.NewProc("SetTextColor")
	procDeleteObject     = gdi32.NewProc("DeleteObject")

	procShellNotifyIconW     = shell32.NewProc("Shell_NotifyIconW")
	procGetOpenFileNameW     = comdlg32.NewProc("GetOpenFileNameW")
	procInitCommonControlsEx = comctl32.NewProc("InitCommonControlsEx")
	procDwmSetWindowAttr     = dwmapi.NewProc("DwmSetWindowAttribute")
	procSetWindowTheme       = uxtheme.NewProc("SetWindowTheme")
)

const (
	wsOverlapped   = 0x00000000
	wsCaption      = 0x00C00000
	wsSysMenu      = 0x00080000
	wsMinimizeBox  = 0x00020000
	wsVisible      = 0x10000000
	wsChild        = 0x40000000
	wsTabStop      = 0x00010000
	wsVScroll      = 0x00200000
	wsBorder       = 0x00800000
	wsClipChildren = 0x02000000

	wsExAppWindow = 0x00040000

	bsOwnerDraw = 0x0000000B

	esAutoHScroll = 0x0080
	esMultiLine   = 0x0004
	esAutoVScroll = 0x0040
	esReadOnly    = 0x0800

	cbsDropDownList = 0x0003

	wmCreate         = 0x0001
	wmDestroy        = 0x0002
	wmSize           = 0x0005
	wmPaint          = 0x000F
	wmClose          = 0x0010
	wmEraseBkgnd     = 0x0014
	wmDrawItem       = 0x002B
	wmSetFont        = 0x0030
	wmDisplayChange  = 0x007E
	wmCommand        = 0x0111
	wmCtlColorEdit   = 0x0133
	wmCtlColorListBx = 0x0134
	wmCtlColorBtn    = 0x0135
	wmCtlColorStatic = 0x0138
	wmLButtonUp      = 0x0202
	wmLButtonDblClk  = 0x0203
	wmRButtonUp      = 0x0205
	wmDpiChanged     = 0x02E0
	wmGetDpiScaledSz = 0x02E4
	wmApp            = 0x8000

	swpNoMove     = 0x0002
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010

	rdwInvalidate  = 0x0001
	rdwErase       = 0x0004
	rdwAllChildren = 0x0080
	rdwUpdateNow   = 0x0100

	monitorDefaultToNearest = 0x00000002

	wmAppTray         = wmApp + 1
	wmAppRefresh      = wmApp + 2
	wmAppProbeDone    = wmApp + 3
	wmAppShowExisting = wmApp + 10
	wmAppQuickLaunch  = wmApp + 11

	cbAddString  = 0x0143
	cbGetCurSel  = 0x0147
	cbSetCurSel  = 0x014E
	cbnSelChange = 1

	emSetSel      = 0x00B1
	emScrollCaret = 0x00B7

	swHide    = 0
	swShow    = 5
	swRestore = 9

	smCxScreen = 0
	smCyScreen = 1
	smCxIcon   = 11
	smCyIcon   = 12
	smCxSmIcon = 49
	smCySmIcon = 50

	imageIcon      = 1
	lrDefaultColor = 0x00000000
	lrShared       = 0x00008000
	srcCopy        = 0x00CC0020

	idiApplication = 32512
	idcArrow       = 32512

	mbOK          = 0x00000000
	mbOKCancel    = 0x00000001
	mbIconWarning = 0x00000030
	mbIconError   = 0x00000010
	idOK          = 1

	nimAdd     = 0x00000000
	nimModify  = 0x00000001
	nimDelete  = 0x00000002
	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	mfString       = 0x00000000
	mfSeparator    = 0x00000800
	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020

	ofnFileMustExist = 0x00001000
	ofnPathMustExist = 0x00000800
	ofnNoChangeDir   = 0x00000008

	dtLeft        = 0x00000000
	dtCenter      = 0x00000001
	dtVCenter     = 0x00000004
	dtSingleLine  = 0x00000020
	dtEndEllipsis = 0x00008000

	odsSelected = 0x0001
	odsDisabled = 0x0004

	psSolid = 0

	errorAlreadyExists = syscall.Errno(183)
)

// Modern Dark Slate palette (Win32 COLORREF = 0x00BBGGRR)
const (
	colCanvas        = 0x001E110B // #0B111E
	colCard          = 0x002C1B12 // #121B2C
	colCardBorder    = 0x00453123 // #233145
	colInputBg       = 0x0024140C // #0C1424
	colTextPrimary   = 0x00F9F5F1 // #F1F5F9
	colTextSecondary = 0x00B8A394 // #94A3B8
	colTextMuted     = 0x008B7464 // #64748B
	colTextLog       = 0x00E1D5CB // #CBD5E1

	colBtnPrimary        = 0x00EB6325 // #2563EB
	colBtnPrimaryPressed = 0x00D84E1D // #1D4ED8
	colBtnSec            = 0x003B291E // #1E293B
	colBtnSecPressed     = 0x0050392A // #2A3950
	colBtnSecBorder      = 0x00554133 // #334155
	colBtnDanger         = 0x0023192B // #2B1923
	colBtnDangerPressed  = 0x00321E3D // #3D1E32
	colBtnDangerBorder   = 0x003E2A5E // #5E2A3E
	colBtnDangerText     = 0x00A5A5FC // #FCA5A5

	colAccentBlue   = 0x00F8BD38 // #38BDF8
	colAccentGreen  = 0x0081B910 // #10B981
	colAccentAmber  = 0x000B9EF5 // #F59E0B
	colAccentRed    = 0x004444EF // #EF4444
	colPillGreenBg  = 0x00232C0D // #0D2C23
	colCheckBoxFill = 0x00EB6325 // #2563EB
)

type wndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type point struct {
	X int32
	Y int32
}

type sizeStruct struct {
	CX int32
	CY int32
}

type rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

type paintStruct struct {
	HDC         uintptr
	Erase       int32
	RcPaint     rect
	Restore     int32
	IncUpdate   int32
	RgbReserved [32]byte
}

type drawItemStruct struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HwndItem   uintptr
	HDC        uintptr
	RcItem     rect
	ItemData   uintptr
}

type msgStruct struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type initCommonControlsExStruct struct {
	Size uint32
	ICC  uint32
}

type notifyIconDataW struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	TimeoutVersion  uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GuidItem        [16]byte
	BalloonIcon     uintptr
}

type openFileNameW struct {
	StructSize    uint32
	Owner         uintptr
	Instance      uintptr
	Filter        *uint16
	CustomFilter  *uint16
	MaxCustFilter uint32
	FilterIndex   uint32
	File          *uint16
	MaxFile       uint32
	FileTitle     *uint16
	MaxFileTitle  uint32
	InitialDir    *uint16
	Title         *uint16
	Flags         uint32
	FileOffset    uint16
	FileExtension uint16
	DefExt        *uint16
	CustData      uintptr
	Hook          uintptr
	TemplateName  *uint16
	PvReserved    uintptr
	DwReserved    uint32
	FlagsEx       uint32
}

func u16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func makeIntResource(id uint16) uintptr { return uintptr(id) }

func EnablePerMonitorDPI() {
	if procSetProcessDpiAwarenessContext.Find() == nil {
		_, _, _ = procSetProcessDpiAwarenessContext.Call(^uintptr(3))
	}
	if procInitCommonControlsEx.Find() == nil {
		icc := initCommonControlsExStruct{Size: 8, ICC: 0x000040FF}
		_, _, _ = procInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))
	}
}

func ApplyDarkTitleBar(hwnd uintptr) {
	if procDwmSetWindowAttr.Find() != nil {
		return
	}
	dark := int32(1)
	// DWMWA_USE_IMMERSIVE_DARK_MODE = 20
	_, _, _ = procDwmSetWindowAttr.Call(hwnd, 20, uintptr(unsafe.Pointer(&dark)), 4)
	// DWMWA_CAPTION_COLOR = 35 (Win11+)
	caption := uint32(colCanvas)
	_, _, _ = procDwmSetWindowAttr.Call(hwnd, 35, uintptr(unsafe.Pointer(&caption)), 4)
	// DWMWA_BORDER_COLOR = 34 (Win11+)
	border := uint32(colCardBorder)
	_, _, _ = procDwmSetWindowAttr.Call(hwnd, 34, uintptr(unsafe.Pointer(&border)), 4)
}

func ApplyDarkComboTheme(hwnd uintptr) {
	if procSetWindowTheme.Find() == nil {
		_, _, _ = procSetWindowTheme.Call(hwnd, uintptr(unsafe.Pointer(u16("DarkMode_CFD"))), 0)
	}
}

func ApplyDarkScrollbarTheme(hwnd uintptr) {
	if procSetWindowTheme.Find() == nil {
		_, _, _ = procSetWindowTheme.Call(hwnd, uintptr(unsafe.Pointer(u16("DarkMode_Explorer"))), 0)
	}
}

func LoadEmbeddedAppIcon() uintptr {
	hInst, _, _ := procGetModuleHandleW.Call(0)
	cx, _, _ := procGetSystemMetrics.Call(smCxIcon)
	cy, _, _ := procGetSystemMetrics.Call(smCyIcon)
	if cx > 0 && cy > 0 && procLoadImageW.Find() == nil {
		if icon, _, _ := procLoadImageW.Call(hInst, makeIntResource(1), imageIcon, cx, cy, lrDefaultColor|lrShared); icon != 0 {
			return icon
		}
	}
	icon, _, _ := procLoadIconW.Call(hInst, makeIntResource(1))
	if icon != 0 {
		return icon
	}
	fallback, _, _ := procLoadIconW.Call(0, makeIntResource(idiApplication))
	return fallback
}

// LoadEmbeddedSmallIcon loads the small application icon sized for titlebars and the system tray.
func LoadEmbeddedSmallIcon() uintptr {
	hInst, _, _ := procGetModuleHandleW.Call(0)
	cx, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	cy, _, _ := procGetSystemMetrics.Call(smCySmIcon)
	if cx > 0 && cy > 0 && procLoadImageW.Find() == nil {
		if icon, _, _ := procLoadImageW.Call(hInst, makeIntResource(1), imageIcon, cx, cy, lrDefaultColor|lrShared); icon != 0 {
			return icon
		}
	}
	return LoadEmbeddedAppIcon()
}

func EnsureSingleInstance(className string, quickLaunch bool) (uintptr, bool) {
	hMutex, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(u16("Local\\AgyDesktopLauncher_V21"))))
	if err == errorAlreadyExists {
		if existing, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(u16(className))), 0); existing != 0 {
			msg := uintptr(wmAppShowExisting)
			if quickLaunch {
				msg = wmAppQuickLaunch
			}
			_, _, _ = procPostMessageW.Call(existing, msg, 0, 0)
		}
		return 0, false
	}
	return hMutex, true
}

func setWindowText(hwnd uintptr, text string) {
	_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(u16(text))))
}

func getWindowText(hwnd uintptr) string {
	length, _, _ := procGetWindowTextLengthW.Call(hwnd)
	buf := make([]uint16, length+2)
	_, _, _ = procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func createFont(heightPx int32, weight int32, face string) uintptr {
	f, _, _ := procCreateFontW.Call(
		uintptr(int64(heightPx)), 0, 0, 0,
		uintptr(weight), 0, 0, 0,
		1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(u16(face))),
	)
	return f
}

func applyFont(hwnd, hFont uintptr) {
	_, _, _ = procSendMessageW.Call(hwnd, wmSetFont, hFont, 1)
}

func showMessageBox(owner uintptr, title, body string, flags uintptr) int {
	ret, _, _ := procMessageBoxW.Call(owner, uintptr(unsafe.Pointer(u16(body))), uintptr(unsafe.Pointer(u16(title))), flags)
	return int(ret)
}

func calcWindowSizeForDpi(clientW, clientH int32, style, exStyle uintptr, dpi uint32) (int32, int32) {
	rc := rect{Right: clientW, Bottom: clientH}
	if dpi > 0 && procAdjustWindowRectExForDpi.Find() == nil {
		_, _, _ = procAdjustWindowRectExForDpi.Call(uintptr(unsafe.Pointer(&rc)), style, 0, exStyle, uintptr(dpi))
	} else {
		_, _, _ = procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), style, 0, exStyle)
	}
	return rc.Right - rc.Left, rc.Bottom - rc.Top
}

func getWindowWorkArea(hwnd uintptr) rect {
	if procMonitorFromWindow.Find() == nil && procGetMonitorInfoW.Find() == nil {
		hMon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
		if hMon != 0 {
			var mi monitorInfo
			mi.Size = uint32(unsafe.Sizeof(mi))
			if ret, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); ret != 0 {
				return mi.Work
			}
		}
	}
	scrW, _, _ := procGetSystemMetrics.Call(smCxScreen)
	scrH, _, _ := procGetSystemMetrics.Call(smCyScreen)
	return rect{Right: int32(scrW), Bottom: int32(scrH)}
}

func drawRoundBox(hdc uintptr, l, t, r, b, radius int32, fillCol, borderCol uint32) {
	brush, _, _ := procCreateSolidBrush.Call(uintptr(fillCol))
	pen, _, _ := procCreatePen.Call(psSolid, 1, uintptr(borderCol))
	oldBrush, _, _ := procSelectObject.Call(hdc, brush)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	_, _, _ = procRoundRect.Call(hdc, uintptr(l), uintptr(t), uintptr(r), uintptr(b), uintptr(radius), uintptr(radius))
	_, _, _ = procSelectObject.Call(hdc, oldBrush)
	_, _, _ = procSelectObject.Call(hdc, oldPen)
	_, _, _ = procDeleteObject.Call(brush)
	_, _, _ = procDeleteObject.Call(pen)
}

func drawTextRect(hdc uintptr, text string, rc *rect, font uintptr, color uint32, flags uintptr) {
	oldFont, _, _ := procSelectObject.Call(hdc, font)
	_, _, _ = procSetBkMode.Call(hdc, 1)
	_, _, _ = procSetTextColor.Call(hdc, uintptr(color))
	u, _ := syscall.UTF16FromString(text)
	n := len(u) - 1
	if n > 0 {
		_, _, _ = procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(n), uintptr(unsafe.Pointer(rc)), flags)
	}
	_, _, _ = procSelectObject.Call(hdc, oldFont)
}

func browseExeDialog(owner uintptr, current string) string {
	filterUTF16 := []uint16{}
	for _, seg := range []string{"可执行程序 (*.exe)", "*.exe", "所有文件 (*.*)", "*.*"} {
		u, _ := syscall.UTF16FromString(seg)
		filterUTF16 = append(filterUTF16, u...)
	}
	filterUTF16 = append(filterUTF16, 0)

	fileBuf := make([]uint16, 1024)
	if current != "" {
		curU, _ := syscall.UTF16FromString(current)
		copy(fileBuf, curU)
	}

	var ofn openFileNameW
	ofn.StructSize = uint32(unsafe.Sizeof(ofn))
	ofn.Owner = owner
	ofn.Filter = &filterUTF16[0]
	ofn.FilterIndex = 1
	ofn.File = &fileBuf[0]
	ofn.MaxFile = uint32(len(fileBuf))
	ofn.Title = u16("选择客户端主程序")
	ofn.Flags = ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir

	ret, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return ""
	}
	return syscall.UTF16ToString(fileBuf)
}
