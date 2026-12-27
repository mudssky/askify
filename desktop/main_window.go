package main

import (
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/desktop"
)

const (
	mainRevealFallback     = 1500 * time.Millisecond
	aggressiveReleaseDelay = 300 * time.Millisecond
)

func isSetupPageURL(targetURL string) bool {
	return strings.Contains(strings.TrimSpace(targetURL), "/_desktop/setup")
}

// mainWindowController 统一管理主工作台窗口的防白屏首帧显现、SSE 软导航免重载，
// 以及面向低内存设备的可选后台 WebView 释放与按需重建（默认 keep 不释放）。
type mainWindowController struct {
	app        *application.App
	ctrl       *desktop.Controller
	mainWinPtr *atomic.Pointer[application.WebviewWindow]
	quitting   *atomic.Bool
	idleSched  *desktop.IdleReleaseScheduler

	mu              sync.Mutex
	win             *application.WebviewWindow
	hidden          bool
	releasing       bool
	pendingShow     bool
	pendingMaximise bool
	showingSetup    bool
	seq             uint64
}

func newMainWindowController(
	app *application.App,
	ctrl *desktop.Controller,
	mainWinPtr *atomic.Pointer[application.WebviewWindow],
	quitting *atomic.Bool,
) *mainWindowController {
	return &mainWindowController{
		app:        app,
		ctrl:       ctrl,
		mainWinPtr: mainWinPtr,
		quitting:   quitting,
		idleSched:  desktop.NewIdleReleaseScheduler(),
	}
}

// InitStartup 在应用启动阶段按当前皮肤底色创建主窗。
// 无论是否 --minimized，均以 Hidden: true 创建；正常启动时等待前端首帧回调 /_desktop/api/main/ready 后再显现，消除白屏。
func (mc *mainWindowController) InitStartup(minimized bool) {
	if mc == nil || mc.app == nil || mc.ctrl == nil {
		return
	}
	initialURL := mc.ctrl.InitialURL()
	if mc.ctrl.BackgroundMemoryMode() == core.BackgroundMemoryBrowserOnly {
		// 极简浏览器（0 WebView）：无论是否 --minimized，启动阶段绝不创建主窗 WebView，仅常驻纯 Go 托盘
		mc.mu.Lock()
		mc.hidden = true
		mc.mu.Unlock()
		mc.ctrl.SetMainWindowState(desktop.WindowStateReleased)
		return
	}
	if minimized {
		// --minimized 静默启动：非 keep 模式（idle / aggressive）不预建主窗 WebView，直接驻留纯 Go 托盘省内存
		if mc.ctrl.BackgroundMemoryMode() != core.BackgroundMemoryKeep {
			mc.mu.Lock()
			mc.hidden = true
			mc.mu.Unlock()
			mc.ctrl.SetMainWindowState(desktop.WindowStateReleased)
			return
		}
		mc.createWindowLockedSync(initialURL, false)
		mc.mu.Lock()
		mc.hidden = true
		mc.mu.Unlock()
		mc.ctrl.SetMainWindowState(desktop.WindowStateHidden)
		mc.scheduleReleaseIfNeeded()
		return
	}
	mc.createWindowLockedSync(initialURL, true)
}

