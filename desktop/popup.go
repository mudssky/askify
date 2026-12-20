package main

import (
	"fmt"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mudssky/agent-bench/internal/core"
	"github.com/mudssky/agent-bench/internal/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const (
	popupMarginPx = 16
	popupItemW    = 408
	popupItemH    = 336
	popupNoticeW  = 388
	popupNoticeH  = 196
)

type popupController struct {
	app        *application.App
	ctrl       *desktop.Controller
	mainWinPtr *atomic.Pointer[application.WebviewWindow]
	quitting   *atomic.Bool

	mu  sync.Mutex
	win *application.WebviewWindow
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
	}
}

// Show 根据当前桌面弹窗策略与主窗可见/聚焦状态，在主显示器工作区角落展示置顶浮窗。
// 窗口采用惰性创建与复用策略，关闭时仅 Hide，避免重复创建 WebView 带来卡顿。
func (pc *popupController) Show(ev desktop.PopupEvent) {
	if pc == nil || pc.app == nil || pc.ctrl == nil {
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

		w, h := popupDimensions(ev.Kind)
		x, y := pc.computePosition(w, h)
		targetURL := fmt.Sprintf(
			"%s/?popup=1&kind=%s&id=%s&ts=%d",
			gw,
			url.QueryEscape(string(ev.Kind)),
			url.QueryEscape(ev.ID),
			time.Now().UnixNano(),
		)

		pc.mu.Lock()
		win := pc.win
		if win == nil {
			win = pc.app.Window.NewWithOptions(application.WebviewWindowOptions{
				Name:          "popup",
				Title:         "agent-bench 通知",
				Width:         w,
				Height:        h,
				X:             x,
				Y:             y,
				Frameless:     true,
				AlwaysOnTop:   true,
				DisableResize: true,
				Hidden:        true,
				URL:           targetURL,
				Windows: application.WindowsWindow{
					HiddenOnTaskbar: true,
				},
				Mac: application.MacWindow{
					CornerType: application.MacWindowCornerTypeRounded,
				},
			})
			win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
				if pc.quitting == nil || !pc.quitting.Load() {
					win.Hide()
					e.Cancel()
				}
			})
			pc.win = win
		} else {
			win.SetSize(w, h)
			win.SetURL(targetURL)
		}
		pc.mu.Unlock()

		win.SetPosition(x, y)
		win.SetAlwaysOnTop(true)
		win.Show()
	})
}

// Hide 隐藏当前置顶浮窗而不销毁底层 WebView。
func (pc *popupController) Hide() {
	if pc == nil {
		return
	}
	application.InvokeAsync(func() {
		pc.mu.Lock()
		win := pc.win
		pc.mu.Unlock()
		if win != nil {
			win.Hide()
		}
	})
}

func (pc *popupController) computePosition(w, h int) (int, int) {
	pos := pc.ctrl.PopupPosition()
	var primary *application.Screen
	if pc.app != nil && pc.app.Screen != nil {
		primary = pc.app.Screen.GetPrimary()
	}
	return computePopupCoords(primary, pos, w, h)
}

func popupDimensions(kind desktop.PopupKind) (int, int) {
	if kind == desktop.PopupKindItem {
		return popupItemW, popupItemH
	}
	return popupNoticeW, popupNoticeH
}

func computePopupCoords(screen *application.Screen, pos core.DesktopPopupPosition, w, h int) (int, int) {
	if screen == nil || screen.WorkArea.Width <= 0 || screen.WorkArea.Height <= 0 {
		return 40, 40
	}
	wa := screen.WorkArea
	x := wa.X + wa.Width - w - popupMarginPx
	if x < wa.X {
		x = wa.X
	}
	var y int
	if pos == core.PopupPosBottomRight {
		y = wa.Y + wa.Height - h - popupMarginPx
	} else {
		y = wa.Y + popupMarginPx
	}
	if y < wa.Y {
		y = wa.Y
	}
	return x, y
}
