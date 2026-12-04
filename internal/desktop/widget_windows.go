//go:build windows

package desktop

import (
	"context"
	"fmt"
	"net/url"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"ai-quota-monitor/internal/bridge"
	"ai-quota-monitor/internal/i18n"
	"ai-quota-monitor/internal/model"
	"ai-quota-monitor/internal/provider"
)

var (
	user32                     = syscall.NewLazyDLL("user32.dll")
	gdi32                      = syscall.NewLazyDLL("gdi32.dll")
	shell32                    = syscall.NewLazyDLL("shell32.dll")
	kernel32                   = syscall.NewLazyDLL("kernel32.dll")
	registerClassEx            = user32.NewProc("RegisterClassExW")
	createWindowEx             = user32.NewProc("CreateWindowExW")
	defWindowProc              = user32.NewProc("DefWindowProcW")
	showWindow                 = user32.NewProc("ShowWindow")
	destroyWindow              = user32.NewProc("DestroyWindow")
	getMessage                 = user32.NewProc("GetMessageW")
	translateMessage           = user32.NewProc("TranslateMessage")
	dispatchMessage            = user32.NewProc("DispatchMessageW")
	postMessage                = user32.NewProc("PostMessageW")
	postQuitMessage            = user32.NewProc("PostQuitMessage")
	loadIcon                   = user32.NewProc("LoadIconW")
	createIconFromResourceEx   = user32.NewProc("CreateIconFromResourceEx")
	destroyIcon                = user32.NewProc("DestroyIcon")
	loadCursor                 = user32.NewProc("LoadCursorW")
	setTimer                   = user32.NewProc("SetTimer")
	beginPaint                 = user32.NewProc("BeginPaint")
	endPaint                   = user32.NewProc("EndPaint")
	invalidateRect             = user32.NewProc("InvalidateRect")
	fillRect                   = user32.NewProc("FillRect")
	drawText                   = user32.NewProc("DrawTextW")
	setLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")
	setWindowRgn               = user32.NewProc("SetWindowRgn")
	setWindowPos               = user32.NewProc("SetWindowPos")
	getWindowRect              = user32.NewProc("GetWindowRect")
	monitorFromRect            = user32.NewProc("MonitorFromRect")
	monitorFromWindow          = user32.NewProc("MonitorFromWindow")
	getMonitorInfo             = user32.NewProc("GetMonitorInfoW")
	releaseCapture             = user32.NewProc("ReleaseCapture")
	sendMessage                = user32.NewProc("SendMessageW")
	getCursorPos               = user32.NewProc("GetCursorPos")
	setForegroundWindow        = user32.NewProc("SetForegroundWindow")
	setWindowText              = user32.NewProc("SetWindowTextW")
	createPopupMenu            = user32.NewProc("CreatePopupMenu")
	appendMenu                 = user32.NewProc("AppendMenuW")
	trackPopupMenu             = user32.NewProc("TrackPopupMenu")
	destroyMenu                = user32.NewProc("DestroyMenu")
	registerWindowMessage      = user32.NewProc("RegisterWindowMessageW")
	createSolidBrush           = gdi32.NewProc("CreateSolidBrush")
	deleteObject               = gdi32.NewProc("DeleteObject")
	createFont                 = gdi32.NewProc("CreateFontW")
	selectObject               = gdi32.NewProc("SelectObject")
	setTextColor               = gdi32.NewProc("SetTextColor")
	setBkMode                  = gdi32.NewProc("SetBkMode")
	createRoundRectRgn         = gdi32.NewProc("CreateRoundRectRgn")
	saveDC                     = gdi32.NewProc("SaveDC")
	restoreDC                  = gdi32.NewProc("RestoreDC")
	intersectClipRect          = gdi32.NewProc("IntersectClipRect")
	shellNotifyIcon            = shell32.NewProc("Shell_NotifyIconW")
	getModuleHandle            = kernel32.NewProc("GetModuleHandleW")
	widgetWndProc              = syscall.NewCallback(widgetProc)
	activeWidget               *widget
)

