package main

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/desktop"
)

type trayController struct {
	app         *application.App
	ctrl        *desktop.Controller
	tray        *application.SystemTray
	menu        *application.Menu
	locale      string
	openMain    func()
	reloadMain  func()
	openSetup   func()
	rebuildMain func()
	restartApp  func()
	quitApp     func()

	mu                 sync.Mutex
	statusItem         *application.MenuItem
	openItem           *application.MenuItem
	openPopupItem      *application.MenuItem
	claimPopupItem     *application.MenuItem
	dndStatusItem      *application.MenuItem
	dndOffItem         *application.MenuItem
	autoStartItem      *application.MenuItem
	autoStartSupported bool
	updateItem         *application.MenuItem
	remoteItem         *application.MenuItem
	localItem          *application.MenuItem
	memoryModeItems    map[core.DesktopBackgroundMemoryMode]*application.MenuItem
	cacheStatIt        *application.MenuItem
	profiles           []desktop.ProfileSummary
	profilesSig        string
	profileItems       map[string]*application.MenuItem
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
	locale string,
) *trayController {
	tray := app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(trayMacTemplatePNG)
	} else {
		tray.SetIcon(trayLightPNG)
		tray.SetDarkModeIcon(trayDarkPNG)
	}

	resolvedLocale := strings.TrimSpace(locale)
	if resolvedLocale == "" {
		resolvedLocale = desktop.DetectSystemLocale()
	} else {
		resolvedLocale = desktop.NormalizeLocale(resolvedLocale)
	}

	initSnap := ctrl.Snapshot()
	tc := &trayController{
		app:                app,
		ctrl:               ctrl,
		tray:               tray,
		locale:             resolvedLocale,
		openMain:           openMain,
		reloadMain:         reloadMain,
		openSetup:          openSetup,
		rebuildMain:        rebuildMain,
		restartApp:         restartApp,
		quitApp:            quitApp,
		autoStartSupported: initSnap.AutoStart.Supported,
	}

	if runtime.GOOS == "windows" {
		// Windows 端接管右键并按最新快照实时弹出原生 Win32 顶层宿主菜单，
		// 绕开 Wails v3.1.0 托盘窗口使用 HWND_MESSAGE 导致 SetForegroundWindow / TrackPopupMenuEx 静默失效的问题。
		tray.OnRightClick(func() {
			tc.openNativeTrayMenu()
		})
	} else {
		tc.buildMenuLocked()
		tray.SetMenu(tc.menu)
	}
	if runtime.GOOS != "darwin" {
		tray.OnClick(func() {
			tc.openMain()
		})
	}

	tc.Update(initSnap)
	return tc
}

// Stop 在应用退出时释放平台原生托盘菜单宿主资源。
func (tc *trayController) Stop() {
	if tc == nil {
		return
	}
	tc.stopNativeTrayMenu()
}

