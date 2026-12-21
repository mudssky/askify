package main

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/mudssky/agent-bench/internal/core"
	"github.com/mudssky/agent-bench/internal/desktop"
)

type trayController struct {
	app         *application.App
	ctrl        *desktop.Controller
	tray        *application.SystemTray
	menu        *application.Menu
	openMain    func()
	reloadMain  func()
	openSetup   func()
	rebuildMain func()
	restartApp  func()
	quitApp     func()

	mu             sync.Mutex
	statusItem     *application.MenuItem
	openItem       *application.MenuItem
	openPopupItem  *application.MenuItem
	claimPopupItem *application.MenuItem
	dndStatusItem  *application.MenuItem
	dndOffItem     *application.MenuItem
	updateItem     *application.MenuItem
	remoteItem     *application.MenuItem
	localItem      *application.MenuItem
	cacheStatIt    *application.MenuItem
}

func newTrayController(
	app *application.App,
	ctrl *desktop.Controller,
	openMain func(),
	reloadMain func(),
	openSetup func(),
	rebuildMain func(),
	restartApp func(),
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
		app:         app,
		ctrl:        ctrl,
		tray:        tray,
		menu:        app.NewMenu(),
		openMain:    openMain,
		reloadMain:  reloadMain,
		openSetup:   openSetup,
		rebuildMain: rebuildMain,
		restartApp:  restartApp,
		quitApp:     quitApp,
	}

	tc.statusItem = tc.menu.Add("agent-bench · 初始化中").SetEnabled(false)
	tc.openItem = tc.menu.Add("打开工作台").OnClick(func(_ *application.Context) {
		tc.openMain()
	})
	tc.openPopupItem = tc.menu.Add("弹窗处理待办").SetEnabled(false).OnClick(func(_ *application.Context) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			_, ok, err := tc.ctrl.OpenNextPendingPopup(ctx)
			if err != nil {
				tc.ctrl.SendLocalNotification("ab-popup-open-err", "拉取待办失败", err.Error())
				return
			}
			if !ok {
				tc.ctrl.SendLocalNotification("ab-popup-empty", "当前无待办条目", "所有待审项均已清零。")
			}
		}()
	})
	tc.menu.Add("在浏览器打开").OnClick(func(_ *application.Context) {
		if gw := tc.ctrl.GatewayURL(); gw != "" {
			_ = tc.app.Browser.OpenURL(gw + "/")
		}
	})
	tc.menu.Add("桌面与连接设置…").OnClick(func(_ *application.Context) {
		tc.openSetup()
	})
	tc.claimPopupItem = tc.menu.AddCheckbox("由本机接收弹窗", true).OnClick(func(_ *application.Context) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			_, _ = tc.ctrl.ClaimPopupOwnership(ctx)
			tc.Update(tc.ctrl.Snapshot())
		}()
	})

	dndSub := tc.menu.AddSubmenu("勿扰模式（本机静默）")
	tc.dndStatusItem = dndSub.Add("状态：正常接收").SetEnabled(false)
	dndSub.AddSeparator()
	dndSub.Add("开启勿扰（直到手动关闭）").OnClick(func(_ *application.Context) {
		go func() {
			_ = tc.ctrl.SetDND(true, 0)
		}()
	})
	dndSub.Add("勿扰 1 小时").OnClick(func(_ *application.Context) {
		go func() {
			_ = tc.ctrl.SetDND(true, time.Hour)
		}()
	})
	dndSub.Add("勿扰 2 小时").OnClick(func(_ *application.Context) {
		go func() {
			_ = tc.ctrl.SetDND(true, 2*time.Hour)
		}()
	})
	dndSub.AddSeparator()
	tc.dndOffItem = dndSub.Add("关闭勿扰，恢复弹窗").OnClick(func(_ *application.Context) {
		go func() {
			_ = tc.ctrl.SetDND(false, 0)
		}()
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
	toolsSub.Add("重建主窗口（修复黑屏/白屏）").OnClick(func(_ *application.Context) {
		if tc.rebuildMain != nil {
			tc.rebuildMain()
		}
	})
	toolsSub.Add("释放后台 WebView 内存").OnClick(func(_ *application.Context) {
		go func() {
			tc.ctrl.RequestReleaseMemory("all")
			tc.Update(tc.ctrl.Snapshot())
		}()
	})

	tc.menu.AddSeparator()

	tc.menu.Add("重启 agent-bench").OnClick(func(_ *application.Context) {
		if tc.restartApp != nil {
			tc.restartApp()
		}
	})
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
	if tc.reloadMain != nil {
		tc.reloadMain()
		return
	}
	tc.openMain()
}

func (tc *trayController) handleUpdateClick() {
	snap := tc.ctrl.Snapshot()
	if snap.Update.Status == desktop.UpdateStatusAvailable {
		st, err := tc.ctrl.StartApplyUpdate()
		if err != nil {
			tc.ctrl.SendLocalNotification("ab-update-error", "启动更新失败", err.Error())
			return
		}
		ver := strings.TrimSpace(st.LatestVersion)
		if ver == "" {
			ver = "最新版本"
		}
		tc.ctrl.SendLocalNotification(
			"ab-update-downloading",
			"正在更新 agent-bench",
			fmt.Sprintf("正在后台下载 %s，校验通过后会自动替换并重启。", ver),
		)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	st, err := tc.ctrl.CheckForUpdate(ctx)
	if err != nil || st.Status == desktop.UpdateStatusError {
		msg := strings.TrimSpace(st.Error)
		if msg == "" && err != nil {
			msg = err.Error()
		}
		tc.ctrl.SendLocalNotification("ab-update-check-error", "检查桌面端更新失败", msg)
		return
	}
	switch st.Status {
	case desktop.UpdateStatusAvailable:
		ver := strings.TrimSpace(st.LatestVersion)
		if ver == "" {
			ver = "新版本"
		}
		body := fmt.Sprintf("检测到 %s，再次点击托盘「发现新版 · 点击更新并重启」即可自动下载并重启（不依赖窗口界面）。", ver)
		if notes := strings.TrimSpace(st.Notes); notes != "" {
			body = fmt.Sprintf("检测到 %s：%s（再次点击托盘更新项即可自动更新并重启）", ver, notes)
		}
		tc.ctrl.SendLocalNotification("ab-update-available", "发现 agent-bench 桌面端新版", body)
	case desktop.UpdateStatusUpToDate:
		ver := strings.TrimSpace(st.CurrentVersion)
		if ver == "" {
			ver = "当前版本"
		}
		tc.ctrl.SendLocalNotification("ab-update-uptodate", "桌面端已是最新版本", fmt.Sprintf("当前版本 %s 与服务端一致。", ver))
	case desktop.UpdateStatusUnavailable:
		msg := strings.TrimSpace(st.Error)
		if msg == "" {
			msg = "服务端暂未发布适用于当前平台的桌面端安装包。"
		}
		tc.ctrl.SendLocalNotification("ab-update-unavailable", "暂无可用更新包", msg)
	}
}

func (tc *trayController) switchToLocal() {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if err := tc.ctrl.SwitchToLocal(ctx, true); err != nil {
		tc.openSetup()
		return
	}
	if tc.reloadMain != nil {
		tc.reloadMain()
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
		if snap.DNDActive {
			modeText += " · 勿扰中"
		}
		tc.tray.SetTooltip(fmt.Sprintf("agent-bench · %s · %s", modeText, pendingText))

		tc.statusItem.SetLabel(fmt.Sprintf("状态：%s · %s", modeText, pendingText))
		if tc.claimPopupItem != nil {
			if snap.Mode == core.DesktopModeRemote && snap.State == desktop.StateConnected {
				tc.claimPopupItem.SetEnabled(true)
				tc.claimPopupItem.SetChecked(snap.IsPopupOwner)
				if snap.IsPopupOwner {
					tc.claimPopupItem.SetLabel("本机正在接收弹窗（点击锁定本机）")
				} else if snap.PopupRouting != nil && snap.PopupRouting.EffectiveDeviceName != "" {
					tc.claimPopupItem.SetLabel(fmt.Sprintf("由本机接收弹窗（当前：%s）", snap.PopupRouting.EffectiveDeviceName))
				} else {
					tc.claimPopupItem.SetLabel("由本机接收弹窗")
				}
			} else {
				tc.claimPopupItem.SetEnabled(false)
				tc.claimPopupItem.SetChecked(true)
				tc.claimPopupItem.SetLabel("由本机接收弹窗（单机模式）")
			}
		}
		if tc.dndStatusItem != nil && tc.dndOffItem != nil {
			if snap.DNDActive {
				if snap.DNDUntil != "" {
					if t, err := time.Parse(time.RFC3339, snap.DNDUntil); err == nil {
						tc.dndStatusItem.SetLabel(fmt.Sprintf("状态：勿扰中（至 %s）", t.Local().Format("15:04")))
					} else {
						tc.dndStatusItem.SetLabel("状态：勿扰中")
					}
				} else {
					tc.dndStatusItem.SetLabel("状态：勿扰中（直到手动关闭）")
				}
				tc.dndOffItem.SetEnabled(true)
			} else {
				tc.dndStatusItem.SetLabel("状态：正常接收弹窗")
				tc.dndOffItem.SetEnabled(false)
			}
		}
		if snap.PendingCount > 0 {
			tc.openItem.SetLabel(fmt.Sprintf("打开工作台（%d 待办）", snap.PendingCount))
			if tc.openPopupItem != nil {
				tc.openPopupItem.SetLabel(fmt.Sprintf("弹窗处理待办（%d 条）", snap.PendingCount))
				tc.openPopupItem.SetEnabled(snap.State == desktop.StateConnected)
			}
		} else {
			tc.openItem.SetLabel("打开工作台")
			if tc.openPopupItem != nil {
				tc.openPopupItem.SetLabel("弹窗处理待办（无待办）")
				tc.openPopupItem.SetEnabled(false)
			}
		}
		tc.remoteItem.SetChecked(snap.Mode == core.DesktopModeRemote && snap.State == desktop.StateConnected)
		tc.localItem.SetChecked(snap.Mode == core.DesktopModeLocal && snap.State == desktop.StateConnected)

		cacheUsed := formatCompactBytes(snap.Cache.TotalBytes)
		cacheMax := formatCompactBytes(snap.Cache.MaxBytes)
		tc.cacheStatIt.SetLabel(fmt.Sprintf("缓存：%s / %s（%d 项）", cacheUsed, cacheMax, snap.Cache.EntryCount))
		if tc.updateItem != nil {
			switch snap.Update.Status {
			case desktop.UpdateStatusAvailable:
				if ver := strings.TrimSpace(snap.Update.LatestVersion); ver != "" {
					tc.updateItem.SetLabel(fmt.Sprintf("发现新版（%s）· 点击更新并重启", ver))
				} else {
					tc.updateItem.SetLabel("发现新版 · 点击更新并重启")
				}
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
			case desktop.UpdateStatusError:
				tc.updateItem.SetLabel("检查更新失败 · 点击重试")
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
