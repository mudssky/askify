package main

import (
	"fmt"
	"net/url"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/desktop"
)

const (
	popupMarginPx       = 16
	popupItemW          = 640
	popupItemH          = 520
	popupItemMinW       = 460
	popupItemMaxW       = 700
	popupItemMinH       = 260
	popupItemMaxH       = 720
	popupNoticeW        = 400
	popupNoticeH        = 196
	popupNoticeMinW     = 340
	popupNoticeMaxW     = 480
	popupNoticeMinH     = 150
	popupNoticeMaxH     = 320
	popupRevealFallback = 1200 * time.Millisecond
	popupBlankDelay     = 2 * time.Second
)

type popupController struct {
	app        *application.App
	ctrl       *desktop.Controller
	mainWinPtr *atomic.Pointer[application.WebviewWindow]
	quitting   *atomic.Bool
	idleSched  *desktop.IdleReleaseScheduler

	mu             sync.Mutex
	win            *application.WebviewWindow
	hidden         bool
	releasing      bool
	seq            uint64
	pendingVisible bool
	pendingID      string
	pendingEvent   desktop.PopupEvent
	pendingW       int
	pendingH       int
	pendingX       int
	pendingY       int
}

func newPopupController(
	app *application.App,
	ctrl *desktop.Controller,
	mainWinPtr *atomic.Pointer[application.WebviewWindow],
	quitting *atomic.Bool,
) *popupController {
	return &popupController{
		app:        app,
		ctrl:       ctrl,
		mainWinPtr: mainWinPtr,
		quitting:   quitting,
		idleSched:  desktop.NewIdleReleaseScheduler(),
	}
}