func (mc *mainWindowController) createWindowLockedSync(targetURL string, revealOnReady bool) {
	r, g, b := core.ThemeGroundRGB(mc.ctrl.Theme())
	isMac := runtime.GOOS == "darwin"
	opts := application.WebviewWindowOptions{
		Name:             "main",
		Title:            "askify",
		Width:            1320,
		Height:           860,
		MinWidth:         420,
		MinHeight:        540,
		Hidden:           true,
		Frameless:        !isMac,
		BackgroundColour: application.NewRGB(r, g, b),
		URL:              targetURL,
		Windows: application.WindowsWindow{
			DisableMenu:                       true,
			DisableFramelessWindowDecorations: false,
		},
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBar{
				AppearsTransparent: true,
				HideTitle:          true,
				FullSizeContent:    true,
			},
			WebviewPreferences: application.MacWebviewPreferences{
				EnableAutoplayWithoutUserAction: application.Enabled,
			},
		},
	}
	win := mc.app.Window.NewWithOptions(opts)
	applyNativeWindowIcon(win)

	mc.ctrl.SetFramelessMain(true)
	mc.attachClosingHook(win)

	mc.mu.Lock()
	mc.seq++
	seq := mc.seq
	mc.win = win
	mc.hidden = !revealOnReady
	mc.releasing = false
	mc.pendingShow = revealOnReady
	mc.showingSetup = isSetupPageURL(targetURL)
	mc.mu.Unlock()

	if mc.mainWinPtr != nil {
		mc.mainWinPtr.Store(win)
	}
	mc.ctrl.SetMainWindowMaximised(win.IsMaximised())
	if revealOnReady {
		mc.ctrl.SetMainWindowState(desktop.WindowStateActive)
		time.AfterFunc(mainRevealFallback, func() {
			mc.revealBySeq(seq)
		})
	}
}

func (mc *mainWindowController) attachClosingHook(win *application.WebviewWindow) {
	win.RegisterHook(events.Common.WindowFocus, func(_ *application.WindowEvent) {
		if mc.ctrl != nil {
			mc.ctrl.MarkActive()
			mc.ctrl.SetMainWindowMaximised(win.IsMaximised())
		}
	})
	win.RegisterHook(events.Common.WindowMaximise, func(_ *application.WindowEvent) {
		if mc.ctrl != nil {
			mc.ctrl.SetMainWindowMaximised(true)
		}
	})
	win.RegisterHook(events.Common.WindowUnMaximise, func(_ *application.WindowEvent) {
		if mc.ctrl != nil {
			mc.ctrl.SetMainWindowMaximised(false)
		}
	})
	win.RegisterHook(events.Common.WindowRestore, func(_ *application.WindowEvent) {
		if mc.ctrl != nil {
			mc.ctrl.SetMainWindowMaximised(win.IsMaximised())
		}
	})
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if mc.quitting != nil && mc.quitting.Load() {
			return
		}
		mc.mu.Lock()
		isReleasing := mc.releasing && mc.win == win
		mc.mu.Unlock()
		if isReleasing {
			// 由后台低内存策略主动销毁窗口：放行关闭以彻底释放底层 WebView 进程
			return
		}
		if mc.ctrl != nil && mc.ctrl.CloseToTray() {
			mc.mu.Lock()
			mc.pendingShow = false
			mc.hidden = true
			mc.mu.Unlock()
			win.Hide()
			e.Cancel()
			mc.ctrl.SetMainWindowState(desktop.WindowStateHidden)
			mc.scheduleReleaseIfNeeded()
		}
	})
}

