package main

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/mudssky/agent-bench/internal/core"
	"github.com/mudssky/agent-bench/internal/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type trayController struct {
	app        *application.App
	ctrl       *desktop.Controller
	tray       *application.SystemTray
	menu       *application.Menu
	openMain   func()
	openSetup  func()
	quitApp    func()

	mu          sync.Mutex
	statusItem  *application.MenuItem
	openItem    *application.MenuItem
	updateItem  *application.MenuItem
	remoteItem  *application.MenuItem
	localItem   *application.MenuItem
	cacheStatIt *application.MenuItem
}

func newTrayController(
	app *application.App,
	ctrl *desktop.Controller,
	openMain func(),
	openSetup func(),
	quitApp func(),
) *trayController {
	tray := app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(trayMacTemplatePNG)
	} else {
		tray.SetIcon(trayLightPNG)
		tray.SetDarkModeIcon(trayDarkPNG)
	}

	tc := &trayController{
		app:       app,
		ctrl:      ctrl,
		tray:      tray,
		menu:      app.NewMenu(),
		openMain:  openMain,
		openSetup: openSetup,
		quitApp:   quitApp,
	}

	tc.statusItem = tc.menu.Add("agent-bench · 初始化中").SetEnabled(false)
	tc.openItem = tc.menu.Add("打开工作台").OnClick(func(_ *application.Context) {
		tc.openMain()
	})
	tc.menu.Add("桌面与连接设置…").OnClick(func(_ *application.Context) {
		tc.openSetup()
	})
	tc.updateItem = tc.menu.Add("检查桌面端更新").OnClick(func(_ *application.Context) {
		go tc.handleUpdateClick()
	})

	tc.menu.AddSeparator()

	modeSub := tc.menu.AddSubmenu("连接模式")
	tc.remoteItem = modeSub.AddCheckbox("远端模式", false).OnClick(func(_ *application.Context) {
		go tc.switchToRemote()
	})
	tc.localItem = modeSub.AddCheckbox("本机模式", false).OnClick(func(_ *application.Context) {
		go tc.switchToLocal()
	})

	toolsSub := tc.menu.AddSubmenu("工具与维护")
	toolsSub.Add("测试提问弹窗").OnClick(func(_ *application.Context) {
		go func() {
			tc.ctrl.TriggerTestPopup("ask")
		}()
	})
	toolsSub.Add("测试通知弹窗").OnClick(func(_ *application.Context) {
		go func() {
			tc.ctrl.TriggerTestPopup("notify")
		}()
	})
	toolsSub.AddSeparator()
	tc.cacheStatIt = toolsSub.Add("缓存：0 B").SetEnabled(false)
	toolsSub.Add("清空本地缓存").OnClick(func(_ *application.Context) {
		go func() {
			_ = tc.ctrl.ClearCache()
			tc.Update(tc.ctrl.Snapshot())
		}()
	})
	toolsSub.Add("释放后台 WebView 内存").OnClick(func(_ *application.Context) {
		go func() {
			tc.ctrl.RequestReleaseMemory("all")
			tc.Update(tc.ctrl.Snapshot())
		}()
	})
	toolsSub.AddSeparator()
	toolsSub.Add("在浏览器打开").OnClick(func(_ *application.Context) {
		if gw := tc.ctrl.GatewayURL(); gw != "" {
			_ = tc.app.Browser.OpenURL(gw + "/")
		}
	})

	tc.menu.AddSeparator()

	tc.menu.Add("退出 agent-bench").OnClick(func(_ *application.Context) {
		tc.quitApp()
	})

	tray.SetMenu(tc.menu)
	if runtime.GOOS != "darwin" {
		tray.OnClick(func() {
			tc.openMain()
		})
	}

	tc.Update(ctrl.Snapshot())
	return tc
}