const (
	wWidget         = 332
	hWidget         = 76
	maxWidgetHeight = 620
	widgetHeader    = 35
	widgetFooter    = 8
	groupGap        = 6
	rowHeight       = 18
	resetHeight     = 14
	accountLeft     = 151
	actionsLeft     = wWidget - 91
	actionWidth     = 28
	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmPaint         = 0x000F
	wmClose         = 0x0010
	wmEraseBkgnd    = 0x0014
	wmTimer         = 0x0113
	wmLButtonDown   = 0x0201
	wmLButtonUp     = 0x0202
	wmRButtonUp     = 0x0205
	wmMouseWheel    = 0x020A
	wmNCLButtonDown = 0x00A1
	wmExitSizeMove  = 0x0232
	wmAppTick       = 0x8001
	wmTray          = 0x8002
	wsPopup         = 0x80000000
	wsExLayered     = 0x00080000
	wsExToolWindow  = 0x00000080
	wsExTopmost     = 0x00000008
	cmdShow         = 100
	cmdHide         = 101
	cmdDashboard    = 102
	cmdRefresh      = 103
	cmdExit         = 104
	cmdAppearance   = 105
	cmdOpacityBase  = 200
	cmdSourceBase   = 1000
)

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }
type monitorInfo struct {
	Size          uint32
	Monitor, Work rect
	Flags         uint32
}
type winMessage struct {
	Hwnd           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	Pt             point
	Private        uint32
}
type paintStruct struct {
	DC                 uintptr
	Erase              int32
	Paint              rect
	Restore, IncUpdate int32
	Reserved           [32]byte
}
type wndClassEx struct {
	Size, Style                                                     uint32
	WndProc                                                         uintptr
	ClsExtra, WndExtra                                              int32
	Instance, Icon, Cursor, Background, MenuName, ClassName, IconSm uintptr
}
type notifyIconData struct {
	Size                       uint32
	Hwnd                       uintptr
	ID, Flags, CallbackMessage uint32
	Icon                       uintptr
	Tip                        [128]uint16
	State, StateMask           uint32
	Info                       [256]uint16
	Version                    uint32
	InfoTitle                  [64]uint16
	InfoFlags                  uint32
	Guid                       [16]byte
	BalloonIcon                uintptr
}

type widget struct {
	hwnd               uintptr
	icon               uintptr
	engine             *provider.Engine
	appURL, configPath string
	settings           widgetSettings
	taskbarCreated     uint32
	groups             []widgetGroup
	height             int32
	scroll             int32
	contentHeight      int32
	warnBelow          float64
	updated            time.Time
	refreshing         bool
	bridgeRevision     time.Time
	bridgeDirty        bool
	resetSignature     string
	language           string
}

func SupportsWidget() bool { return true }

func wide(value string) *uint16 { return syscall.StringToUTF16Ptr(value) }

func loadTrayIcon() (uintptr, bool) {
	pngData := trayIconPNG(32)
	if len(pngData) > 0 {
		hicon, _, _ := createIconFromResourceEx.Call(
			uintptr(unsafe.Pointer(&pngData[0])),
			uintptr(len(pngData)),
			1,
			0x00030000,
			32,
			32,
			0,
		)
		if hicon != 0 {
			return hicon, true
		}
	}
	icon, _, _ := loadIcon.Call(0, 32512)
	return icon, false
}