// buildMenuLocked 按当前 tc.locale 重建全部静态与子菜单项（调用方需持有 tc.mu 或处于初始化阶段）。
func (tc *trayController) buildMenuLocked() {
	tc.menu = tc.app.NewMenu()

	tc.statusItem = tc.menu.Add(tc.menuLabelLocked("tray.status.initializing")).SetEnabled(false)
	tc.openItem = tc.menu.Add(tc.menuLabelLocked("tray.open_workbench")).OnClick(func(_ *application.Context) {
		tc.openMain()
	})
	tc.openPopupItem = tc.menu.Add(tc.menuLabelLocked("tray.open_popup")).SetEnabled(false).OnClick(func(_ *application.Context) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			_, ok, err := tc.ctrl.OpenNextPendingPopup(ctx)
			if err != nil {
				tc.ctrl.SendLocalNotification("askify-popup-open-err", tc.t("notify.popup_open_failed.title"), err.Error())
				return
			}
			if !ok {
				tc.ctrl.SendLocalNotification("askify-popup-empty", tc.t("notify.popup_empty.title"), tc.t("notify.popup_empty.body"))
			}
		}()
	})
	tc.menu.Add(tc.menuLabelLocked("tray.open_in_browser")).OnClick(func(_ *application.Context) {
		if gw := tc.ctrl.GatewayURL(); gw != "" {
			_ = tc.app.Browser.OpenURL(gw + "/")
		}
	})
	tc.menu.Add(tc.menuLabelLocked("tray.open_settings")).OnClick(func(_ *application.Context) {
		tc.openSetup()
	})
	tc.claimPopupItem = tc.menu.AddCheckbox(tc.menuLabelLocked("tray.claim_popup"), true).OnClick(func(_ *application.Context) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			_, _ = tc.ctrl.ClaimPopupOwnership(ctx)
			tc.Update(tc.ctrl.Snapshot())
		}()
	})

	dndSub := tc.menu.AddSubmenu(tc.menuLabelLocked("tray.dnd.menu"))
	tc.dndStatusItem = dndSub.Add(tc.menuLabelLocked("tray.dnd.status_normal")).SetEnabled(false)
	dndSub.AddSeparator()
	dndSub.Add(tc.menuLabelLocked("tray.dnd.enable_indefinite")).OnClick(func(_ *application.Context) {
		go func() {
			_ = tc.ctrl.SetDND(true, 0)
		}()
	})
	dndSub.Add(tc.menuLabelLocked("tray.dnd.enable_1h")).OnClick(func(_ *application.Context) {
		go func() {
			_ = tc.ctrl.SetDND(true, time.Hour)
		}()
	})
	dndSub.Add(tc.menuLabelLocked("tray.dnd.enable_2h")).OnClick(func(_ *application.Context) {
		go func() {
			_ = tc.ctrl.SetDND(true, 2*time.Hour)
		}()
	})
	dndSub.AddSeparator()
	tc.dndOffItem = dndSub.Add(tc.menuLabelLocked("tray.dnd.disable")).OnClick(func(_ *application.Context) {
		go func() {
			_ = tc.ctrl.SetDND(false, 0)
		}()
	})

	tc.autoStartItem = nil
	if tc.autoStartSupported {
		tc.autoStartItem = tc.menu.AddCheckbox(tc.menuLabelLocked("tray.autostart"), false).OnClick(func(_ *application.Context) {
			go func() {
				cur := tc.ctrl.Snapshot().AutoStart.Enabled
				if _, err := tc.ctrl.SetAutoStart(!cur); err != nil {
					tc.ctrl.SendLocalNotification("askify-autostart-err", tc.t("notify.autostart_failed.title"), err.Error())
				}
				tc.Update(tc.ctrl.Snapshot())
			}()
		})
	}

	tc.updateItem = tc.menu.Add(tc.menuLabelLocked("tray.update.check")).OnClick(func(_ *application.Context) {
		go tc.handleUpdateClick()
	})

	tc.menu.AddSeparator()

	tc.profileItems = make(map[string]*application.MenuItem)
	if len(tc.profiles) > 0 {
		profSub := tc.menu.AddSubmenu(tc.menuLabelLocked("tray.profiles.menu"))
		for _, p := range tc.profiles {
			prof := p
			label := prof.Name
			if prof.Label != "" && !strings.EqualFold(prof.Label, prof.Name) {
				label = fmt.Sprintf("%s (%s)", prof.Label, prof.Name)
			}
			if runtime.GOOS == "windows" {
				label = strings.ReplaceAll(label, "&", "&&")
			}
			item := profSub.AddCheckbox(label, prof.Active).OnClick(func(_ *application.Context) {
				go tc.switchToProfile(prof.Name)
			})
			tc.profileItems[prof.Name] = item
		}
		profSub.AddSeparator()
		profSub.Add(tc.menuLabelLocked("tray.profiles.manage")).OnClick(func(_ *application.Context) {
			tc.openSetup()
		})
	}

	modeSub := tc.menu.AddSubmenu(tc.menuLabelLocked("tray.mode.menu"))
	tc.remoteItem = modeSub.AddCheckbox(tc.menuLabelLocked("tray.mode.remote"), false).OnClick(func(_ *application.Context) {
		go tc.switchToRemote()
	})
	tc.localItem = modeSub.AddCheckbox(tc.menuLabelLocked("tray.mode.local"), false).OnClick(func(_ *application.Context) {
		go tc.switchToLocal()
	})

	memSub := tc.menu.AddSubmenu(tc.menuLabelLocked("tray.memory.menu"))
	tc.memoryModeItems = make(map[core.DesktopBackgroundMemoryMode]*application.MenuItem, 4)
	for _, entry := range []struct {
		mode core.DesktopBackgroundMemoryMode
		key  string
	}{
		{core.BackgroundMemoryKeep, "tray.memory.keep"},
		{core.BackgroundMemoryIdle, "tray.memory.idle"},
		{core.BackgroundMemoryAggressive, "tray.memory.aggressive"},
		{core.BackgroundMemoryBrowserOnly, "tray.memory.browser_only"},
	} {
		targetMode := entry.mode
		tc.memoryModeItems[targetMode] = memSub.AddCheckbox(tc.menuLabelLocked(entry.key), false).OnClick(func(_ *application.Context) {
			go tc.switchBackgroundMemoryMode(targetMode)
		})
	}

	toolsSub := tc.menu.AddSubmenu(tc.menuLabelLocked("tray.tools.menu"))
	toolsSub.Add(tc.menuLabelLocked("tray.tools.test_ask_popup")).OnClick(func(_ *application.Context) {
		go func() {
			tc.ctrl.TriggerTestPopup("ask")
		}()
	})
	toolsSub.Add(tc.menuLabelLocked("tray.tools.test_notify_popup")).OnClick(func(_ *application.Context) {
		go func() {
			tc.ctrl.TriggerTestPopup("notify")
		}()
	})
	toolsSub.AddSeparator()
	tc.cacheStatIt = toolsSub.Add(tc.menuLabelLocked("tray.tools.cache_initial")).SetEnabled(false)
	toolsSub.Add(tc.menuLabelLocked("tray.tools.clear_cache")).OnClick(func(_ *application.Context) {
		go func() {
			_ = tc.ctrl.ClearCache()
			tc.Update(tc.ctrl.Snapshot())
		}()
	})
	toolsSub.Add(tc.menuLabelLocked("tray.tools.rebuild_main")).OnClick(func(_ *application.Context) {
		if tc.rebuildMain != nil {
			tc.rebuildMain()
		}
	})
	toolsSub.Add(tc.menuLabelLocked("tray.tools.release_memory")).OnClick(func(_ *application.Context) {
		go func() {
			tc.ctrl.RequestReleaseMemory("all")
			tc.Update(tc.ctrl.Snapshot())
		}()
	})
	toolsSub.AddSeparator()
	toolsSub.Add(tc.menuLabelLocked("tray.tools.install_cli")).OnClick(func(_ *application.Context) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			_ = tc.ctrl.InstallCLIToPath(ctx)
		}()
	})

	tc.menu.AddSeparator()

	tc.menu.Add(tc.menuLabelLocked("tray.restart")).OnClick(func(_ *application.Context) {
		if tc.restartApp != nil {
			tc.restartApp()
		}
	})
	tc.menu.Add(tc.menuLabelLocked("tray.quit")).OnClick(func(_ *application.Context) {
		tc.quitApp()
	})
}