// FocusOrOpen 优先零刷新唤起已有主窗口（保留当前标签页、筛选与滚动位置，杜绝点击托盘反复 SetURL 闪白）；
// 仅在主窗尚未创建/已被释放，或当前页面形态与目标不一致（如从 /_desktop/setup 切入工作台，或断连切往 setup）时才执行导航。
func (mc *mainWindowController) FocusOrOpen(targetURL string) {
	if mc == nil || mc.app == nil || mc.ctrl == nil {
		return
	}
	mc.ctrl.MarkActive()
	mc.idleSched.Cancel()

	application.InvokeAsync(func() {
		mc.mu.Lock()
		win := mc.win
		showingSetup := mc.showingSetup
		mc.mu.Unlock()

		if win == nil {
			urlToLoad := targetURL
			if urlToLoad == "" {
				urlToLoad = mc.ctrl.InitialURL()
			}
			mc.createWindowLockedSync(urlToLoad, true)
			return
		}

		wantSetup := isSetupPageURL(targetURL)
		if targetURL != "" && showingSetup != wantSetup {
			mc.mu.Lock()
			wasHidden := mc.hidden
			mc.hidden = false
			mc.showingSetup = wantSetup
			if wasHidden {
				mc.seq++
				seq := mc.seq
				mc.pendingShow = true
				mc.mu.Unlock()
				mc.ctrl.SetMainWindowState(desktop.WindowStateActive)
				win.SetURL(targetURL)
				time.AfterFunc(mainRevealFallback, func() {
					mc.revealBySeq(seq)
				})
				return
			}
			mc.pendingShow = false
			mc.mu.Unlock()
			mc.ctrl.SetMainWindowState(desktop.WindowStateActive)
			win.SetURL(targetURL)
			win.UnMinimise()
			win.Show()
			win.Focus()
			return
		}

		mc.mu.Lock()
		mc.hidden = false
		mc.pendingShow = false
		mc.mu.Unlock()
		mc.ctrl.SetMainWindowState(desktop.WindowStateActive)
		win.UnMinimise()
		win.Show()
		win.Focus()
	})
}

// Show 唤起并聚焦主窗口：
// 1. 立即取消任何待触发的闲置释放计时器；
// 2. 若主窗已存活且位于主工作台 SPA 且前端已连接本地 SSE，优先通过 softEvent 做零刷新软导航（彻底避免 SetURL 整页白屏）；
// 3. 若主窗已被低内存策略释放，则按当前皮肤底色按需重建并走首帧就绪再显现流程。
func (mc *mainWindowController) Show(targetURL string, softEvent *desktop.DesktopClientEvent) {
	if mc == nil || mc.app == nil || mc.ctrl == nil {
		return
	}
	mc.ctrl.MarkActive()
	mc.idleSched.Cancel()

	wantMaximise := softEvent != nil && softEvent.Maximised != nil && *softEvent.Maximised
	application.InvokeAsync(func() {
		mc.mu.Lock()
		win := mc.win
		showingSetup := mc.showingSetup
		if wantMaximise {
			mc.pendingMaximise = true
		}
		mc.mu.Unlock()

		if win == nil {
			urlToLoad := targetURL
			if urlToLoad == "" {
				urlToLoad = mc.ctrl.InitialURL()
			}
			mc.createWindowLockedSync(urlToLoad, true)
			return
		}

		// 软导航优先：主窗当前已加载主工作台且与回环网关 SSE 保持连接时，直接推送控制事件免整页重载
		if softEvent != nil && !showingSetup && mc.ctrl.HasActiveDesktopClients() {
			delivered := mc.ctrl.PublishDesktopEvent(*softEvent)
			if delivered > 0 {
				mc.mu.Lock()
				mc.hidden = false
				mc.pendingShow = false
				doMax := mc.pendingMaximise
				mc.pendingMaximise = false
				mc.mu.Unlock()
				mc.ctrl.SetMainWindowState(desktop.WindowStateActive)
				win.UnMinimise()
				win.Show()
				if doMax && !win.IsMaximised() {
					win.Maximise()
					mc.ctrl.SetMainWindowMaximised(true)
				}
				win.Focus()
				return
			}
		}

		if targetURL != "" {
			// 仅在必要导航（如切连接模式重载、尚未连上 SPA 或切往 setup 页）时才使用 SetURL，并配合首帧就绪显示
			wantSetup := isSetupPageURL(targetURL)
			mc.mu.Lock()
			wasHidden := mc.hidden
			mc.hidden = false
			mc.showingSetup = wantSetup
			if wasHidden {
				mc.seq++
				seq := mc.seq
				mc.pendingShow = true
				mc.mu.Unlock()
				mc.ctrl.SetMainWindowState(desktop.WindowStateActive)
				win.SetURL(targetURL)
				time.AfterFunc(mainRevealFallback, func() {
					mc.revealBySeq(seq)
				})
				return
			}
			mc.pendingShow = false
			doMax := mc.pendingMaximise
			mc.pendingMaximise = false
			mc.mu.Unlock()
			mc.ctrl.SetMainWindowState(desktop.WindowStateActive)
			win.SetURL(targetURL)
			win.UnMinimise()
			win.Show()
			if doMax && !win.IsMaximised() {
				win.Maximise()
				mc.ctrl.SetMainWindowMaximised(true)
			}
			win.Focus()
			return
		}

		mc.mu.Lock()
		mc.hidden = false
		mc.pendingShow = false
		doMax := mc.pendingMaximise
		mc.pendingMaximise = false
		mc.mu.Unlock()
		mc.ctrl.SetMainWindowState(desktop.WindowStateActive)
		win.UnMinimise()
		win.Show()
		if doMax && !win.IsMaximised() {
			win.Maximise()
			mc.ctrl.SetMainWindowMaximised(true)
		}
		win.Focus()
	})
}