// Show 根据当前桌面弹窗策略与主窗可见/聚焦状态，在主显示器工作区角落展示置顶浮窗。
// 窗口采用惰性创建与复用策略，关闭时仅 Hide，避免重复创建 WebView 带来卡顿。
func (pc *popupController) Show(ev desktop.PopupEvent) {
	if pc == nil || pc.app == nil || pc.ctrl == nil {
		return
	}
	if !pc.ctrl.ShouldAlertNow(ev.Force).Allow {
		return
	}
	if !ev.Force && pc.ctrl.BackgroundMemoryMode() == core.BackgroundMemoryBrowserOnly {
		return
	}
	mode := pc.ctrl.PopupMode()
	if !ev.Force && mode == core.PopupModeOff {
		return
	}
	gw := pc.ctrl.GatewayURL()
	if gw == "" {
		return
	}

	application.InvokeAsync(func() {
		if !ev.Force && mode == core.PopupModeBackground && pc.mainWinPtr != nil {
			if mainWin := pc.mainWinPtr.Load(); mainWin != nil && mainWin.IsVisible() && mainWin.IsFocused() {
				return
			}
		}

		w, h := popupDimensions(ev)
		x, y := pc.computePosition(ev, w, h)
		motion := ev.MotionStyle
		if !motion.IsValid() {
			motion = pc.ctrl.WindowMotionStyle()
		}
		toastFlag := "0"
		if ev.ToastMode {
			toastFlag = "1"
		}
		// 加载零 React 的独立超轻量弹窗入口 /popup.html，并直传动效风格与系统托盘方位
		targetURL := fmt.Sprintf(
			"%s/popup.html?kind=%s&id=%s&motion=%s&os=%s&toast=%s&ts=%d",
			gw,
			url.QueryEscape(string(ev.Kind)),
			url.QueryEscape(ev.ID),
			url.QueryEscape(string(motion)),
			url.QueryEscape(runtime.GOOS),
			toastFlag,
			time.Now().UnixNano(),
		)

		pc.idleSched.Cancel()

		pc.mu.Lock()
		pc.seq++
		seq := pc.seq
		pc.pendingVisible = true
		pc.hidden = false
		pc.pendingID = ev.ID
		pc.pendingEvent = ev
		pc.pendingW = w
		pc.pendingH = h
		pc.pendingX = x
		pc.pendingY = y

		win := pc.win
		if win == nil {
			r, g, b := core.ThemePopupRGB(pc.ctrl.Theme())
			win = pc.app.Window.NewWithOptions(application.WebviewWindowOptions{
				Name:             "popup",
				Title:            desktop.TrayText(pc.ctrl.Locale(), "popup.title"),
				Width:            w,
				Height:           h,
				X:                x,
				Y:                y,
				Frameless:        true,
				AlwaysOnTop:      true,
				DisableResize:    true,
				Hidden:           true,
				BackgroundColour: application.NewRGB(r, g, b),
				URL:              targetURL,
				Windows: application.WindowsWindow{
					HiddenOnTaskbar: true,
				},
				Mac: application.MacWindow{
					CornerType: application.MacWindowCornerTypeRounded,
					WebviewPreferences: application.MacWebviewPreferences{
						EnableAutoplayWithoutUserAction: application.Enabled,
					},
				},
			})
			win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
				if pc.quitting != nil && pc.quitting.Load() {
					return
				}
				pc.mu.Lock()
				isReleasing := pc.releasing && pc.win == win
				pc.mu.Unlock()
				if isReleasing {
					return
				}
				pc.mu.Lock()
				pc.seq++
				hideSeq := pc.seq
				pc.pendingVisible = false
				pc.hidden = true
				pc.mu.Unlock()
				win.Hide()
				e.Cancel()
				pc.ctrl.SetPopupWindowState(desktop.WindowStateHidden)
				pc.scheduleBlankIfHidden(win, hideSeq)
				pc.scheduleIdleReleaseIfNeeded()
			})
			pc.win = win
			pc.mu.Unlock()
		} else {
			pc.mu.Unlock()
			// 先隐藏再导航：因零 Wails JS 运行时，Wails v3 的 ExecJS 会被缓存进 pendingJS 永不执行；
			// 而轻量独立入口 /popup.html 仅 ~12 KB gzip 且全部命中本地缓存，直接 SetURL 即可毫秒级全新换卡并彻底清空旧状态。
			win.Hide()
			win.SetSize(w, h)
			win.SetPosition(x, y)
			win.SetURL(targetURL)
		}
		pc.ctrl.SetPopupWindowState(desktop.WindowStateActive)

		// 安全兜底：若旧版前端未回调 /_desktop/api/popup/ready 或网络较慢，超时后自动显现，绝不永久隐身
		time.AfterFunc(popupRevealFallback, func() {
			pc.revealBySeq(seq)
		})
	})
}

// Reveal 在前端完成卡片首帧绘制（并实测整组最大题目理想宽高）后，先按屏幕上限夹紧并重新居中定位，
// 再安全展示浮窗：既消除 Windows WebView2 黑屏，又让弹窗舒展不截断、多题切题零抖动。
// 若浮窗已处于展示状态且收到同一事件的新尺寸上报（如展开/收起 Note 备注或贴图），则锚定当前位置平滑缩放避免出现滚动条。
func (pc *popupController) Reveal(id string, reqW, reqH int) {
	if pc == nil {
		return
	}
	application.InvokeAsync(func() {
		pc.mu.Lock()
		if pc.win == nil {
			pc.mu.Unlock()
			return
		}
		if id != "" && pc.pendingID != "" && id != pc.pendingID {
			pc.mu.Unlock()
			return
		}
		win := pc.win
		ev := pc.pendingEvent
		if !pc.pendingVisible {
			// 已展示状态下的动态尺寸调整（例如按 N 展开 Note 或粘贴附件）：保持窗口左上角锚定，避免选项跳动
			if pc.hidden || (reqW <= 0 && reqH <= 0) {
				pc.mu.Unlock()
				return
			}
			w, h := pc.clampPopupDimensions(ev, reqW, reqH, pc.pendingW, pc.pendingH)
			if w == pc.pendingW && h == pc.pendingH {
				pc.mu.Unlock()
				return
			}
			x, y := pc.clampLivePosition(pc.pendingX, pc.pendingY, w, h)
			moved := x != pc.pendingX || y != pc.pendingY
			pc.pendingW, pc.pendingH, pc.pendingX, pc.pendingY = w, h, x, y
			pc.mu.Unlock()

			win.SetSize(w, h)
			if moved {
				win.SetPosition(x, y)
			}
			return
		}

		w, h := pc.pendingW, pc.pendingH
		x, y := pc.pendingX, pc.pendingY
		if reqW > 0 || reqH > 0 {
			w, h = pc.clampPopupDimensions(ev, reqW, reqH, w, h)
			x, y = pc.computePosition(ev, w, h)
			pc.pendingW, pc.pendingH, pc.pendingX, pc.pendingY = w, h, x, y
		}
		pc.pendingVisible = false
		pc.mu.Unlock()

		win.SetSize(w, h)
		win.SetPosition(x, y)
		win.SetAlwaysOnTop(true)
		win.Show()
		if ev.Force {
			win.Focus()
		}
	})
}