func RunWidget(ctx context.Context, appURL, configPath string, engine *provider.Engine, initiallyHidden bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	w := &widget{engine: engine, appURL: appURL, configPath: configPath, settings: readWidgetSettings(configPath), height: hWidget, language: engine.Language()}
	if w.settings.Accounts == nil {
		w.settings.Accounts = map[string]string{}
	}
	if initiallyHidden {
		w.settings.Hidden = true
	}
	activeWidget = w
	defer func() { activeWidget = nil }()
	instance, _, _ := getModuleHandle.Call(0)
	icon, customIcon := loadTrayIcon()
	if customIcon {
		defer destroyIcon.Call(icon)
	}
	cursor, _, _ := loadCursor.Call(0, 32512)
	w.icon = icon
	className := wide("AIQuotaMonitorWidget")
	wc := wndClassEx{Size: uint32(unsafe.Sizeof(wndClassEx{})), WndProc: widgetWndProc, Instance: instance,
		Icon: icon, Cursor: cursor, ClassName: uintptr(unsafe.Pointer(className)), IconSm: icon}
	atom, _, err := registerClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return fmt.Errorf("%s: %v", i18n.Text(w.language, "注册挂件窗口失败"), err)
	}
	message, _, _ := registerWindowMessage.Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	w.taskbarCreated = uint32(message)
	x, y := int32(80), int32(80)
	if w.settings.Positioned {
		candidate := rect{w.settings.X, w.settings.Y, w.settings.X + wWidget, w.settings.Y + hWidget}
		if monitor, _, _ := monitorFromRect.Call(uintptr(unsafe.Pointer(&candidate)), 0); monitor != 0 {
			x, y = w.settings.X, w.settings.Y
		}
	}
	hwnd, _, err := createWindowEx.Call(wsExLayered|wsExToolWindow|wsExTopmost,
		uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(wide(i18n.Text(w.language, "AI 额度监控挂件")))), wsPopup,
		uintptr(int64(x)), uintptr(int64(y)), wWidget, hWidget, 0, 0, instance, 0)
	if hwnd == 0 {
		return fmt.Errorf("%s: %v", i18n.Text(w.language, "创建挂件窗口失败"), err)
	}
	w.hwnd = hwnd
	region, _, _ := createRoundRectRgn.Call(0, 0, wWidget+1, hWidget+1, 18, 18)
	if region != 0 {
		setWindowRgn.Call(hwnd, region, 1)
	}
	w.setOpacity(w.settings.Opacity)
	setWindowPos.Call(hwnd, ^uintptr(0), 0, 0, 0, 0, 0x0001|0x0002|0x0010)
	if !w.addTray() {
		destroyWindow.Call(hwnd)
		return fmt.Errorf("%s", i18n.Text(w.language, "无法创建系统托盘图标"))
	}
	if !w.settings.Hidden {
		showWindow.Call(hwnd, 5)
	}
	setTimer.Call(hwnd, 1, 1000, 0)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			postMessage.Call(hwnd, wmAppTick+10, 0, 0)
		case <-done:
		}
	}()
	var msg winMessage
	for {
		result, _, callErr := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) == -1 {
			return fmt.Errorf("%s: %v", i18n.Text(w.language, "挂件消息循环失败"), callErr)
		}
		if result == 0 {
			return nil
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func (w *widget) notifyData() notifyIconData {
	data := notifyIconData{Size: uint32(unsafe.Sizeof(notifyIconData{})), Hwnd: w.hwnd, ID: 1,
		Flags: 1 | 2 | 4, CallbackMessage: wmTray, Icon: w.icon}
	copy(data.Tip[:], syscall.StringToUTF16(i18n.Text(w.language, "AI 额度监控：双击显示或隐藏，右键打开菜单")))
	return data
}

func (w *widget) addTray() bool {
	data := w.notifyData()
	result, _, _ := shellNotifyIcon.Call(0, uintptr(unsafe.Pointer(&data)))
	return result != 0
}
func (w *widget) removeTray() {
	data := w.notifyData()
	shellNotifyIcon.Call(2, uintptr(unsafe.Pointer(&data)))
}
func (w *widget) save()   { _ = w.settings.save(w.configPath) }
func (w *widget) redraw() { invalidateRect.Call(w.hwnd, 0, 0) }

func (w *widget) setOpacity(value int) {
	if value < 40 {
		value = 40
	}
	if value > 100 {
		value = 100
	}
	w.settings.Opacity = value
	setLayeredWindowAttributes.Call(w.hwnd, 0, uintptr(value*255/100), 2)
}

func (w *widget) setVisible(visible bool) {
	w.settings.Hidden = !visible
	if visible {
		showWindow.Call(w.hwnd, 5)
		setForegroundWindow.Call(w.hwnd)
	} else {
		showWindow.Call(w.hwnd, 0)
	}
	w.save()
}

func (w *widget) update() {
	w.engine.RefreshIfDue()
	revision := bridge.Revision()
	if !revision.IsZero() && revision.After(w.bridgeRevision) {
		w.bridgeDirty = true
	}
	w.bridgeRevision = revision
	if w.bridgeDirty && w.engine.SyncBrowserReadings() {
		w.bridgeDirty = false
	}
	snaps, updated, refreshing := w.engine.Snapshot()
	groups := widgetGroups(snaps)
	language := w.engine.Language()
	languageChanged := w.language != language
	if languageChanged {
		w.language = language
		setWindowText.Call(w.hwnd, uintptr(unsafe.Pointer(wide(i18n.Text(language, "AI 额度监控挂件")))))
		data := w.notifyData()
		shellNotifyIcon.Call(1, uintptr(unsafe.Pointer(&data)))
	}
	var resetSignature strings.Builder
	now := time.Now()
	for _, group := range groups {
		snap := selectedAccount(group, w.settings.Accounts)
		for i, window := range snap.Windows {
			if i == 4 {
				break
			}
			resetSignature.WriteString(widgetResetText(window, snap.CheckedAt, now, language))
			resetSignature.WriteByte('\n')
		}
	}
	signature := resetSignature.String()
	changed := !reflect.DeepEqual(groups, w.groups) || w.updated != updated ||
		w.refreshing != refreshing || w.resetSignature != signature || languageChanged
	w.groups = groups
	w.resetSignature = signature
	w.warnBelow = w.engine.WarningThreshold()
	w.updated, w.refreshing = updated, refreshing
	w.contentHeight = 0
	for _, group := range w.groups {
		w.contentHeight += w.cardHeight(group) + groupGap
	}
	desired := int32(widgetHeader+widgetFooter) + w.contentHeight
	if desired < hWidget {
		desired = hWidget
	}
	if desired > maxWidgetHeight {
		desired = maxWidgetHeight
	}
	if desired != w.height {
		w.height = desired
		var current rect
		getWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&current)))
		monitor, _, _ := monitorFromWindow.Call(w.hwnd, 2)
		info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		x, y := current.Left, current.Top
		if monitor != 0 {
			if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
				if y+w.height > info.Work.Bottom {
					y = info.Work.Bottom - w.height
				}
				if y < info.Work.Top {
					y = info.Work.Top
				}
				if x+wWidget > info.Work.Right {
					x = info.Work.Right - wWidget
				}
				if x < info.Work.Left {
					x = info.Work.Left
				}
			}
		}
		setWindowPos.Call(w.hwnd, 0, uintptr(int64(x)), uintptr(int64(y)), wWidget, uintptr(w.height), 0x0004|0x0010)
		if x != current.Left || y != current.Top {
			w.settings.X, w.settings.Y, w.settings.Positioned = x, y, true
			w.save()
		}
		region, _, _ := createRoundRectRgn.Call(0, 0, wWidget+1, uintptr(w.height+1), 18, 18)
		if region != 0 {
			setWindowRgn.Call(w.hwnd, region, 1)
		}
	}
	w.clampScroll()
	if changed {
		w.redraw()
	}
}