// Reveal 在主窗前端完成首帧挂载并回调 /_desktop/api/main/ready 后显现窗口，消除启动瞬间白屏。
func (mc *mainWindowController) Reveal() {
	if mc == nil {
		return
	}
	application.InvokeAsync(func() {
		mc.mu.Lock()
		// 收到主工作台 SPA 的 /_desktop/api/main/ready 回调即证明窗口已进入主工作台（即便由 setup 页内跳转而来）
		mc.showingSetup = false
		if !mc.pendingShow || mc.win == nil {
			mc.mu.Unlock()
			return
		}
		win := mc.win
		mc.pendingShow = false
		mc.hidden = false
		doMax := mc.pendingMaximise
		mc.pendingMaximise = false
		mc.mu.Unlock()

		mc.ctrl.SetMainWindowState(desktop.WindowStateActive)
		win.UnMinimise()
		win.Show()
		if doMax && !win.IsMaximised() {
			win.Maximise()
			mc.ctrl.SetMainWindowMaximised(true)
		}
		win.Focus()
	})
}

func (mc *mainWindowController) revealBySeq(seq uint64) {
	if mc == nil {
		return
	}
	application.InvokeAsync(func() {
		mc.mu.Lock()
		if !mc.pendingShow || mc.seq != seq || mc.win == nil {
			mc.mu.Unlock()
			return
		}
		win := mc.win
		mc.pendingShow = false
		mc.hidden = false
		doMax := mc.pendingMaximise
		mc.pendingMaximise = false
		mc.mu.Unlock()

		mc.ctrl.SetMainWindowState(desktop.WindowStateActive)
		win.UnMinimise()
		win.Show()
		if doMax && !win.IsMaximised() {
			win.Maximise()
			mc.ctrl.SetMainWindowMaximised(true)
		}
		win.Focus()
	})
}

// OnPolicyChanged 在用户修改后台内存策略后重新评估当前隐藏状态下的释放计时器。
func (mc *mainWindowController) OnPolicyChanged() {
	if mc == nil {
		return
	}
	if mc.ctrl != nil && mc.ctrl.BackgroundMemoryMode() == core.BackgroundMemoryBrowserOnly {
		mc.ReleaseNow()
		return
	}
	mc.mu.Lock()
	hidden := mc.hidden && mc.win != nil
	mc.mu.Unlock()
	if !hidden {
		mc.idleSched.Cancel()
		return
	}
	mc.scheduleReleaseIfNeeded()
}