func (pc *popupController) clampLivePosition(x, y, w, h int) (int, int) {
	if pc.app == nil || pc.app.Screen == nil {
		return x, y
	}
	primary := pc.app.Screen.GetPrimary()
	if primary == nil || primary.WorkArea.Width <= 0 || primary.WorkArea.Height <= 0 {
		return x, y
	}
	wa := primary.WorkArea
	minX := wa.X + popupMarginPx
	minY := wa.Y + popupMarginPx
	maxX := wa.X + wa.Width - w - popupMarginPx
	maxY := wa.Y + wa.Height - h - popupMarginPx
	if maxX < minX {
		maxX = minX
	}
	if maxY < minY {
		maxY = minY
	}
	if x < minX {
		x = minX
	} else if x > maxX {
		x = maxX
	}
	if y < minY {
		y = minY
	} else if y > maxY {
		y = maxY
	}
	return x, y
}

func (pc *popupController) clampPopupDimensions(ev desktop.PopupEvent, reqW, reqH, fallbackW, fallbackH int) (int, int) {
	w, h := fallbackW, fallbackH
	if reqW > 0 {
		w = reqW
	}
	if reqH > 0 {
		h = reqH
	}
	minW, maxW := popupNoticeMinW, popupNoticeMaxW
	minH, maxH := popupNoticeMinH, popupNoticeMaxH
	if isAskStylePopup(ev) {
		minW, maxW = popupItemMinW, popupItemMaxW
		minH, maxH = popupItemMinH, popupItemMaxH
	}
	if pc.app != nil && pc.app.Screen != nil {
		if primary := pc.app.Screen.GetPrimary(); primary != nil && primary.WorkArea.Width > 0 && primary.WorkArea.Height > 0 {
			if capW := primary.WorkArea.Width - popupMarginPx*4; capW > minW && capW < maxW {
				maxW = capW
			}
			if capH := primary.WorkArea.Height - popupMarginPx*4; capH > minH && capH < maxH {
				maxH = capH
			}
		}
	}
	if w < minW {
		w = minW
	}
	if w > maxW {
		w = maxW
	}
	if h < minH {
		h = minH
	}
	if h > maxH {
		h = maxH
	}
	return w, h
}

// StartDrag 对无边框置顶浮窗发起原生系统拖动（Windows WM_NCLBUTTONDOWN/HTCAPTION、macOS performWindowDragWithEvent）。
// 注意：HandleMessage("wails:drag") 内部会调用 InvokeSync 切回主线程，必须在独立 goroutine 中调用避免主线程重入死锁。
func (pc *popupController) StartDrag() {
	if pc == nil {
		return
	}
	pc.mu.Lock()
	win := pc.win
	pc.mu.Unlock()
	if win == nil {
		return
	}
	go win.HandleMessage("wails:drag")
}