func (w *widget) cardHeight(group widgetGroup) int32 {
	snap := selectedAccount(group, w.settings.Accounts)
	count := len(snap.Windows) + len(snap.Extras)
	if count == 0 {
		count = 1
	}
	if count > 4 {
		count = 4
	}
	height := int32(26 + count*rowHeight)
	for i, window := range snap.Windows {
		if i == 4 {
			break
		}
		if widgetResetText(window, snap.CheckedAt, time.Now(), w.language) != "" {
			height += resetHeight
		}
	}
	return height
}

func (w *widget) clampScroll() {
	max := w.contentHeight - (w.height - widgetHeader - widgetFooter)
	if max < 0 {
		max = 0
	}
	if w.scroll > max {
		w.scroll = max
	}
	if w.scroll < 0 {
		w.scroll = 0
	}
}

func color(r, g, b byte) uintptr { return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 }
func fill(dc uintptr, r rect, c uintptr) {
	brush, _, _ := createSolidBrush.Call(c)
	if brush != 0 {
		fillRect.Call(dc, uintptr(unsafe.Pointer(&r)), brush)
		deleteObject.Call(brush)
	}
}
func draw(dc uintptr, text string, r rect, size int, bold bool, c uintptr, flags uintptr) {
	weight := uintptr(400)
	if bold {
		weight = 600
	}
	font, _, _ := createFont.Call(uintptr(int64(-size)), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(wide("Microsoft YaHei UI"))))
	old, _, _ := selectObject.Call(dc, font)
	setBkMode.Call(dc, 1)
	setTextColor.Call(dc, c)
	value := syscall.StringToUTF16(text)
	drawText.Call(dc, uintptr(unsafe.Pointer(&value[0])), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags|0x20|0x8000)
	selectObject.Call(dc, old)
	if font != 0 {
		deleteObject.Call(font)
	}
}

