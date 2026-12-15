//go:build windows

package ui

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"agy-unlocker/internal/config"
	"agy-unlocker/internal/launcher"
	"agy-unlocker/internal/proxy"
	"agy-unlocker/internal/upstream"
)

const MainWindowClass = "AgyDesktopLauncherWndV23"

const (
	baseClientW = 680
	baseClientH = 582

	idBtnBrowse   = 101
	idCmbUpstream = 102
	idBtnSaveCfg  = 103
	idChkCompat   = 104
	idChkRelaxed  = 105
	idChkMinTray  = 106
	idBtnProbe    = 107
	idBtnLaunch   = 108
	idBtnOpenDir  = 109
	idBtnQuit     = 110
	idChkWSL      = 111

	menuShow    = 201
	menuLaunch  = 202
	menuOpenDir = 203
	menuExit    = 204
)

type App struct {
	store     *config.Store
	gateway   *proxy.Server
	startTray bool

	hInst       uintptr
	hwnd        uintptr
	hIcon       uintptr
	hIconSm     uintptr
	logoBmp     uintptr
	logoSize    int32
	canvasBrush uintptr
	cardBrush   uintptr
	inputBrush  uintptr

	fontTitle   uintptr
	fontSection uintptr
	fontRegular uintptr
	fontBold    uintptr
	fontSmall   uintptr
	dpi         int32

	edtExePath     uintptr
	btnBrowse      uintptr
	cmbUpstream    uintptr
	edtManualProxy uintptr
	btnSaveCfg     uintptr
	chkCompat      uintptr
	chkRelaxed     uintptr
	chkWSL         uintptr
	chkMinTray     uintptr
	btnProbe       uintptr
	btnLaunch      uintptr
	btnOpenDir     uintptr
	btnQuit        uintptr
	edtLogs        uintptr

	valCompat  bool
	valRelaxed bool
	valWSL     bool
	valMinTray bool

	trayAdded     bool
	balloonShown  bool
	quitting      bool
	resizing      bool
	lastLogJoined string

	probeMu   sync.Mutex
	probeText string
}

var activeApp *App

func NewApp(store *config.Store, gateway *proxy.Server, startMinimizedToTray bool) *App {
	return &App{
		store:     store,
		gateway:   gateway,
		startTray: startMinimizedToTray,
		dpi:       96,
		probeText: "点击右侧“测试连接”检测当前网络延迟",
	}
}

func (a *App) NotifyRefresh() {
	if a.hwnd != 0 {
		_, _, _ = procPostMessageW.Call(a.hwnd, wmAppRefresh, 0, 0)
	}
}

func (a *App) px(v int32) int32 {
	return (v*a.dpi + 48) / 96
}

func (a *App) mainWindowStyle() uintptr {
	return wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsClipChildren
}

func (a *App) recreateFonts() {
	for _, old := range []uintptr{a.fontTitle, a.fontSection, a.fontRegular, a.fontBold, a.fontSmall} {
		if old != 0 {
			procDeleteObject.Call(old)
		}
	}
	a.fontTitle = createFont(-a.px(20), 700, "Segoe UI")
	a.fontSection = createFont(-a.px(12), 600, "Segoe UI")
	a.fontRegular = createFont(-a.px(14), 400, "Segoe UI")
	a.fontBold = createFont(-a.px(15), 600, "Segoe UI")
	a.fontSmall = createFont(-a.px(12), 400, "Segoe UI")
}

func (a *App) layoutControls() {
	a.recreateFonts()

	place := func(ctrl uintptr, x, y, w, h int32, font uintptr) {
		if ctrl == 0 {
			return
		}
		_, _, _ = procMoveWindow.Call(ctrl, uintptr(a.px(x)), uintptr(a.px(y)), uintptr(a.px(w)), uintptr(a.px(h)), 1)
		if font != 0 {
			applyFont(ctrl, font)
		}
	}

	// Card 1 probe button
	place(a.btnProbe, 558, 146, 90, 28, a.fontRegular)

	// Card 2 configuration controls
	place(a.edtExePath, 108, 224, 456, 28, a.fontRegular)
	place(a.btnBrowse, 574, 224, 74, 28, a.fontRegular)
	place(a.cmbUpstream, 108, 264, 186, 150, a.fontRegular)
	place(a.edtManualProxy, 376, 264, 188, 28, a.fontRegular)
	place(a.btnSaveCfg, 574, 264, 74, 28, a.fontRegular)

	place(a.chkCompat, 34, 304, 132, 24, a.fontRegular)
	place(a.chkRelaxed, 172, 304, 132, 24, a.fontRegular)
	place(a.chkWSL, 310, 304, 132, 24, a.fontRegular)
	place(a.chkMinTray, 448, 304, 200, 24, a.fontRegular)

	// Action bar
	place(a.btnLaunch, 18, 348, 386, 40, a.fontBold)
	place(a.btnOpenDir, 416, 348, 130, 40, a.fontRegular)
	place(a.btnQuit, 558, 348, 104, 40, a.fontRegular)

	// Card 3 flow log box (expanded height for clear step-by-step logs)
	place(a.edtLogs, 32, 426, 616, 126, a.fontSmall)
}