func (pc *popupController) revealBySeq(seq uint64) {
	if pc == nil {
		return
	}
	application.InvokeAsync(func() {
		pc.mu.Lock()
		if !pc.pendingVisible || pc.seq != seq || pc.win == nil {
			pc.mu.Unlock()
			return
		}
		win := pc.win
		ev := pc.pendingEvent
		w, h, x, y := pc.pendingW, pc.pendingH, pc.pendingX, pc.pendingY
		pc.pendingVisible = false
		pc.mu.Unlock()

		win.SetSize(w, h)
		win.SetPosition(x, y)
		win.SetAlwaysOnTop(true)
		win.Show()
		if ev.Force {
			win.Focus()
		}
	})
}

// Hide 隐藏当前置顶浮窗；短暂缓冲后切往 about:blank 释放 DOM 资源，并按当前策略安排闲置销毁。
func (pc *popupController) Hide() {
	if pc == nil {
		return
	}
	application.InvokeAsync(func() {
		pc.mu.Lock()
		pc.seq++
		hideSeq := pc.seq
		pc.pendingVisible = false
		pc.hidden = true
		win := pc.win
		pc.mu.Unlock()
		if win != nil {
			win.Hide()
			if pc.ctrl != nil {
				pc.ctrl.SetPopupWindowState(desktop.WindowStateHidden)
			}
			pc.scheduleBlankIfHidden(win, hideSeq)
			pc.scheduleIdleReleaseIfNeeded()
		}
	})
}

// scheduleBlankIfHidden 在弹窗隐藏短暂缓冲后切往 about:blank，提前释放弹窗 DOM 与解码图片资源；
// 若期间有新弹窗 Show() 触发（pc.seq 递增）或窗口已被彻底销毁，则自动跳过。
func (pc *popupController) scheduleBlankIfHidden(win *application.WebviewWindow, seq uint64) {
	if pc == nil || win == nil {
		return
	}
	time.AfterFunc(popupBlankDelay, func() {
		application.InvokeAsync(func() {
			if pc.quitting != nil && pc.quitting.Load() {
				return
			}
			pc.mu.Lock()
			shouldBlank := pc.win == win && pc.hidden && !pc.pendingVisible && !pc.releasing && pc.seq == seq
			pc.mu.Unlock()
			if shouldBlank {
				win.SetURL("about:blank")
			}
		})
	})
}

// OnPolicyChanged 在用户切换内存策略或弹窗闲置回收开关后重新评估定时器。
func (pc *popupController) OnPolicyChanged() {
	if pc == nil {
		return
	}
	if pc.ctrl != nil && pc.ctrl.BackgroundMemoryMode() == core.BackgroundMemoryBrowserOnly {
		pc.ReleaseNow()
		return
	}
	pc.mu.Lock()
	hidden := pc.hidden && pc.win != nil
	pc.mu.Unlock()
	if !hidden {
		pc.idleSched.Cancel()
		return
	}
	pc.scheduleIdleReleaseIfNeeded()
}

// ReleaseNow 立即销毁当前弹窗 WebView（无论可见或隐藏，用于切到 browser_only 模式时彻底清零 WebView）。
func (pc *popupController) ReleaseNow() {
	if pc == nil || pc.ctrl == nil {
		return
	}
	pc.idleSched.Cancel()
	application.InvokeAsync(func() {
		if pc.quitting != nil && pc.quitting.Load() {
			return
		}
		pc.mu.Lock()
		win := pc.win
		if win == nil {
			pc.hidden = true
			pc.pendingVisible = false
			pc.mu.Unlock()
			pc.ctrl.SetPopupWindowState(desktop.WindowStateReleased)
			return
		}
		pc.releasing = true
		pc.hidden = true
		pc.pendingVisible = false
		pc.mu.Unlock()

		closeWebviewWindowAndRelease(win)

		pc.mu.Lock()
		if pc.win == win {
			pc.win = nil
		}
		pc.releasing = false
		pc.mu.Unlock()

		pc.ctrl.SetPopupWindowState(desktop.WindowStateReleased)
		debug.FreeOSMemory()
	})
}