var compactLabels = strings.NewReplacer(
	"CLAUDE AND GPT MODELS", "Claude/GPT", "Claude and GPT Models", "Claude/GPT",
	"GEMINI MODELS", "Gemini", "Gemini Models", "Gemini",
	"每周额度 (7d)", "每周", "每周额度", "每周", "5 小时额度", "5 小时", "会话窗口 (5h)", "5 小时", " (5h 刷新)", " · 5h",
)

type widgetPalette struct{ background, text, secondary, divider, track, meter, low, empty uintptr }

func palette(light bool) widgetPalette {
	if light {
		return widgetPalette{color(245, 245, 242), color(29, 31, 30), color(77, 81, 77), color(204, 207, 201),
			color(210, 214, 207), color(87, 109, 102), color(144, 82, 22), color(163, 55, 49)}
	}
	return widgetPalette{color(32, 34, 33), color(248, 249, 246), color(197, 201, 194), color(65, 69, 65),
		color(77, 82, 77), color(165, 190, 178), color(246, 196, 124), color(255, 157, 145)}
}

func (w *widget) paint() {
	var ps paintStruct
	dc, _, _ := beginPaint.Call(w.hwnd, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 {
		return
	}
	defer endPaint.Call(w.hwnd, uintptr(unsafe.Pointer(&ps)))
	p := palette(w.settings.Light)
	fill(dc, rect{0, 0, wWidget, w.height}, p.background)
	// The title area is also the drag handle.
	for i, h := range []int32{5, 11, 8} {
		x := int32(13 + i*4)
		fill(dc, rect{x, 22 - h, x + 2, 22}, p.meter)
	}
	titleSize := 14
	if w.language == "en" {
		titleSize = 13
	}
	draw(dc, i18n.Text(w.language, "额度监控"), rect{32, 8, 148, 29}, titleSize, true, p.text, 0)
	stamp := ""
	if w.refreshing {
		stamp = i18n.Text(w.language, "更新中")
	} else if !w.updated.IsZero() {
		stamp = i18n.Format(w.language, "%s 更新", w.updated.Local().Format("15:04"))
	}
	draw(dc, stamp, rect{148, 10, actionsLeft - 8, 29}, 11, false, p.secondary, 2)
	for i, icon := range []string{"↻", "⚙", "−"} {
		x := int32(actionsLeft + i*actionWidth)
		draw(dc, icon, rect{x, 5, x + actionWidth, 29}, 16, false, p.secondary, 1)
	}
	fill(dc, rect{12, widgetHeader - 3, wWidget - 12, widgetHeader - 2}, p.divider)
	if len(w.groups) == 0 {
		message := i18n.Text(w.language, "暂无启用的采集源")
		if w.refreshing || w.updated.IsZero() {
			message = i18n.Text(w.language, "正在读取额度…")
		}
		draw(dc, message, rect{13, widgetHeader + 8, wWidget - 13, w.height}, 12, false, p.secondary, 0)
		return
	}
	saved, _, _ := saveDC.Call(dc)
	if saved != 0 {
		defer restoreDC.Call(dc, saved)
		intersectClipRect.Call(dc, 0, widgetHeader, wWidget, uintptr(w.height-widgetFooter))
	}
	y := int32(widgetHeader) - w.scroll
	for i, group := range w.groups {
		h := w.cardHeight(group)
		if y >= w.height-widgetFooter {
			break
		}
		if y+h > widgetHeader {
			w.paintGroup(dc, y, group, p, time.Now())
			if i+1 < len(w.groups) {
				fill(dc, rect{12, y + h + 1, wWidget - 12, y + h + 2}, p.divider)
			}
		}
		y += h + groupGap
	}
	if viewport := w.height - widgetHeader - widgetFooter; w.contentHeight > viewport {
		top := widgetHeader + viewport*w.scroll/w.contentHeight
		fill(dc, rect{wWidget - 4, top, wWidget - 2, top + viewport*viewport/w.contentHeight}, p.track)
	}
}

func (w *widget) paintGroup(dc uintptr, y int32, group widgetGroup, p widgetPalette, now time.Time) {
	snap := selectedAccount(group, w.settings.Accounts)
	name := group.Name
	switch name {
	case "Google Gemini 桌面版", "Google Gemini Desktop":
		name = "Gemini"
	case "Google Antigravity":
		name = "Antigravity"
	case "OpenAI GPT Codex":
		name = "Codex"
	case "Anthropic Claude Code":
		name = "Claude Code"
	}
	draw(dc, name, rect{13, y + 4, accountLeft - 3, y + 24}, 13, true, p.text, 0)
	account := snap.Account
	if account == "" {
		account = i18n.Text(w.language, "账号未识别")
	}
	if snap.Status == model.StatusUnavailable && (len(snap.Windows) > 0 || len(snap.Extras) > 0) {
		account = i18n.Text(w.language, "旧 · ") + account
	}
	right := int32(wWidget - 13)
	if len(group.Accounts) > 1 {
		draw(dc, "▾", rect{right - 11, y + 5, right, y + 23}, 11, false, p.secondary, 2)
		right -= 14
	}
	draw(dc, account, rect{accountLeft, y + 5, right, y + 23}, 11, false, p.secondary, 2)
	y += 25
	const barLeft, barRight = 182, 259
	for i, win := range snap.Windows {
		if i >= 4 {
			return
		}
		label := win.Label
		if label == "" {
			label = win.Model
		}
		draw(dc, compactLabels.Replace(label), rect{13, y, barLeft - 8, y + rowHeight}, 12, false, p.secondary, 0)
		valueColor, barColor := p.text, p.meter
		if win.RemainingPct <= 0 {
			valueColor, barColor = p.empty, p.empty
		} else if win.RemainingPct <= w.warnBelow {
			valueColor, barColor = p.low, p.low
		}
		fill(dc, rect{barLeft, y + 7, barRight, y + 10}, p.track)
		width := int32((barRight - barLeft) * model.ClampPct(win.RemainingPct) / 100)
		if width > 0 {
			fill(dc, rect{barLeft, y + 7, barLeft + width, y + 10}, barColor)
		}
		pct := strings.TrimSuffix(fmt.Sprintf("%.1f", win.RemainingPct), ".0") + "%"
		draw(dc, pct, rect{barRight + 4, y - 1, wWidget - 13, y + rowHeight}, 13, true, valueColor, 2)
		y += rowHeight
		if reset := widgetResetText(win, snap.CheckedAt, now, w.language); reset != "" {
			draw(dc, reset, rect{13, y - 1, barLeft - 8, y + resetHeight}, 10, false, p.secondary, 0)
			y += resetHeight
		}
	}
	for i, extra := range snap.Extras {
		if i+len(snap.Windows) >= 4 {
			break
		}
		draw(dc, compactLabels.Replace(extra.Label), rect{13, y, barLeft, y + rowHeight}, 12, false, p.secondary, 0)
		draw(dc, extra.Value, rect{barLeft + 4, y - 1, wWidget - 13, y + rowHeight}, 13, true, p.text, 2)
		y += rowHeight
	}
	if len(snap.Windows)+len(snap.Extras) == 0 {
		message := snap.Message
		if message == "" {
			message = i18n.Text(w.language, "暂无额度数据")
			if snap.Status == model.StatusLoading {
				message = i18n.Text(w.language, "正在读取额度…")
			}
		}
		draw(dc, message, rect{13, y, wWidget - 13, y + rowHeight}, 12, false, p.secondary, 0)
	}
}

func menuItem(menu uintptr, flags, id uintptr, text string) {
	appendMenu.Call(menu, flags, id, uintptr(unsafe.Pointer(wide(text))))
}

func (w *widget) accountMenu(group widgetGroup) {
	if len(group.Accounts) < 2 {
		w.openDetails(selectedAccount(group, w.settings.Accounts))
		return
	}
	menu, _, _ := createPopupMenu.Call()
	if menu == 0 {
		return
	}
	defer destroyMenu.Call(menu)
	selected := selectedAccount(group, w.settings.Accounts)
	for i, account := range group.Accounts {
		label := account.Account
		if label == "" {
			label = account.Name
		}
		flag := uintptr(0)
		if account.ID == selected.ID {
			flag = 8
		}
		menuItem(menu, flag, uintptr(cmdSourceBase+i), label)
	}
	var p point
	getCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	setForegroundWindow.Call(w.hwnd)
	command, _, _ := trackPopupMenu.Call(menu, 0x0100|0x0002, uintptr(int64(p.X)), uintptr(int64(p.Y)), 0, w.hwnd, 0)
	postMessage.Call(w.hwnd, 0, 0, 0)
	if command >= cmdSourceBase && int(command-cmdSourceBase) < len(group.Accounts) {
		w.settings.Accounts[group.ID] = group.Accounts[command-cmdSourceBase].ID
		w.save()
		w.update()
		w.redraw()
	}
}

func (w *widget) openDetails(snap model.QuotaSnapshot) {
	target := w.appURL + "/?source=" + url.QueryEscape(snap.ID)
	go OpenAppWindow(target)
}

func (w *widget) groupAt(y int32) (widgetGroup, int32, bool) {
	if y < widgetHeader || y >= w.height-widgetFooter {
		return widgetGroup{}, 0, false
	}
	position := int32(widgetHeader) - w.scroll
	for _, group := range w.groups {
		height := w.cardHeight(group)
		if y >= position && y < position+height {
			return group, y - position, true
		}
		position += height + groupGap
	}
	return widgetGroup{}, 0, false
}

func (w *widget) contextMenu() {
	menu, _, _ := createPopupMenu.Call()
	if menu == 0 {
		return
	}
	defer destroyMenu.Call(menu)
	if w.settings.Hidden {
		menuItem(menu, 0, cmdShow, i18n.Text(w.language, "显示挂件"))
	} else {
		menuItem(menu, 0, cmdHide, i18n.Text(w.language, "隐藏挂件"))
	}
	menuItem(menu, 0, cmdDashboard, i18n.Text(w.language, "打开设置和详情"))
	menuItem(menu, 0, cmdRefresh, i18n.Text(w.language, "立即刷新"))
	opacity, _, _ := createPopupMenu.Call()
	for _, value := range []int{40, 60, 80, 90, 100} {
		flag := uintptr(0)
		if value == w.settings.Opacity {
			flag = 8
		}
		menuItem(opacity, flag, uintptr(cmdOpacityBase+value), fmt.Sprintf("%d%%", value))
	}
	appendMenu.Call(menu, 0x10, opacity, uintptr(unsafe.Pointer(wide(i18n.Text(w.language, "不透明度")))))
	lightFlag := uintptr(0)
	if w.settings.Light {
		lightFlag = 8
	}
	menuItem(menu, lightFlag, cmdAppearance, i18n.Text(w.language, "浅色外观"))
	appendMenu.Call(menu, 0x800, 0, 0)
	menuItem(menu, 0, cmdExit, i18n.Text(w.language, "退出"))
	var p point
	getCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	setForegroundWindow.Call(w.hwnd)
	command, _, _ := trackPopupMenu.Call(menu, 0x0100|0x0002, uintptr(int64(p.X)), uintptr(int64(p.Y)), 0, w.hwnd, 0)
	postMessage.Call(w.hwnd, 0, 0, 0)
	switch {
	case command >= cmdOpacityBase+40 && command <= cmdOpacityBase+100:
		w.setOpacity(int(command - cmdOpacityBase))
		w.save()
	case command == cmdAppearance:
		w.settings.Light = !w.settings.Light
		w.save()
		w.redraw()
	case command == cmdShow:
		w.setVisible(true)
	case command == cmdHide:
		w.setVisible(false)
	case command == cmdDashboard:
		go OpenAppWindow(w.appURL)
	case command == cmdRefresh:
		w.engine.StartRefresh()
		w.redraw()
	case command == cmdExit:
		destroyWindow.Call(w.hwnd)
	}
}

func widgetProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	w := activeWidget
	if w == nil {
		result, _, _ := defWindowProc.Call(hwnd, msg, wParam, lParam)
		return result
	}
	if w.hwnd == 0 {
		w.hwnd = hwnd
	}
	if uint32(msg) == w.taskbarCreated && w.taskbarCreated != 0 {
		w.addTray()
		return 0
	}
	switch msg {
	case wmDestroy:
		w.removeTray()
		postQuitMessage.Call(0)
		return 0
	case wmClose:
		w.setVisible(false)
		return 0
	case wmAppTick + 10:
		destroyWindow.Call(hwnd)
		return 0
	case wmTimer, wmAppTick:
		w.update()
		return 0
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		w.paint()
		return 0
	case wmExitSizeMove:
		var r rect
		if ok, _, _ := getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok != 0 {
			w.settings.X, w.settings.Y, w.settings.Positioned = r.Left, r.Top, true
			w.save()
		}
		return 0
	case wmLButtonDown:
		x, y := int32(int16(lParam&0xffff)), int32(int16((lParam>>16)&0xffff))
		_, _, card := w.groupAt(y)
		if (y < widgetHeader && x >= actionsLeft) || card {
			return 0
		}
		releaseCapture.Call()
		sendMessage.Call(hwnd, wmNCLButtonDown, 2, 0)
		return 0
	case wmLButtonUp:
		x, y := int32(int16(lParam&0xffff)), int32(int16((lParam>>16)&0xffff))
		switch {
		case y < widgetHeader && x >= actionsLeft+2*actionWidth:
			w.setVisible(false)
		case y < widgetHeader && x >= actionsLeft+actionWidth:
			go OpenAppWindow(w.appURL)
		case y < widgetHeader && x >= actionsLeft:
			w.engine.StartRefresh()
			w.redraw()
		default:
			if group, localY, ok := w.groupAt(y); ok {
				if localY < 25 && x >= accountLeft {
					w.accountMenu(group)
				} else {
					w.openDetails(selectedAccount(group, w.settings.Accounts))
				}
			}
		}
		return 0
	case wmRButtonUp:
		w.contextMenu()
		return 0
	case wmMouseWheel:
		if int16((wParam>>16)&0xffff) > 0 {
			w.scroll -= 70
		} else {
			w.scroll += 70
		}
		w.clampScroll()
		w.redraw()
		return 0
	case wmTray:
		switch lParam {
		case 0x0203:
			w.setVisible(w.settings.Hidden)
		case wmRButtonUp, 0x007B:
			w.contextMenu()
		}
		return 0
	}
	result, _, _ := defWindowProc.Call(hwnd, msg, wParam, lParam)
	return result
}