func (a *App) Run() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	activeApp = a
	a.hInst, _, _ = procGetModuleHandleW.Call(0)
	a.hIcon = LoadEmbeddedAppIcon()
	a.hIconSm = LoadEmbeddedSmallIcon()
	a.canvasBrush, _, _ = procCreateSolidBrush.Call(colCanvas)
	a.cardBrush, _, _ = procCreateSolidBrush.Call(colCard)
	a.inputBrush, _, _ = procCreateSolidBrush.Call(colInputBg)

	defer func() {
		for _, obj := range []uintptr{a.logoBmp, a.canvasBrush, a.cardBrush, a.inputBrush, a.fontTitle, a.fontSection, a.fontRegular, a.fontBold, a.fontSmall} {
			if obj != 0 {
				procDeleteObject.Call(obj)
			}
		}
	}()

	cursor, _, _ := procLoadCursorW.Call(0, makeIntResource(idcArrow))
	className := u16(MainWindowClass)
	wc := wndClassExW{
		WndProc:    syscall.NewCallback(wndProcBridge),
		Instance:   a.hInst,
		Icon:       a.hIcon,
		Cursor:     cursor,
		Background: a.canvasBrush,
		ClassName:  className,
		IconSm:     a.hIconSm,
	}
	wc.Size = uint32(unsafe.Sizeof(wc))

	atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return fmt.Errorf("RegisterClassExW failed: %w", err)
	}

	style := a.mainWindowStyle()
	w, h := calcWindowSizeForDpi(baseClientW, baseClientH, style, wsExAppWindow, 96)
	scrW, _, _ := procGetSystemMetrics.Call(smCxScreen)
	scrH, _, _ := procGetSystemMetrics.Call(smCyScreen)

	hwnd, _, createErr := procCreateWindowExW.Call(
		wsExAppWindow,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(u16("Antigravity 启动助手 v2.4"))),
		style,
		uintptr((int32(scrW)-w)/2),
		uintptr((int32(scrH)-h)/2),
		uintptr(w),
		uintptr(h),
		0, 0, a.hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW failed: %w", createErr)
	}
	a.hwnd = hwnd
	ApplyDarkTitleBar(hwnd)

	a.addTrayIcon()
	defer a.removeTrayIcon()

	if a.startTray {
		_, _, _ = procShowWindow.Call(hwnd, swHide)
	} else {
		_, _, _ = procShowWindow.Call(hwnd, swShow)
		_, _, _ = procUpdateWindow.Call(hwnd)
	}

	var m msgStruct
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		isDlg, _, _ := procIsDialogMessageW.Call(a.hwnd, uintptr(unsafe.Pointer(&m)))
		if isDlg == 0 {
			_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
	return nil
}

func wndProcBridge(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if activeApp != nil {
		return activeApp.wndProc(hwnd, msg, wParam, lParam)
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func (a *App) createChild(class, text string, style uintptr, id uintptr) uintptr {
	ctrl, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(u16(class))),
		uintptr(unsafe.Pointer(u16(text))),
		wsChild|wsVisible|style,
		0, 0, 10, 10,
		a.hwnd,
		id,
		a.hInst,
		0,
	)
	return ctrl
}