func (tc *trayController) currentLocale() string {
	tc.mu.Lock()
	loc := tc.locale
	tc.mu.Unlock()
	return loc
}

func (tc *trayController) t(key string, args ...any) string {
	return desktop.TrayText(tc.currentLocale(), key, args...)
}

func (tc *trayController) tLocked(key string, args ...any) string {
	return desktop.TrayText(tc.locale, key, args...)
}

// menuLabelLocked 返回用于原生菜单项的本地化文案；
// 在 Windows 上自动将 '&' 转义为 '&&'，防止 Win32 菜单把 '&' 误解析为快捷键助记符而吞掉字符。
func (tc *trayController) menuLabelLocked(key string, args ...any) string {
	label := desktop.TrayText(tc.locale, key, args...)
	if runtime.GOOS == "windows" {
		return strings.ReplaceAll(label, "&", "&&")
	}
	return label
}

func (tc *trayController) switchToProfile(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if err := tc.ctrl.SwitchProfile(ctx, name); err != nil {
		tc.openSetup()
		return
	}
	if tc.reloadMain != nil {
		tc.reloadMain()
		return
	}
	tc.openMain()
}

func profileMenuSignature(profiles []desktop.ProfileSummary) string {
	if len(profiles) == 0 {
		return ""
	}
	var b strings.Builder
	for _, p := range profiles {
		b.WriteString(p.Name)
		b.WriteByte('|')
		b.WriteString(p.Label)
		b.WriteByte(';')
	}
	return b.String()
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
			tc.ctrl.SendLocalNotification("askify-update-error", tc.t("notify.update_start_failed.title"), err.Error())
			return
		}
		ver := strings.TrimSpace(st.LatestVersion)
		if ver == "" {
			ver = tc.t("notify.update_latest_fallback")
		}
		tc.ctrl.SendLocalNotification(
			"askify-update-downloading",
			tc.t("notify.update_downloading.title"),
			tc.t("notify.update_downloading.body", ver),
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
		tc.ctrl.SendLocalNotification("askify-update-check-error", tc.t("notify.update_check_failed.title"), msg)
		return
	}
	switch st.Status {
	case desktop.UpdateStatusAvailable:
		ver := strings.TrimSpace(st.LatestVersion)
		if ver == "" {
			ver = tc.t("notify.update_new_fallback")
		}
		body := tc.t("notify.update_available.body", ver)
		if notes := strings.TrimSpace(st.Notes); notes != "" {
			body = tc.t("notify.update_available.body_with_notes", ver, notes)
		}
		tc.ctrl.SendLocalNotification("askify-update-available", tc.t("notify.update_available.title"), body)
	case desktop.UpdateStatusUpToDate:
		ver := strings.TrimSpace(st.CurrentVersion)
		if ver == "" {
			ver = tc.t("notify.update_current_fallback")
		}
		tc.ctrl.SendLocalNotification("askify-update-uptodate", tc.t("notify.update_uptodate.title"), tc.t("notify.update_uptodate.body", ver))
	case desktop.UpdateStatusUnavailable:
		msg := strings.TrimSpace(st.Error)
		if msg == "" {
			msg = tc.t("notify.update_unavailable.default_body")
		}
		tc.ctrl.SendLocalNotification("askify-update-unavailable", tc.t("notify.update_unavailable.title"), msg)
	}
}