// ReleaseNow 立即销毁当前主窗 WebView（无论可见或隐藏，用于切换到 browser_only 0-WebView 模式时彻底释放内存）。
func (mc *mainWindowController) ReleaseNow() {
	if mc == nil || mc.ctrl == nil {
		return
	}
	mc.idleSched.Cancel()
	application.InvokeAsync(func() {
		if mc.quitting != nil && mc.quitting.Load() {
			return
		}
		mc.mu.Lock()
		win := mc.win
		if win == nil {
			mc.hidden = true
			mc.pendingShow = false
			mc.mu.Unlock()
			mc.ctrl.SetMainWindowState(desktop.WindowStateReleased)
			return
		}
		mc.releasing = true
		mc.hidden = true
		mc.pendingShow = false
		mc.mu.Unlock()

		closeWebviewWindowAndRelease(win)

		mc.mu.Lock()
		if mc.win == win {
			mc.win = nil
			mc.showingSetup = false
		}
		mc.releasing = false
		mc.mu.Unlock()

		if mc.mainWinPtr != nil {
			mc.mainWinPtr.Store(nil)
		}
		mc.ctrl.SetMainWindowState(desktop.WindowStateReleased)
		debug.FreeOSMemory()
	})
}

func (mc *mainWindowController) scheduleReleaseIfNeeded() {
	if mc == nil || mc.ctrl == nil {
		return
	}
	mode := mc.ctrl.BackgroundMemoryMode()
	switch mode {
	case core.BackgroundMemoryAggressive:
		mc.idleSched.Schedule(aggressiveReleaseDelay, func() {
			mc.ReleaseIfHidden()
		})
	case core.BackgroundMemoryIdle:
		delay := time.Duration(mc.ctrl.IdleReleaseMinutes()) * time.Minute
		mc.idleSched.Schedule(delay, func() {
			mc.ReleaseIfHidden()
		})
	default:
		// keep：常驻极速，不释放主窗 WebView
		mc.idleSched.Cancel()
	}
}

// ReleaseIfHidden 若主窗当前处于隐藏状态，销毁其 WebView 实例以释放后台内存，纯 Go 托盘与通知保持常驻。
func (mc *mainWindowController) ReleaseIfHidden() {
	if mc == nil || mc.ctrl == nil {
		return
	}
	mc.idleSched.Cancel()
	application.InvokeAsync(func() {
		if mc.quitting != nil && mc.quitting.Load() {
			return
		}
		mc.mu.Lock()
		if !mc.hidden || mc.win == nil {
			mc.mu.Unlock()
			return
		}
		win := mc.win
		mc.releasing = true
		mc.pendingShow = false
		mc.mu.Unlock()

		closeWebviewWindowAndRelease(win)

		mc.mu.Lock()
		if mc.win == win {
			mc.win = nil
			mc.showingSetup = false
		}
		mc.releasing = false
		mc.mu.Unlock()

		if mc.mainWinPtr != nil {
			mc.mainWinPtr.Store(nil)
		}
		mc.ctrl.SetMainWindowState(desktop.WindowStateReleased)
		debug.FreeOSMemory()
	})
}

// Rebuild 强制销毁当前主窗口并按当前皮肤底色新建 WebView（即使窗口处于可见态，专门用于修复休眠/锁屏后 WebView2 GPU 表面黑屏或白屏）。
func (mc *mainWindowController) Rebuild(targetURL string) {
	if mc == nil || mc.app == nil || mc.ctrl == nil {
		return
	}
	mc.ctrl.MarkActive()
	mc.idleSched.Cancel()

	application.InvokeAsync(func() {
		if mc.quitting != nil && mc.quitting.Load() {
			return
		}
		mc.mu.Lock()
		oldWin := mc.win
		if oldWin != nil {
			mc.releasing = true
			mc.pendingShow = false
		}
		mc.mu.Unlock()

		if oldWin != nil {
			closeWebviewWindowAndRelease(oldWin)
			mc.mu.Lock()
			if mc.win == oldWin {
				mc.win = nil
			}
			mc.releasing = false
			mc.mu.Unlock()
			if mc.mainWinPtr != nil {
				mc.mainWinPtr.Store(nil)
			}
			debug.FreeOSMemory()
		}

		urlToLoad := targetURL
		if urlToLoad == "" {
			urlToLoad = mc.ctrl.InitialURL()
		}
		mc.createWindowLockedSync(urlToLoad, true)
	})
}