func (a *App) buildControls(hwnd uintptr) {
	a.hwnd = hwnd
	if procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(hwnd); d >= 96 && d <= 480 {
			a.dpi = int32(d)
		}
	}

	// Size window accurately for actual monitor DPI and center inside that monitor's work area
	style := a.mainWindowStyle()
	ww, wh := calcWindowSizeForDpi(a.px(baseClientW), a.px(baseClientH), style, wsExAppWindow, uint32(a.dpi))
	work := getWindowWorkArea(hwnd)
	posX := work.Left + ((work.Right - work.Left) - ww) / 2
	posY := work.Top + ((work.Bottom - work.Top) - wh) / 2
	_, _, _ = procSetWindowPos.Call(hwnd, 0, uintptr(posX), uintptr(posY), uintptr(ww), uintptr(wh), swpNoZOrder|swpNoActivate)

	// Create all child controls first, then position & scale uniformly via layoutControls()
	a.btnProbe = a.createChild("BUTTON", "测试连接", wsTabStop|bsOwnerDraw, idBtnProbe)

	a.edtExePath = a.createChild("EDIT", "", wsTabStop|wsBorder|esAutoHScroll, 0)
	a.btnBrowse = a.createChild("BUTTON", "浏览...", wsTabStop|bsOwnerDraw, idBtnBrowse)

	a.cmbUpstream = a.createChild("COMBOBOX", "", wsTabStop|cbsDropDownList, idCmbUpstream)
	ApplyDarkComboTheme(a.cmbUpstream)
	for _, opt := range []string{"自动跟随系统代理", "手动指定代理地址", "直连网络"} {
		_, _, _ = procSendMessageW.Call(a.cmbUpstream, cbAddString, 0, uintptr(unsafe.Pointer(u16(opt))))
	}
	a.edtManualProxy = a.createChild("EDIT", "", wsTabStop|wsBorder|esAutoHScroll, 0)
	a.btnSaveCfg = a.createChild("BUTTON", "保存", wsTabStop|bsOwnerDraw, idBtnSaveCfg)

	a.chkCompat = a.createChild("BUTTON", "标准兼容模式", wsTabStop|bsOwnerDraw, idChkCompat)
	a.chkRelaxed = a.createChild("BUTTON", "宽松证书模式", wsTabStop|bsOwnerDraw, idChkRelaxed)
	a.chkWSL = a.createChild("BUTTON", "WSL 兼容模式", wsTabStop|bsOwnerDraw, idChkWSL)
	a.chkMinTray = a.createChild("BUTTON", "关闭时最小化到托盘", wsTabStop|bsOwnerDraw, idChkMinTray)

	a.btnLaunch = a.createChild("BUTTON", "启动 Antigravity", wsTabStop|bsOwnerDraw, idBtnLaunch)
	a.btnOpenDir = a.createChild("BUTTON", "打开数据目录", wsTabStop|bsOwnerDraw, idBtnOpenDir)
	a.btnQuit = a.createChild("BUTTON", "退出程序", wsTabStop|bsOwnerDraw, idBtnQuit)

	a.edtLogs = a.createChild("EDIT", "", wsTabStop|wsVScroll|esMultiLine|esAutoVScroll|esReadOnly, 0)
	ApplyDarkScrollbarTheme(a.edtLogs)

	a.layoutControls()
	a.loadSettingsIntoUI()
	a.refreshView()
}

func (a *App) syncWindowScaleForDpi(hwnd uintptr, newDpi int32, usePos bool, posX, posY int32) {
	if newDpi < 72 || newDpi > 480 || a.resizing {
		return
	}
	a.resizing = true
	defer func() { a.resizing = false }()

	a.dpi = newDpi
	style := a.mainWindowStyle()
	ww, wh := calcWindowSizeForDpi(a.px(baseClientW), a.px(baseClientH), style, wsExAppWindow, uint32(a.dpi))
	flags := uintptr(swpNoZOrder | swpNoActivate)
	if !usePos {
		flags |= swpNoMove
	}
	_, _, _ = procSetWindowPos.Call(hwnd, 0, uintptr(posX), uintptr(posY), uintptr(ww), uintptr(wh), flags)
	a.layoutControls()
	_, _, _ = procRedrawWindow.Call(hwnd, 0, 0, rdwInvalidate|rdwErase|rdwAllChildren|rdwUpdateNow)
}

func (a *App) handleDpiChanged(hwnd uintptr, wParam, lParam uintptr) {
	newDpi := int32(wParam & 0xFFFF)
	if newDpi < 72 || newDpi > 480 {
		return
	}
	var posX, posY int32
	usePos := false
	if lParam != 0 {
		sug := (*rect)(unsafe.Pointer(lParam))
		posX, posY = sug.Left, sug.Top
		usePos = true
	}
	a.syncWindowScaleForDpi(hwnd, newDpi, usePos, posX, posY)
}

func (a *App) loadSettingsIntoUI() {
	cfg := a.store.Get()
	detected := launcher.DetectClientExe(cfg.ClientPath)
	if detected != "" && cfg.ClientPath == "" {
		cfg.ClientPath = detected
		_ = a.store.Save(cfg)
	}
	setWindowText(a.edtExePath, detected)
	setWindowText(a.edtManualProxy, cfg.ManualUpstream)

	sel := 0
	switch cfg.UpstreamMode {
	case config.UpstreamManual:
		sel = 1
	case config.UpstreamDirect:
		sel = 2
	}
	_, _, _ = procSendMessageW.Call(a.cmbUpstream, cbSetCurSel, uintptr(sel), 0)
	a.syncManualEnabled(sel)

	a.valCompat = cfg.CompatChannel
	a.valRelaxed = cfg.RelaxedCert
	a.valWSL = cfg.WSLCompat
	a.valMinTray = cfg.MinimizeToTray
}

func (a *App) syncManualEnabled(sel int) {
	en := uintptr(0)
	if sel == 1 {
		en = 1
	}
	_, _, _ = procEnableWindow.Call(a.edtManualProxy, en)
}