func (tc *trayController) switchBackgroundMemoryMode(mode core.DesktopBackgroundMemoryMode) {
	if tc == nil || tc.ctrl == nil {
		return
	}
	target := mode
	_ = tc.ctrl.UpdatePrefs(desktop.PrefsPatch{
		BackgroundMemoryMode: &target,
	})
	tc.Update(tc.ctrl.Snapshot())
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
// 当服务端或用户偏好语言变化时自动按新语言重建整个菜单，保证所有静态/动态项语言 100% 统一。
func (tc *trayController) Update(snap desktop.Snapshot) {
	if tc == nil || tc.tray == nil {
		return
	}
	application.InvokeAsync(func() {
		tc.mu.Lock()
		defer tc.mu.Unlock()

		if runtime.GOOS == "windows" {
			if snapLoc := strings.TrimSpace(snap.Locale); snapLoc != "" {
				tc.locale = desktop.NormalizeLocale(snapLoc)
			}
			modeText, pendingText := tc.formatStatusTextsLocked(snap)
			tc.tray.SetTooltip(tc.tLocked("tray.tooltip", modeText, pendingText))
			return
		}

		rebuildMenu := false
		if snapLoc := strings.TrimSpace(snap.Locale); snapLoc != "" {
			norm := desktop.NormalizeLocale(snapLoc)
			if norm != tc.locale {
				tc.locale = norm
				rebuildMenu = true
			}
		}
		nextSig := profileMenuSignature(snap.Profiles)
		if nextSig != tc.profilesSig {
			tc.profiles = append([]desktop.ProfileSummary(nil), snap.Profiles...)
			tc.profilesSig = nextSig
			rebuildMenu = true
		}
		if snap.AutoStart.Supported != tc.autoStartSupported {
			tc.autoStartSupported = snap.AutoStart.Supported
			rebuildMenu = true
		}
		if rebuildMenu {
			tc.buildMenuLocked()
			tc.tray.SetMenu(tc.menu)
		}
		for _, p := range snap.Profiles {
			if item, ok := tc.profileItems[p.Name]; ok && item != nil {
				item.SetChecked(p.Active)
			}
		}

		modeText, pendingText := tc.formatStatusTextsLocked(snap)

		if runtime.GOOS == "darwin" {
			if snap.PendingCount > 0 {
				tc.tray.SetLabel(fmt.Sprintf("%d", snap.PendingCount))
			} else {
				tc.tray.SetLabel("")
			}
		}
		tc.tray.SetTooltip(tc.tLocked("tray.tooltip", modeText, pendingText))

		tc.statusItem.SetLabel(tc.menuLabelLocked("tray.status.line", modeText, pendingText))
		if tc.claimPopupItem != nil {
			if snap.Mode == core.DesktopModeRemote && snap.State == desktop.StateConnected {
				tc.claimPopupItem.SetEnabled(true)
				tc.claimPopupItem.SetChecked(snap.IsPopupOwner)
				if snap.IsPopupOwner {
					tc.claimPopupItem.SetLabel(tc.menuLabelLocked("tray.claim_popup.owner"))
				} else if snap.PopupRouting != nil && snap.PopupRouting.EffectiveDeviceName != "" {
					tc.claimPopupItem.SetLabel(tc.menuLabelLocked("tray.claim_popup.other", snap.PopupRouting.EffectiveDeviceName))
				} else {
					tc.claimPopupItem.SetLabel(tc.menuLabelLocked("tray.claim_popup"))
				}
			} else {
				tc.claimPopupItem.SetEnabled(false)
				tc.claimPopupItem.SetChecked(true)
				tc.claimPopupItem.SetLabel(tc.menuLabelLocked("tray.claim_popup.local"))
			}
		}
		if tc.dndStatusItem != nil && tc.dndOffItem != nil {
			if snap.DNDActive {
				if snap.DNDUntil != "" {
					if t, err := time.Parse(time.RFC3339, snap.DNDUntil); err == nil {
						tc.dndStatusItem.SetLabel(tc.menuLabelLocked("tray.dnd.status_until", t.Local().Format("15:04")))
					} else {
						tc.dndStatusItem.SetLabel(tc.menuLabelLocked("tray.dnd.status_active"))
					}
				} else {
					tc.dndStatusItem.SetLabel(tc.menuLabelLocked("tray.dnd.status_indefinite"))
				}
				tc.dndOffItem.SetEnabled(true)
			} else {
				tc.dndStatusItem.SetLabel(tc.menuLabelLocked("tray.dnd.status_normal"))
				tc.dndOffItem.SetEnabled(false)
			}
		}
		if snap.PendingCount > 0 {
			tc.openItem.SetLabel(tc.menuLabelLocked("tray.open_workbench.pending", snap.PendingCount))
			if tc.openPopupItem != nil {
				tc.openPopupItem.SetLabel(tc.menuLabelLocked("tray.open_popup.pending", snap.PendingCount))
				tc.openPopupItem.SetEnabled(snap.State == desktop.StateConnected)
			}
		} else {
			tc.openItem.SetLabel(tc.menuLabelLocked("tray.open_workbench"))
			if tc.openPopupItem != nil {
				tc.openPopupItem.SetLabel(tc.menuLabelLocked("tray.open_popup.empty"))
				tc.openPopupItem.SetEnabled(false)
			}
		}
		tc.remoteItem.SetChecked(snap.Mode == core.DesktopModeRemote && snap.State == desktop.StateConnected)
		tc.localItem.SetChecked(snap.Mode == core.DesktopModeLocal && snap.State == desktop.StateConnected)
		for mode, item := range tc.memoryModeItems {
			if item != nil {
				item.SetChecked(snap.BackgroundMemoryMode == mode)
			}
		}

		cacheUsed := formatCompactBytes(snap.Cache.TotalBytes)
		cacheMax := formatCompactBytes(snap.Cache.MaxBytes)
		tc.cacheStatIt.SetLabel(tc.menuLabelLocked("tray.tools.cache_stats", cacheUsed, cacheMax, snap.Cache.EntryCount))
		if tc.autoStartItem != nil {
			tc.autoStartItem.SetChecked(snap.AutoStart.Enabled)
		}
		if tc.updateItem != nil {
			switch snap.Update.Status {
			case desktop.UpdateStatusAvailable:
				if ver := strings.TrimSpace(snap.Update.LatestVersion); ver != "" {
					tc.updateItem.SetLabel(tc.menuLabelLocked("tray.update.available_version", ver))
				} else {
					tc.updateItem.SetLabel(tc.menuLabelLocked("tray.update.available"))
				}
				tc.updateItem.SetEnabled(true)
			case desktop.UpdateStatusDownloading:
				tc.updateItem.SetLabel(tc.menuLabelLocked("tray.update.downloading", snap.Update.Progress))
				tc.updateItem.SetEnabled(false)
			case desktop.UpdateStatusApplying:
				tc.updateItem.SetLabel(tc.menuLabelLocked("tray.update.applying"))
				tc.updateItem.SetEnabled(false)
			case desktop.UpdateStatusChecking:
				tc.updateItem.SetLabel(tc.menuLabelLocked("tray.update.checking"))
				tc.updateItem.SetEnabled(false)
			case desktop.UpdateStatusUpToDate:
				tc.updateItem.SetLabel(tc.menuLabelLocked("tray.update.uptodate"))
				tc.updateItem.SetEnabled(true)
			case desktop.UpdateStatusError:
				tc.updateItem.SetLabel(tc.menuLabelLocked("tray.update.error"))
				tc.updateItem.SetEnabled(true)
			default:
				tc.updateItem.SetLabel(tc.menuLabelLocked("tray.update.check"))
				tc.updateItem.SetEnabled(true)
			}
		}
		tc.menu.Update()
	})
}

func (tc *trayController) formatStatusTextsLocked(snap desktop.Snapshot) (string, string) {
	modeText := tc.tLocked("tray.mode_state.disconnected")
	switch snap.State {
	case desktop.StateConnected:
		if snap.Mode == core.DesktopModeLocal {
			if snap.LocalKind == desktop.LocalKindAttached {
				modeText = tc.tLocked("tray.mode_state.local_attached")
			} else {
				modeText = tc.tLocked("tray.mode_state.local_embedded")
			}
		} else {
			modeText = tc.tLocked("tray.mode_state.remote_connected")
		}
	case desktop.StateSetup:
		modeText = tc.tLocked("tray.mode_state.setup")
	case desktop.StateError:
		modeText = tc.tLocked("tray.mode_state.error")
	}

	pendingText := tc.tLocked("tray.pending.clear")
	if snap.PendingCount > 0 {
		pendingText = tc.tLocked("tray.pending.count", snap.PendingCount)
	}
	if snap.DNDActive {
		modeText = tc.tLocked("tray.mode_state.with_dnd", modeText)
	}
	return modeText, pendingText
}

// buildNativeMenuSpecs 按最新运行时快照实时生成原生托盘右键菜单树（供 Windows TrackPopupMenuEx 消费）。
func (tc *trayController) buildNativeMenuSpecs(snap desktop.Snapshot) []trayMenuSpec {
	tc.mu.Lock()
	defer tc.mu.Unlock()

	if snapLoc := strings.TrimSpace(snap.Locale); snapLoc != "" {
		tc.locale = desktop.NormalizeLocale(snapLoc)
	}

	modeText, pendingText := tc.formatStatusTextsLocked(snap)

	openLabel := tc.menuLabelLocked("tray.open_workbench")
	openPopupLabel := tc.menuLabelLocked("tray.open_popup.empty")
	openPopupEnabled := false
	if snap.PendingCount > 0 {
		openLabel = tc.menuLabelLocked("tray.open_workbench.pending", snap.PendingCount)
		openPopupLabel = tc.menuLabelLocked("tray.open_popup.pending", snap.PendingCount)
		openPopupEnabled = snap.State == desktop.StateConnected
	}

	claimLabel := tc.menuLabelLocked("tray.claim_popup.local")
	claimEnabled := false
	claimChecked := true
	if snap.Mode == core.DesktopModeRemote && snap.State == desktop.StateConnected {
		claimEnabled = true
		claimChecked = snap.IsPopupOwner
		if snap.IsPopupOwner {
			claimLabel = tc.menuLabelLocked("tray.claim_popup.owner")
		} else if snap.PopupRouting != nil && snap.PopupRouting.EffectiveDeviceName != "" {
			claimLabel = tc.menuLabelLocked("tray.claim_popup.other", snap.PopupRouting.EffectiveDeviceName)
		} else {
			claimLabel = tc.menuLabelLocked("tray.claim_popup")
		}
	}

	dndStatusLabel := tc.menuLabelLocked("tray.dnd.status_normal")
	if snap.DNDActive {
		if snap.DNDUntil != "" {
			if t, err := time.Parse(time.RFC3339, snap.DNDUntil); err == nil {
				dndStatusLabel = tc.menuLabelLocked("tray.dnd.status_until", t.Local().Format("15:04"))
			} else {
				dndStatusLabel = tc.menuLabelLocked("tray.dnd.status_active")
			}
		} else {
			dndStatusLabel = tc.menuLabelLocked("tray.dnd.status_indefinite")
		}
	}

	updateLabel := tc.menuLabelLocked("tray.update.check")
	updateEnabled := true
	switch snap.Update.Status {
	case desktop.UpdateStatusAvailable:
		if ver := strings.TrimSpace(snap.Update.LatestVersion); ver != "" {
			updateLabel = tc.menuLabelLocked("tray.update.available_version", ver)
		} else {
			updateLabel = tc.menuLabelLocked("tray.update.available")
		}
	case desktop.UpdateStatusDownloading:
		updateLabel = tc.menuLabelLocked("tray.update.downloading", snap.Update.Progress)
		updateEnabled = false
	case desktop.UpdateStatusApplying:
		updateLabel = tc.menuLabelLocked("tray.update.applying")
		updateEnabled = false
	case desktop.UpdateStatusChecking:
		updateLabel = tc.menuLabelLocked("tray.update.checking")
		updateEnabled = false
	case desktop.UpdateStatusUpToDate:
		updateLabel = tc.menuLabelLocked("tray.update.uptodate")
	case desktop.UpdateStatusError:
		updateLabel = tc.menuLabelLocked("tray.update.error")
	}

	specs := []trayMenuSpec{
		{
			label:    tc.menuLabelLocked("tray.status.line", modeText, pendingText),
			disabled: true,
		},
		{
			label:   openLabel,
			onClick: func() { tc.openMain() },
		},
		{
			label:    openPopupLabel,
			disabled: !openPopupEnabled,
			onClick: func() {
				ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
				defer cancel()
				_, ok, err := tc.ctrl.OpenNextPendingPopup(ctx)
				if err != nil {
					tc.ctrl.SendLocalNotification("askify-popup-open-err", tc.t("notify.popup_open_failed.title"), err.Error())
					return
				}
				if !ok {
					tc.ctrl.SendLocalNotification("askify-popup-empty", tc.t("notify.popup_empty.title"), tc.t("notify.popup_empty.body"))
				}
			},
		},
		{
			label: tc.menuLabelLocked("tray.open_in_browser"),
			onClick: func() {
				if gw := tc.ctrl.GatewayURL(); gw != "" {
					_ = tc.app.Browser.OpenURL(gw + "/")
				}
			},
		},
		{
			label:   tc.menuLabelLocked("tray.open_settings"),
			onClick: func() { tc.openSetup() },
		},
		{
			label:    claimLabel,
			disabled: !claimEnabled,
			checked:  claimChecked,
			onClick: func() {
				ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
				defer cancel()
				_, _ = tc.ctrl.ClaimPopupOwnership(ctx)
				tc.Update(tc.ctrl.Snapshot())
			},
		},
		{
			label: tc.menuLabelLocked("tray.dnd.menu"),
			children: []trayMenuSpec{
				{label: dndStatusLabel, disabled: true},
				{separator: true},
				{label: tc.menuLabelLocked("tray.dnd.enable_indefinite"), onClick: func() { _ = tc.ctrl.SetDND(true, 0) }},
				{label: tc.menuLabelLocked("tray.dnd.enable_1h"), onClick: func() { _ = tc.ctrl.SetDND(true, time.Hour) }},
				{label: tc.menuLabelLocked("tray.dnd.enable_2h"), onClick: func() { _ = tc.ctrl.SetDND(true, 2*time.Hour) }},
				{separator: true},
				{label: tc.menuLabelLocked("tray.dnd.disable"), disabled: !snap.DNDActive, onClick: func() { _ = tc.ctrl.SetDND(false, 0) }},
			},
		},
	}

	if snap.AutoStart.Supported {
		specs = append(specs, trayMenuSpec{
			label:   tc.menuLabelLocked("tray.autostart"),
			checked: snap.AutoStart.Enabled,
			onClick: func() {
				cur := tc.ctrl.Snapshot().AutoStart.Enabled
				if _, err := tc.ctrl.SetAutoStart(!cur); err != nil {
					tc.ctrl.SendLocalNotification("askify-autostart-err", tc.t("notify.autostart_failed.title"), err.Error())
				}
				tc.Update(tc.ctrl.Snapshot())
			},
		})
	}

	specs = append(specs,
		trayMenuSpec{
			label:    updateLabel,
			disabled: !updateEnabled,
			onClick:  func() { tc.handleUpdateClick() },
		},
		trayMenuSpec{separator: true},
	)

	if len(snap.Profiles) > 0 {
		profChildren := make([]trayMenuSpec, 0, len(snap.Profiles)+2)
		for _, p := range snap.Profiles {
			prof := p
			label := prof.Name
			if prof.Label != "" && !strings.EqualFold(prof.Label, prof.Name) {
				label = fmt.Sprintf("%s (%s)", prof.Label, prof.Name)
			}
			if runtime.GOOS == "windows" {
				label = strings.ReplaceAll(label, "&", "&&")
			}
			profChildren = append(profChildren, trayMenuSpec{
				label:   label,
				checked: prof.Active,
				onClick: func() { tc.switchToProfile(prof.Name) },
			})
		}
		profChildren = append(profChildren,
			trayMenuSpec{separator: true},
			trayMenuSpec{label: tc.menuLabelLocked("tray.profiles.manage"), onClick: func() { tc.openSetup() }},
		)
		specs = append(specs, trayMenuSpec{
			label:    tc.menuLabelLocked("tray.profiles.menu"),
			children: profChildren,
		})
	}

	cacheUsed := formatCompactBytes(snap.Cache.TotalBytes)
	cacheMax := formatCompactBytes(snap.Cache.MaxBytes)
	specs = append(specs,
		trayMenuSpec{
			label: tc.menuLabelLocked("tray.mode.menu"),
			children: []trayMenuSpec{
				{
					label:   tc.menuLabelLocked("tray.mode.remote"),
					checked: snap.Mode == core.DesktopModeRemote && snap.State == desktop.StateConnected,
					onClick: func() { tc.switchToRemote() },
				},
				{
					label:   tc.menuLabelLocked("tray.mode.local"),
					checked: snap.Mode == core.DesktopModeLocal && snap.State == desktop.StateConnected,
					onClick: func() { tc.switchToLocal() },
				},
			},
		},
		trayMenuSpec{
			label: tc.menuLabelLocked("tray.memory.menu"),
			children: []trayMenuSpec{
				{
					label:   tc.menuLabelLocked("tray.memory.keep"),
					checked: snap.BackgroundMemoryMode == core.BackgroundMemoryKeep,
					onClick: func() { tc.switchBackgroundMemoryMode(core.BackgroundMemoryKeep) },
				},
				{
					label:   tc.menuLabelLocked("tray.memory.idle"),
					checked: snap.BackgroundMemoryMode == core.BackgroundMemoryIdle,
					onClick: func() { tc.switchBackgroundMemoryMode(core.BackgroundMemoryIdle) },
				},
				{
					label:   tc.menuLabelLocked("tray.memory.aggressive"),
					checked: snap.BackgroundMemoryMode == core.BackgroundMemoryAggressive,
					onClick: func() { tc.switchBackgroundMemoryMode(core.BackgroundMemoryAggressive) },
				},
				{
					label:   tc.menuLabelLocked("tray.memory.browser_only"),
					checked: snap.BackgroundMemoryMode == core.BackgroundMemoryBrowserOnly,
					onClick: func() { tc.switchBackgroundMemoryMode(core.BackgroundMemoryBrowserOnly) },
				},
			},
		},
		trayMenuSpec{
			label: tc.menuLabelLocked("tray.tools.menu"),
			children: []trayMenuSpec{
				{label: tc.menuLabelLocked("tray.tools.test_ask_popup"), onClick: func() { tc.ctrl.TriggerTestPopup("ask") }},
				{label: tc.menuLabelLocked("tray.tools.test_notify_popup"), onClick: func() { tc.ctrl.TriggerTestPopup("notify") }},
				{separator: true},
				{label: tc.menuLabelLocked("tray.tools.cache_stats", cacheUsed, cacheMax, snap.Cache.EntryCount), disabled: true},
				{
					label: tc.menuLabelLocked("tray.tools.clear_cache"),
					onClick: func() {
						_ = tc.ctrl.ClearCache()
						tc.Update(tc.ctrl.Snapshot())
					},
				},
				{
					label: tc.menuLabelLocked("tray.tools.rebuild_main"),
					onClick: func() {
						if tc.rebuildMain != nil {
							tc.rebuildMain()
						}
					},
				},
				{
					label: tc.menuLabelLocked("tray.tools.release_memory"),
					onClick: func() {
						tc.ctrl.RequestReleaseMemory("all")
						tc.Update(tc.ctrl.Snapshot())
					},
				},
				{separator: true},
				{
					label: tc.menuLabelLocked("tray.tools.install_cli"),
					onClick: func() {
						ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
						defer cancel()
						_ = tc.ctrl.InstallCLIToPath(ctx)
					},
				},
			},
		},
		trayMenuSpec{separator: true},
		trayMenuSpec{
			label: tc.menuLabelLocked("tray.restart"),
			onClick: func() {
				if tc.restartApp != nil {
					tc.restartApp()
				}
			},
		},
		trayMenuSpec{
			label:   tc.menuLabelLocked("tray.quit"),
			onClick: func() { tc.quitApp() },
		},
	)

	return specs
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