// OnSystemWake 在系统从休眠/挂起唤醒时保护 Windows WebView2 不出现黑屏：
// 1. 若主窗处于后台隐藏态，直接释放可能已失效的旧 WebView2 表面，下次点击托盘时以全新表面显现；
// 2. 若主窗处于前台可见态，延迟 1.5 秒等待显示驱动与 DWM 恢复；若 WebView2 渲染进程已掉线（无活跃 SSE），自动重建主窗。
func (mc *mainWindowController) OnSystemWake() {
	if mc == nil || mc.ctrl == nil || runtime.GOOS != "windows" {
		return
	}
	mc.mu.Lock()
	hasWin := mc.win != nil
	isHidden := mc.hidden
	mc.mu.Unlock()
	if !hasWin {
		return
	}
	if isHidden {
		mc.ReleaseIfHidden()
		return
	}
	time.AfterFunc(1500*time.Millisecond, func() {
		if mc.quitting != nil && mc.quitting.Load() {
			return
		}
		mc.mu.Lock()
		stillVisible := mc.win != nil && !mc.hidden
		mc.mu.Unlock()
		if stillVisible && !mc.ctrl.HasActiveDesktopClients() {
			mc.Rebuild("")
		}
	})
}

// Stop 在应用退出时停止后台释放定时器。
func (mc *mainWindowController) Stop() {
	if mc != nil && mc.idleSched != nil {
		mc.idleSched.Stop()
	}
}

// HandleWindowAction 响应前端融合顶栏通过 /_desktop/api/main/window 发出的原生窗口控制指令。
func (mc *mainWindowController) HandleWindowAction(action string) error {
	if mc == nil {
		return nil
	}
	mc.mu.Lock()
	win := mc.win
	mc.mu.Unlock()
	if win == nil {
		return nil
	}

	switch {
	case action == "drag":
		// HandleMessage("wails:drag") 内部会调用 InvokeSync 切回主线程，必须在独立 goroutine 中执行避免重入死锁。
		go win.HandleMessage("wails:drag")
	case strings.HasPrefix(action, "resize:"):
		// 桥接 Windows 无框窗口四边与四角原生拖拽缩放（wails:resize:n-resize 等），避免主线程重入死锁。
		edge := strings.TrimPrefix(action, "resize:")
		go win.HandleMessage("wails:resize:" + edge)
	case action == "minimise":
		application.InvokeAsync(func() {
			win.Minimise()
		})
	case action == "toggle_maximise":
		application.InvokeAsync(func() {
			win.ToggleMaximise()
			if mc.ctrl != nil {
				mc.ctrl.SetMainWindowMaximised(win.IsMaximised())
			}
		})
	case action == "close":
		application.InvokeAsync(func() {
			// 若开启关闭驻留托盘，按与原生 × 一致的逻辑隐藏并按策略调度内存释放。
			if mc.quitting == nil || !mc.quitting.Load() {
				if mc.ctrl != nil && mc.ctrl.CloseToTray() {
					mc.mu.Lock()
					mc.pendingShow = false
					mc.hidden = true
					mc.mu.Unlock()
					win.Hide()
					mc.ctrl.SetMainWindowState(desktop.WindowStateHidden)
					mc.scheduleReleaseIfNeeded()
					return
				}
			}
			win.Close()
		})
	case action == "reload":
		application.InvokeAsync(func() {
			win.Reload()
		})
	case action == "rebuild":
		snap := mc.ctrl.Snapshot()
		if snap.State == desktop.StateConnected {
			mc.Rebuild(mc.ctrl.GatewayURL() + "/")
		} else {
			mc.Rebuild(mc.ctrl.SetupURL())
		}
	}
	return nil
}