func (a *App) collectAndSaveSettings() config.Settings {
	cfg := a.store.Get()
	cfg.ClientPath = strings.TrimSpace(getWindowText(a.edtExePath))
	cfg.ManualUpstream = strings.TrimSpace(getWindowText(a.edtManualProxy))
	sel, _, _ := procSendMessageW.Call(a.cmbUpstream, cbGetCurSel, 0, 0)
	switch sel {
	case 1:
		cfg.UpstreamMode = config.UpstreamManual
	case 2:
		cfg.UpstreamMode = config.UpstreamDirect
	default:
		cfg.UpstreamMode = config.UpstreamAuto
	}
	cfg.CompatChannel = a.valCompat
	cfg.RelaxedCert = a.valRelaxed
	cfg.WSLCompat = a.valWSL
	cfg.MinimizeToTray = a.valMinTray
	_ = a.store.Save(cfg)
	a.refreshView()
	return cfg
}

func (a *App) refreshView() {
	if a.gateway == nil || a.hwnd == 0 {
		return
	}
	snap := a.gateway.Snapshot()
	joined := strings.Join(snap.RecentLogs, "\r\n")
	if joined != a.lastLogJoined {
		a.lastLogJoined = joined
		setWindowText(a.edtLogs, joined)
		n := uintptr(len(joined))
		_, _, _ = procSendMessageW.Call(a.edtLogs, emSetSel, n, n)
		_, _, _ = procSendMessageW.Call(a.edtLogs, emScrollCaret, 0, 0)
	}
	_, _, _ = procInvalidateRect.Call(a.hwnd, 0, 1)
}