func (tc *trayController) switchToRemote() {
	snap := tc.ctrl.Snapshot()
	if snap.RemoteURL == "" {
		tc.openSetup()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if err := tc.ctrl.SwitchToRemote(ctx, snap.RemoteURL, "", true); err != nil {
		tc.openSetup()
		return
	}
	tc.openMain()
}

func (tc *trayController) handleUpdateClick() {
	snap := tc.ctrl.Snapshot()
	if snap.Update.Status == desktop.UpdateStatusAvailable {
		_, _ = tc.ctrl.StartApplyUpdate()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	st, err := tc.ctrl.CheckForUpdate(ctx)
	if err == nil && st.Status == desktop.UpdateStatusAvailable {
		tc.openSetup()
	}
}

func (tc *trayController) switchToLocal() {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if err := tc.ctrl.SwitchToLocal(ctx, true); err != nil {
		tc.openSetup()
		return
	}
	tc.openMain()
}

// Update 将最新运行时状态同步至系统托盘角标、提示文案与菜单项（安全调度到 UI 主线程）。
func (tc *trayController) Update(snap desktop.Snapshot) {
	if tc == nil || tc.tray == nil {
		return
	}
	application.InvokeAsync(func() {
		tc.mu.Lock()
		defer tc.mu.Unlock()

		modeText := "未连接"
		switch snap.State {
		case desktop.StateConnected:
			if snap.Mode == core.DesktopModeLocal {
				if snap.LocalKind == desktop.LocalKindAttached {
					modeText = "本机（复用）"
				} else {
					modeText = "本机（内嵌）"
				}
			} else {
				modeText = "远端已连接"
			}
		case desktop.StateSetup:
			modeText = "等待连接配置"
		case desktop.StateError:
			modeText = "连接异常"
		}

		pendingText := "已清零"
		if snap.PendingCount > 0 {
			pendingText = fmt.Sprintf("%d 待办", snap.PendingCount)
		}

		if runtime.GOOS == "darwin" {
			if snap.PendingCount > 0 {
				tc.tray.SetLabel(fmt.Sprintf("%d", snap.PendingCount))
			} else {
				tc.tray.SetLabel("")
			}
		}
		tc.tray.SetTooltip(fmt.Sprintf("agent-bench · %s · %s", modeText, pendingText))

		tc.statusItem.SetLabel(fmt.Sprintf("状态：%s · %s", modeText, pendingText))
		if snap.PendingCount > 0 {
			tc.openItem.SetLabel(fmt.Sprintf("打开工作台（%d 待办）", snap.PendingCount))
		} else {
			tc.openItem.SetLabel("打开工作台")
		}
		tc.remoteItem.SetChecked(snap.Mode == core.DesktopModeRemote && snap.State == desktop.StateConnected)
		tc.localItem.SetChecked(snap.Mode == core.DesktopModeLocal && snap.State == desktop.StateConnected)

		cacheUsed := formatCompactBytes(snap.Cache.TotalBytes)
		cacheMax := formatCompactBytes(snap.Cache.MaxBytes)
		tc.cacheStatIt.SetLabel(fmt.Sprintf("缓存：%s / %s（%d 项）", cacheUsed, cacheMax, snap.Cache.EntryCount))
		if tc.updateItem != nil {
			switch snap.Update.Status {
			case desktop.UpdateStatusAvailable:
				tc.updateItem.SetLabel("发现新版 · 点击更新并重启")
				tc.updateItem.SetEnabled(true)
			case desktop.UpdateStatusDownloading:
				tc.updateItem.SetLabel(fmt.Sprintf("正在下载更新（%d%%）…", snap.Update.Progress))
				tc.updateItem.SetEnabled(false)
			case desktop.UpdateStatusApplying:
				tc.updateItem.SetLabel("正在替换并重启…")
				tc.updateItem.SetEnabled(false)
			case desktop.UpdateStatusChecking:
				tc.updateItem.SetLabel("正在检查更新…")
				tc.updateItem.SetEnabled(false)
			case desktop.UpdateStatusUpToDate:
				tc.updateItem.SetLabel("检查桌面端更新（已是最新）")
				tc.updateItem.SetEnabled(true)
			default:
				tc.updateItem.SetLabel("检查桌面端更新")
				tc.updateItem.SetEnabled(true)
			}
		}
		tc.menu.Update()
	})
}

func formatCompactBytes(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	const (
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
	)
	switch {
	case n >= gib:
		return fmt.Sprintf("%.1f GiB", float64(n)/float64(gib))
	case n >= mib:
		return fmt.Sprintf("%.1f MiB", float64(n)/float64(mib))
	case n >= kib:
		return fmt.Sprintf("%.1f KiB", float64(n)/float64(kib))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