func (pc *popupController) scheduleIdleReleaseIfNeeded() {
	if pc == nil || pc.ctrl == nil {
		return
	}
	delay := pc.ctrl.PopupReleaseDelay()
	if delay <= 0 {
		pc.idleSched.Cancel()
		return
	}
	pc.idleSched.Schedule(delay, func() {
		pc.ReleaseIfHidden()
	})
}

// ReleaseIfHidden 若弹窗当前处于隐藏状态，彻底销毁其 WebView 释放内存。
func (pc *popupController) ReleaseIfHidden() {
	if pc == nil || pc.ctrl == nil {
		return
	}
	pc.idleSched.Cancel()
	application.InvokeAsync(func() {
		if pc.quitting != nil && pc.quitting.Load() {
			return
		}
		pc.mu.Lock()
		if !pc.hidden || pc.win == nil {
			pc.mu.Unlock()
			return
		}
		win := pc.win
		pc.releasing = true
		pc.pendingVisible = false
		pc.mu.Unlock()

		closeWebviewWindowAndRelease(win)

		pc.mu.Lock()
		if pc.win == win {
			pc.win = nil
		}
		pc.releasing = false
		pc.mu.Unlock()

		pc.ctrl.SetPopupWindowState(desktop.WindowStateReleased)
		debug.FreeOSMemory()
	})
}

// Stop 在应用退出时停止弹窗闲置回收计时器。
func (pc *popupController) Stop() {
	if pc != nil && pc.idleSched != nil {
		pc.idleSched.Stop()
	}
}

func isAskStylePopup(ev desktop.PopupEvent) bool {
	if ev.ToastMode {
		return false
	}
	if ev.Kind == desktop.PopupKindItem {
		return true
	}
	return ev.Kind == desktop.PopupKindTest && ev.ItemKind == core.KindAsk
}

func (pc *popupController) computePosition(ev desktop.PopupEvent, w, h int) (int, int) {
	pos := pc.ctrl.NotifyPopupPosition()
	if isAskStylePopup(ev) {
		pos = pc.ctrl.AskPopupPosition()
	}
	var primary *application.Screen
	if pc.app != nil && pc.app.Screen != nil {
		primary = pc.app.Screen.GetPrimary()
	}
	return computePopupCoords(primary, pos, w, h)
}

func popupDimensions(ev desktop.PopupEvent) (int, int) {
	if isAskStylePopup(ev) {
		return popupItemW, popupItemH
	}
	return popupNoticeW, popupNoticeH
}

func computePopupCoords(screen *application.Screen, pos core.DesktopPopupPosition, w, h int) (int, int) {
	if screen == nil || screen.WorkArea.Width <= 0 || screen.WorkArea.Height <= 0 {
		return 40, 40
	}
	wa := screen.WorkArea
	var x, y int

	switch pos {
	case core.PopupPosTopLeft, core.PopupPosCenterLeft, core.PopupPosBottomLeft:
		x = wa.X + popupMarginPx
	case core.PopupPosTopCenter, core.PopupPosCenter, core.PopupPosBottomCenter:
		x = wa.X + (wa.Width-w)/2
	default:
		// top-right / center-right / bottom-right
		x = wa.X + wa.Width - w - popupMarginPx
	}

	switch pos {
	case core.PopupPosTopLeft, core.PopupPosTopCenter, core.PopupPosTopRight:
		y = wa.Y + popupMarginPx
	case core.PopupPosCenterLeft, core.PopupPosCenter, core.PopupPosCenterRight:
		y = wa.Y + (wa.Height-h)/2
	default:
		// bottom-left / bottom-center / bottom-right
		y = wa.Y + wa.Height - h - popupMarginPx
	}

	maxX := wa.X + wa.Width - w
	if x > maxX {
		x = maxX
	}
	if x < wa.X {
		x = wa.X
	}
	maxY := wa.Y + wa.Height - h
	if y > maxY {
		y = maxY
	}
	if y < wa.Y {
		y = wa.Y
	}
	return x, y
}