func (a *App) paintCanvas(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	snap := a.gateway.Snapshot()

	_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&ps.RcPaint)), a.canvasBrush)

	// Header brand logo + Title + Top-corner notice
	a.drawHeaderLogo(hdc)
	rcTitle := rect{Left: a.px(66), Top: a.px(13), Right: a.px(464), Bottom: a.px(37)}
	drawTextRect(hdc, "Antigravity 启动助手", &rcTitle, a.fontTitle, colTextPrimary, dtLeft|dtVCenter|dtSingleLine)
	rcSub := rect{Left: a.px(66), Top: a.px(38), Right: a.px(468), Bottom: a.px(57)}
	drawTextRect(hdc, "学AI和技术加QQ群：971026075", &rcSub, a.fontRegular, colAccentBlue, dtLeft|dtVCenter|dtSingleLine)

	// Right header live pill
	drawRoundBox(hdc, a.px(476), a.px(20), a.px(662), a.px(48), a.px(14), colPillGreenBg, colAccentGreen)
	dotBrush, _, _ := procCreateSolidBrush.Call(colAccentGreen)
	dotPen, _, _ := procCreatePen.Call(psSolid, 1, colAccentGreen)
	oldB, _, _ := procSelectObject.Call(hdc, dotBrush)
	oldP, _, _ := procSelectObject.Call(hdc, dotPen)
	_, _, _ = procEllipse.Call(hdc, uintptr(a.px(490)), uintptr(a.px(30)), uintptr(a.px(498)), uintptr(a.px(38)))
	_, _, _ = procSelectObject.Call(hdc, oldB)
	_, _, _ = procSelectObject.Call(hdc, oldP)
	_, _, _ = procDeleteObject.Call(dotBrush)
	_, _, _ = procDeleteObject.Call(dotPen)

	rcPill := rect{Left: a.px(504), Top: a.px(20), Right: a.px(656), Bottom: a.px(48)}
	drawTextRect(hdc, fmt.Sprintf("服务运行中 · :%d", snap.ListenPort), &rcPill, a.fontSmall, colAccentGreen, dtLeft|dtVCenter|dtSingleLine)

	// Card 1: Status & Connectivity (y=68..184)
	drawRoundBox(hdc, a.px(18), a.px(68), a.px(662), a.px(184), a.px(12), colCard, colCardBorder)
	accentCol := uint32(colAccentBlue)
	switch snap.DiagLevel {
	case proxy.DiagSuccess:
		accentCol = colAccentGreen
	case proxy.DiagPending:
		accentCol = colAccentAmber
	case proxy.DiagRejected:
		accentCol = colAccentRed
	}
	drawRoundBox(hdc, a.px(28), a.px(82), a.px(33), a.px(124), a.px(4), accentCol, accentCol)

	rcDiagT := rect{Left: a.px(44), Top: a.px(80), Right: a.px(646), Bottom: a.px(104)}
	drawTextRect(hdc, snap.DiagTitle, &rcDiagT, a.fontBold, colTextPrimary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	rcDiagD := rect{Left: a.px(44), Top: a.px(104), Right: a.px(646), Bottom: a.px(124)}
	drawTextRect(hdc, snap.DiagDetail, &rcDiagD, a.fontSmall, colTextSecondary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

	divPen, _, _ := procCreatePen.Call(psSolid, 1, colCardBorder)
	oldDiv, _, _ := procSelectObject.Call(hdc, divPen)
	_, _, _ = procMoveToEx.Call(hdc, uintptr(a.px(32)), uintptr(a.px(136)), 0)
	_, _, _ = procLineTo.Call(hdc, uintptr(a.px(648)), uintptr(a.px(136)))
	_, _, _ = procSelectObject.Call(hdc, oldDiv)
	_, _, _ = procDeleteObject.Call(divPen)

	a.probeMu.Lock()
	pt := a.probeText
	a.probeMu.Unlock()
	netLine := snap.UpstreamRoute
	if snap.WSLCompat {
		if snap.WSLMirrored {
			netLine += "  [WSL: 镜像模式]"
		} else if len(snap.WSLBindAddrs) > 0 {
			netLine += "  [WSL: " + snap.WSLBindAddrs[0] + "]"
		}
	}
	rcNet1 := rect{Left: a.px(32), Top: a.px(144), Right: a.px(548), Bottom: a.px(161)}
	drawTextRect(hdc, "当前网络: "+netLine, &rcNet1, a.fontSmall, colTextSecondary, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	rcNet2 := rect{Left: a.px(32), Top: a.px(161), Right: a.px(548), Bottom: a.px(178)}
	drawTextRect(hdc, "连接状态: "+pt, &rcNet2, a.fontSmall, colTextMuted, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

	// Card 2: Settings (y=196..336)
	drawRoundBox(hdc, a.px(18), a.px(196), a.px(662), a.px(336), a.px(12), colCard, colCardBorder)
	rcSec2 := rect{Left: a.px(32), Top: a.px(204), Right: a.px(240), Bottom: a.px(220)}
	drawTextRect(hdc, "基础配置", &rcSec2, a.fontSection, colTextSecondary, dtLeft|dtVCenter|dtSingleLine)

	rcL1 := rect{Left: a.px(32), Top: a.px(224), Right: a.px(102), Bottom: a.px(252)}
	drawTextRect(hdc, "客户端路径", &rcL1, a.fontRegular, colTextSecondary, dtLeft|dtVCenter|dtSingleLine)
	rcL2 := rect{Left: a.px(32), Top: a.px(264), Right: a.px(102), Bottom: a.px(292)}
	drawTextRect(hdc, "上游模式", &rcL2, a.fontRegular, colTextSecondary, dtLeft|dtVCenter|dtSingleLine)
	rcL3 := rect{Left: a.px(304), Top: a.px(264), Right: a.px(372), Bottom: a.px(292)}
	drawTextRect(hdc, "代理地址", &rcL3, a.fontRegular, colTextSecondary, dtLeft|dtVCenter|dtSingleLine)

	// Card 3: Expanded Activity Log (y=400..564)
	drawRoundBox(hdc, a.px(18), a.px(400), a.px(662), a.px(564), a.px(12), colCard, colCardBorder)
	rcSec3 := rect{Left: a.px(32), Top: a.px(407), Right: a.px(260), Bottom: a.px(423)}
	drawTextRect(hdc, "流程执行日志", &rcSec3, a.fontSection, colTextSecondary, dtLeft|dtVCenter|dtSingleLine)
}

func (a *App) drawOwnerItem(dis *drawItemStruct) {
	id := int(dis.CtlID)
	rc := dis.RcItem
	pressed := (dis.ItemState & odsSelected) != 0
	disabled := (dis.ItemState & odsDisabled) != 0
	label := getWindowText(dis.HwndItem)

	if id == idChkCompat || id == idChkRelaxed || id == idChkWSL || id == idChkMinTray {
		_, _, _ = procFillRect.Call(dis.HDC, uintptr(unsafe.Pointer(&rc)), a.cardBrush)
		checked := (id == idChkCompat && a.valCompat) ||
			(id == idChkRelaxed && a.valRelaxed) ||
			(id == idChkWSL && a.valWSL) ||
			(id == idChkMinTray && a.valMinTray)

		boxSz := a.px(16)
		by := rc.Top + (rc.Bottom-rc.Top-boxSz)/2
		bx := rc.Left + a.px(2)
		if checked {
			drawRoundBox(dis.HDC, bx, by, bx+boxSz, by+boxSz, a.px(5), colCheckBoxFill, colCheckBoxFill)
			pen, _, _ := procCreatePen.Call(psSolid, uintptr(a.px(2)), colTextPrimary)
			oldP, _, _ := procSelectObject.Call(dis.HDC, pen)
			_, _, _ = procMoveToEx.Call(dis.HDC, uintptr(bx+a.px(4)), uintptr(by+a.px(8)), 0)
			_, _, _ = procLineTo.Call(dis.HDC, uintptr(bx+a.px(7)), uintptr(by+a.px(11)))
			_, _, _ = procLineTo.Call(dis.HDC, uintptr(bx+a.px(12)), uintptr(by+a.px(5)))
			_, _, _ = procSelectObject.Call(dis.HDC, oldP)
			_, _, _ = procDeleteObject.Call(pen)
		} else {
			drawRoundBox(dis.HDC, bx, by, bx+boxSz, by+boxSz, a.px(5), colInputBg, colBtnSecBorder)
		}
		rcTxt := rect{Left: bx + boxSz + a.px(8), Top: rc.Top, Right: rc.Right, Bottom: rc.Bottom}
		drawTextRect(dis.HDC, label, &rcTxt, a.fontRegular, colTextPrimary, dtLeft|dtVCenter|dtSingleLine)
		return
	}

	parentBrush := a.cardBrush
	if id == idBtnLaunch || id == idBtnOpenDir || id == idBtnQuit {
		parentBrush = a.canvasBrush
	}
	_, _, _ = procFillRect.Call(dis.HDC, uintptr(unsafe.Pointer(&rc)), parentBrush)

	var fillCol, borderCol, textCol uint32
	font := a.fontRegular
	switch id {
	case idBtnLaunch:
		fillCol, borderCol, textCol = colBtnPrimary, colBtnPrimary, colTextPrimary
		if pressed {
			fillCol, borderCol = colBtnPrimaryPressed, colBtnPrimaryPressed
		}
		font = a.fontBold
	case idBtnQuit:
		fillCol, borderCol, textCol = colBtnDanger, colBtnDangerBorder, colBtnDangerText
		if pressed {
			fillCol = colBtnDangerPressed
		}
	default:
		fillCol, borderCol, textCol = colBtnSec, colBtnSecBorder, colTextPrimary
		if pressed {
			fillCol = colBtnSecPressed
		}
	}
	if disabled {
		textCol = colTextMuted
	}

	drawRoundBox(dis.HDC, rc.Left, rc.Top, rc.Right, rc.Bottom, a.px(8), fillCol, borderCol)
	drawTextRect(dis.HDC, label, &rc, font, textCol, dtCenter|dtVCenter|dtSingleLine)
}

func (a *App) handleLaunchClicked() {
	cfg := a.collectAndSaveSettings()
	a.gateway.AppendUserLog("[启动] 正在检查客户端运行状态...")
	if launcher.IsClientRunning() {
		a.gateway.AppendUserLog("[启动] 检测到客户端已在运行，等待用户确认是否继续")
		ans := showMessageBox(
			a.hwnd,
			"客户端正在运行",
			"检测到客户端当前已在运行中。\n\n若原窗口未通过本助手启动，请先关闭原窗口后再点击“确定”，否则新网络配置不会生效。\n\n仍要立即启动吗？",
			mbOKCancel|mbIconWarning,
		)
		if ans != idOK {
			a.gateway.AppendUserLog("[启动] 已取消本次启动（请先退出旧窗口后重试）")
			return
		}
	}
	snap := a.gateway.Snapshot()
	certLabel := "标准本地证书"
	if cfg.RelaxedCert {
		certLabel = "宽松证书模式"
	}
	launchURL := a.gateway.EffectiveProxyURL()
	wslNote := ""
	if cfg.WSLCompat {
		wslNote = ", WSL透传已开启"
	}
	a.gateway.AppendUserLog(fmt.Sprintf("[启动] 正在注入本地转发通道 (%s, %s%s) 并拉起客户端...", launchURL, certLabel, wslNote))
	if err := launcher.Launch(cfg.ClientPath, launchURL, snap.CACertPath, cfg); err != nil {
		a.gateway.AppendUserLog("[启动] 拉起客户端失败：" + err.Error())
		showMessageBox(a.hwnd, "启动提示", err.Error(), mbOK|mbIconError)
		return
	}
	a.gateway.AppendUserLog("[启动] 客户端已启动，等待客户端建立连接与登录校验...")
}

func (a *App) handleProbeClicked() {
	cfg := a.collectAndSaveSettings()
	route := upstream.Resolve(cfg, a.gateway.Port())
	_, _, _ = procEnableWindow.Call(a.btnProbe, 0)
	a.probeMu.Lock()
	a.probeText = "正在检测云端连通性..."
	a.probeMu.Unlock()
	a.gateway.AppendUserLog("[测速] 开始经由 " + route.Display() + " 检测云端加密连接...")
	a.refreshView()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		dur, err := upstream.ProbeRemoteTLS(ctx, route)
		a.probeMu.Lock()
		if err != nil {
			a.probeText = "连接失败，请检查上游代理是否开启"
		} else {
			a.probeText = fmt.Sprintf("连接正常 (延迟 %d ms)", dur.Milliseconds())
		}
		a.probeMu.Unlock()
		if err != nil {
			a.gateway.AppendUserLog("[测速] 云端连接失败，请检查上游代理端口是否正常开启")
		} else {
			a.gateway.AppendUserLog(fmt.Sprintf("[测速] 云端握手成功，耗时 %d ms，网络通道畅通", dur.Milliseconds()))
		}
		if a.hwnd != 0 {
			_, _, _ = procPostMessageW.Call(a.hwnd, wmAppProbeDone, 0, 0)
		}
	}()
}

func (a *App) addTrayIcon() {
	var nid notifyIconDataW
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd = a.hwnd
	nid.ID = 1
	nid.Flags = nifMessage | nifIcon | nifTip
	nid.CallbackMessage = wmAppTray
	nid.Icon = a.hIconSm
	if nid.Icon == 0 {
		nid.Icon = a.hIcon
	}
	tip, _ := syscall.UTF16FromString(fmt.Sprintf("Antigravity 启动助手 (:%d)", a.gateway.Port()))
	copy(nid.Tip[:], tip)
	ret, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	a.trayAdded = ret != 0
}

func (a *App) showTrayBalloon(title, info string) {
	if !a.trayAdded {
		return
	}
	var nid notifyIconDataW
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd = a.hwnd
	nid.ID = 1
	nid.Flags = nifInfo
	t, _ := syscall.UTF16FromString(title)
	b, _ := syscall.UTF16FromString(info)
	copy(nid.InfoTitle[:], t)
	copy(nid.Info[:], b)
	nid.InfoFlags = 1
	_, _, _ = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (a *App) removeTrayIcon() {
	if !a.trayAdded {
		return
	}
	var nid notifyIconDataW
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd = a.hwnd
	nid.ID = 1
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	a.trayAdded = false
}

func (a *App) showTrayMenu() {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuShow, uintptr(unsafe.Pointer(u16("显示主窗口"))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuLaunch, uintptr(unsafe.Pointer(u16("启动 Antigravity"))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuOpenDir, uintptr(unsafe.Pointer(u16("打开数据目录"))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuExit, uintptr(unsafe.Pointer(u16("退出程序"))))

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(a.hwnd)
	_, _, _ = procTrackPopupMenu.Call(hMenu, tpmRightButton|tpmBottomAlign, uintptr(pt.X), uintptr(pt.Y), 0, a.hwnd, 0)
}

func (a *App) restoreWindow() {
	_, _, _ = procShowWindow.Call(a.hwnd, swShow)
	_, _, _ = procShowWindow.Call(a.hwnd, swRestore)
	if procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(a.hwnd); d >= 72 && d <= 480 && int32(d) != a.dpi {
			a.syncWindowScaleForDpi(a.hwnd, int32(d), false, 0, 0)
		}
	}
	_, _, _ = procSetForegroundWindow.Call(a.hwnd)
	a.refreshView()
}

func (a *App) wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmCreate:
		a.buildControls(hwnd)
		return 0

	case wmGetDpiScaledSz:
		newDpi := int32(wParam & 0xFFFF)
		if newDpi >= 72 && newDpi <= 480 && lParam != 0 {
			sz := (*sizeStruct)(unsafe.Pointer(lParam))
			cw := (baseClientW*newDpi + 48) / 96
			ch := (baseClientH*newDpi + 48) / 96
			ww, wh := calcWindowSizeForDpi(cw, ch, a.mainWindowStyle(), wsExAppWindow, uint32(newDpi))
			sz.CX = ww
			sz.CY = wh
			return 1
		}
		return 0

	case wmDpiChanged:
		a.handleDpiChanged(hwnd, wParam, lParam)
		return 0

	case wmDisplayChange:
		if procGetDpiForWindow.Find() == nil {
			if curDpi, _, _ := procGetDpiForWindow.Call(hwnd); curDpi >= 72 && curDpi <= 480 {
				a.syncWindowScaleForDpi(hwnd, int32(curDpi), false, 0, 0)
			}
		}
		return 0

	case wmSize:
		if wParam == 0 && !a.resizing && a.edtLogs != 0 {
			var curDpi int32 = a.dpi
			if procGetDpiForWindow.Find() == nil {
				if d, _, _ := procGetDpiForWindow.Call(hwnd); d >= 72 && d <= 480 {
					curDpi = int32(d)
				}
			}
			var cr rect
			_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr)))
			expW := (baseClientW*curDpi + 48) / 96
			expH := (baseClientH*curDpi + 48) / 96
			dw := cr.Right - cr.Left - expW
			dh := cr.Bottom - cr.Top - expH
			if curDpi != a.dpi || dw > 4 || dw < -4 || dh > 4 || dh < -4 {
				a.syncWindowScaleForDpi(hwnd, curDpi, false, 0, 0)
			}
		}
		return 0

	case wmEraseBkgnd:
		return 1

	case wmPaint:
		a.paintCanvas(hwnd)
		return 0

	case wmDrawItem:
		if lParam != 0 {
			dis := (*drawItemStruct)(unsafe.Pointer(lParam))
			a.drawOwnerItem(dis)
			return 1
		}

	case wmCtlColorEdit, wmCtlColorListBx:
		_, _, _ = procSetBkColor.Call(wParam, colInputBg)
		_, _, _ = procSetTextColor.Call(wParam, colTextPrimary)
		return a.inputBrush

	case wmCtlColorStatic:
		if lParam == a.edtLogs {
			_, _, _ = procSetBkColor.Call(wParam, colInputBg)
			_, _, _ = procSetTextColor.Call(wParam, colTextLog)
			return a.inputBrush
		}
		_, _, _ = procSetBkMode.Call(wParam, 1)
		_, _, _ = procSetBkColor.Call(wParam, colCard)
		_, _, _ = procSetTextColor.Call(wParam, colTextPrimary)
		return a.cardBrush

	case wmCtlColorBtn:
		_, _, _ = procSetBkMode.Call(wParam, 1)
		return a.cardBrush

	case wmCommand:
		id := int(wParam & 0xffff)
		code := int((wParam >> 16) & 0xffff)
		switch id {
		case idBtnBrowse:
			if chosen := browseExeDialog(hwnd, getWindowText(a.edtExePath)); chosen != "" {
				setWindowText(a.edtExePath, chosen)
				a.collectAndSaveSettings()
				a.gateway.AppendUserLog("[配置] 已更新客户端路径")
			}
		case idCmbUpstream:
			if code == cbnSelChange {
				sel, _, _ := procSendMessageW.Call(a.cmbUpstream, cbGetCurSel, 0, 0)
				a.syncManualEnabled(int(sel))
				cfg := a.collectAndSaveSettings()
				route := upstream.Resolve(cfg, a.gateway.Port())
				a.gateway.AppendUserLog("[配置] 上游网络已切换为：" + route.Display())
			}
		case idBtnSaveCfg:
			cfg := a.collectAndSaveSettings()
			a.gateway.SyncWSLListeners()
			route := upstream.Resolve(cfg, a.gateway.Port())
			a.gateway.AppendUserLog("[配置] 设置已保存，当前上游：" + route.Display())
		case idChkCompat:
			a.valCompat = !a.valCompat
			a.collectAndSaveSettings()
			_, _, _ = procInvalidateRect.Call(a.chkCompat, 0, 1)
		case idChkRelaxed:
			a.valRelaxed = !a.valRelaxed
			a.collectAndSaveSettings()
			_, _, _ = procInvalidateRect.Call(a.chkRelaxed, 0, 1)
		case idChkWSL:
			a.valWSL = !a.valWSL
			cfg := a.collectAndSaveSettings()
			a.gateway.SyncWSLListeners()
			if cfg.WSLCompat {
				a.gateway.AppendUserLog("[配置] 已开启 WSL 兼容模式（将监听 WSL 网卡并透传配置至 WSL）")
			} else {
				a.gateway.AppendUserLog("[配置] 已关闭 WSL 兼容模式，仅监听本机 127.0.0.1")
			}
			_, _, _ = procInvalidateRect.Call(a.chkWSL, 0, 1)
		case idChkMinTray:
			a.valMinTray = !a.valMinTray
			a.collectAndSaveSettings()
			_, _, _ = procInvalidateRect.Call(a.chkMinTray, 0, 1)
		case idBtnProbe:
			a.handleProbeClicked()
		case idBtnLaunch, menuLaunch:
			a.handleLaunchClicked()
		case idBtnOpenDir, menuOpenDir:
			_ = launcher.ShellOpen(a.store.DataDir())
		case menuShow:
			a.restoreWindow()
		case idBtnQuit, menuExit:
			a.quitting = true
			_, _, _ = procDestroyWindow.Call(hwnd)
		}
		return 0

	case wmAppRefresh:
		a.refreshView()
		return 0

	case wmAppProbeDone:
		_, _, _ = procEnableWindow.Call(a.btnProbe, 1)
		a.refreshView()
		return 0

	case wmAppShowExisting:
		a.restoreWindow()
		return 0

	case wmAppQuickLaunch:
		a.handleLaunchClicked()
		return 0

	case wmAppTray:
		switch uint32(lParam) {
		case wmLButtonUp, wmLButtonDblClk:
			a.restoreWindow()
		case wmRButtonUp:
			a.showTrayMenu()
		}
		return 0

	case wmClose:
		cfg := a.collectAndSaveSettings()
		if !a.quitting && cfg.MinimizeToTray && a.trayAdded {
			_, _, _ = procShowWindow.Call(hwnd, swHide)
			if !a.balloonShown {
				a.balloonShown = true
				a.showTrayBalloon("服务仍在后台运行", "右键托盘图标可恢复窗口或退出。")
			}
			return 0
		}
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		a.removeTrayIcon()
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}
