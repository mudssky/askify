package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/desktop"
)

var version = "0.7.16-dev"

const defaultDesktopGoMemoryLimitBytes = 96 * 1024 * 1024

func main() {
	if strings.TrimSpace(os.Getenv("GOMEMLIMIT")) == "" {
		debug.SetMemoryLimit(defaultDesktopGoMemoryLimitBytes)
	}
	var (
		configFlag    string
		dataDirFlag   string
		modeFlag      string
		serverFlag    string
		tokenFlag     string
		minimizedFlag bool
		waitPIDFlag   int
	)
	flag.StringVar(&configFlag, "config", "", "配置文件路径（默认 ~/.config/askify/config.json）")
	flag.StringVar(&dataDirFlag, "data-dir", "", "本机模式数据目录（默认 XDG / LocalAppData）")
	flag.StringVar(&modeFlag, "mode", "", "覆盖连接模式（auto|remote|local）")
	flag.StringVar(&serverFlag, "server", "", "覆盖远端服务地址")
	flag.StringVar(&tokenFlag, "token", "", "覆盖远端访问 Token")
	flag.BoolVar(&minimizedFlag, "minimized", false, "启动后直接最小化驻留托盘")
	flag.IntVar(&waitPIDFlag, "wait-pid", 0, "内部参数：自更新重启时等待上一代进程退出")
	flag.Parse()

	if waitPIDFlag > 0 {
		desktop.WaitForPIDExit(waitPIDFlag, 6*time.Second)
	}
	desktop.CleanupOldExecutable()

	var (
		trayCtrl    atomic.Pointer[trayController]
		popupCtrl   atomic.Pointer[popupController]
		mainWinCtrl atomic.Pointer[mainWindowController]
		mainWinPtr  atomic.Pointer[application.WebviewWindow]
		appPtr      atomic.Pointer[application.App]
		quitting    atomic.Bool
	)

	var ctrl *desktop.Controller

	openBrowserURL := func(rawURL string) bool {
		a := appPtr.Load()
		if a == nil {
			return false
		}
		u := strings.TrimSpace(rawURL)
		if u == "" && ctrl != nil {
			snap := ctrl.Snapshot()
			if snap.State == desktop.StateConnected {
				u = ctrl.GatewayURL() + "/"
			} else {
				u = ctrl.SetupURL()
			}
		}
		if u == "" {
			return false
		}
		return a.Browser.OpenURL(u) == nil
	}

	showMainWindow := func(targetURL string, softEvent *desktop.DesktopClientEvent) {
		if ctrl != nil && ctrl.BackgroundMemoryMode() == core.BackgroundMemoryBrowserOnly {
			if openBrowserURL(targetURL) {
				return
			}
		}
		if mc := mainWinCtrl.Load(); mc != nil {
			mc.Show(targetURL, softEvent)
		}
	}

	notifier := notifications.New()

	ctrl = desktop.NewController(desktop.Options{
		ConfigPath:        configFlag,
		DataDir:           dataDirFlag,
		Version:           version,
		ModeOverride:      modeFlag,
		ServerOverride:    serverFlag,
		TokenOverride:     tokenFlag,
		WinNotifyProvider: newPlatformWinNotifyProvider(),
		OnStateChange: func(snap desktop.Snapshot) {
			if tc := trayCtrl.Load(); tc != nil {
				tc.Update(snap)
			}
		},
		OnPendingCount: func(_ int) {
			if tc := trayCtrl.Load(); tc != nil && ctrl != nil {
				tc.Update(ctrl.Snapshot())
			}
		},
		OnNotify: func(ev desktop.NotificationEvent) {
			notifID := strings.TrimSpace(ev.ID)
			if notifID == "" {
				notifID = strings.TrimSpace(ev.ItemID)
			}
			data := map[string]any{}
			if strings.TrimSpace(ev.ItemID) != "" {
				data["item_id"] = strings.TrimSpace(ev.ItemID)
			}
			if err := notifier.SendNotification(notifications.NotificationOptions{
				ID:       notifID,
				Title:    ev.Title,
				Subtitle: ev.Project,
				Body:     ev.Body,
				Data:     data,
			}); err != nil {
				log.Printf("send os notification failed: %v", err)
			}
		},
		OnPopup: func(ev desktop.PopupEvent) {
			if pc := popupCtrl.Load(); pc != nil {
				pc.Show(ev)
			}
		},
		OnOpenMain: func(itemID string) {
			if pc := popupCtrl.Load(); pc != nil {
				pc.Hide()
			}
			if ctrl == nil {
				showMainWindow("", nil)
				return
			}
			gw := ctrl.GatewayURL()
			if gw == "" {
				showMainWindow("", nil)
				return
			}
			trimmedID := strings.TrimSpace(itemID)
			motionStyle := ctrl.WindowMotionStyle()
			if trimmedID != "" {
				wantMax := ctrl.LargeWindowTarget() == core.LargeWindowDesktopMax
				ev := &desktop.DesktopClientEvent{
					Type:        "desktop.focus_item",
					ItemID:      trimmedID,
					MotionStyle: motionStyle,
					Platform:    runtime.GOOS,
				}
				if wantMax {
					maxTrue := true
					ev.Maximised = &maxTrue
				}
				showMainWindow(
					fmt.Sprintf(
						"%s/?item=%s&motion=%s&os=%s",
						gw,
						url.QueryEscape(trimmedID),
						url.QueryEscape(string(motionStyle)),
						url.QueryEscape(runtime.GOOS),
					),
					ev,
				)
				return
			}
			snap := ctrl.Snapshot()
			if snap.State == desktop.StateConnected {
				showMainWindow(gw+"/", &desktop.DesktopClientEvent{
					Type:        "desktop.navigate_tab",
					Tab:         "workbench",
					MotionStyle: motionStyle,
					Platform:    runtime.GOOS,
				})
				return
			}
			showMainWindow(ctrl.SetupURL(), nil)
		},
		OnDismissPopup: func() {
			if pc := popupCtrl.Load(); pc != nil {
				pc.Hide()
			}
		},
		OnPopupReady: func(id string, width, height int) {
			if pc := popupCtrl.Load(); pc != nil {
				pc.Reveal(id, width, height)
			}
		},
		OnMainReady: func() {
			if mc := mainWinCtrl.Load(); mc != nil {
				mc.Reveal()
			}
		},
		OnDragPopup: func() {
			if pc := popupCtrl.Load(); pc != nil {
				pc.StartDrag()
			}
		},
		OnReleaseMemory: func(target string) {
			switch target {
			case "main":
				if mc := mainWinCtrl.Load(); mc != nil {
					mc.ReleaseIfHidden()
				}
			case "popup":
				if pc := popupCtrl.Load(); pc != nil {
					pc.ReleaseIfHidden()
				}
			default:
				if mc := mainWinCtrl.Load(); mc != nil {
					mc.ReleaseIfHidden()
				}
				if pc := popupCtrl.Load(); pc != nil {
					pc.ReleaseIfHidden()
				}
			}
		},
		OnMemoryPolicyChanged: func() {
			if mc := mainWinCtrl.Load(); mc != nil {
				mc.OnPolicyChanged()
			}
			if pc := popupCtrl.Load(); pc != nil {
				pc.OnPolicyChanged()
			}
		},
		OnRequestRestart: func() {
			quitting.Store(true)
			if a := appPtr.Load(); a != nil {
				a.Quit()
			}
		},
		OnOpenURL: func(rawURL string) error {
			if a := appPtr.Load(); a != nil {
				return a.Browser.OpenURL(rawURL)
			}
			return fmt.Errorf("desktop application is not ready")
		},
		OnMainWindowAction: func(action string) error {
			if mc := mainWinCtrl.Load(); mc != nil {
				return mc.HandleWindowAction(action)
			}
			return nil
		},
	})

	ctrl.SetScreenLockChecker(isOSScreenLocked)

	startCtx, startCancel := context.WithTimeout(context.Background(), 15*time.Second)
	if err := ctrl.Start(startCtx); err != nil {
		startCancel()
		log.Fatalf("start askify desktop runtime: %v", err)
	}
	startCancel()

	locale := desktop.DetectSystemLocale()

	var app *application.App
	app = application.New(application.Options{
		Name:        core.AppDisplayName,
		Description: desktop.TrayText(locale, "app.description"),
		Icon:        appIconPNG,
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
			AdditionalBrowserArgs: []string{
				"--autoplay-policy=no-user-gesture-required",
				"--disable-background-networking",
				"--disable-component-update",
				"--disable-sync",
				"--disable-extensions",
				"--renderer-process-limit=1",
			},
		},
		Assets: application.AssetOptions{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, ctrl.InitialURL(), http.StatusFound)
			}),
			DisableLogging: true,
		},
		Services: []application.Service{
			application.NewService(notifier),
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: core.AppBundleID,
			OnSecondInstanceLaunch: func(_ application.SecondInstanceData) {
				showMainWindow("", nil)
			},
		},
		OnShutdown: func() {
			if tc := trayCtrl.Load(); tc != nil {
				tc.Stop()
			}
			if mc := mainWinCtrl.Load(); mc != nil {
				mc.Stop()
			}
			if pc := popupCtrl.Load(); pc != nil {
				pc.Stop()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = ctrl.Shutdown(ctx)
		},
	})
	appPtr.Store(app)

	mc := newMainWindowController(app, ctrl, &mainWinPtr, &quitting)
	mainWinCtrl.Store(mc)
	mc.InitStartup(minimizedFlag)

	// macOS 点击 Dock 图标时立即恢复隐藏或已释放的主窗口。
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(_ *application.ApplicationEvent) {
		showMainWindow("", nil)
	})

	// Windows 系统从休眠/挂起唤醒时自动释放失效的后台 WebView2 或重建已掉线的可见窗口，防止次日恢复黑屏。
	app.Event.OnApplicationEvent(events.Common.SystemDidWake, func(_ *application.ApplicationEvent) {
		mc.OnSystemWake()
	})
	app.Event.OnApplicationEvent(events.Windows.APMResumeSuspend, func(_ *application.ApplicationEvent) {
		mc.OnSystemWake()
	})
	app.Event.OnApplicationEvent(events.Windows.APMResumeAutomatic, func(_ *application.ApplicationEvent) {
		mc.OnSystemWake()
	})

	// 应用启动后主动检查并申请系统通知权限（macOS UserNotifications 必需）。
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(_ *application.ApplicationEvent) {
		go func() {
			if ok, err := notifier.CheckNotificationAuthorization(); err == nil && !ok {
				_, _ = notifier.RequestNotificationAuthorization()
			}
		}()
	})

	// 点击原生系统通知后，聚焦主窗并精准跳转到对应待审条目 /?item=<id>（单向通知则打开工作台首页）。
	notifier.OnNotificationResponse(func(result notifications.NotificationResult) {
		if result.Error != nil {
			return
		}
		itemID := ""
		if result.Response.UserInfo != nil {
			if raw, ok := result.Response.UserInfo["item_id"].(string); ok && strings.TrimSpace(raw) != "" {
				itemID = strings.TrimSpace(raw)
			}
		}
		if itemID == "" && strings.HasPrefix(strings.TrimSpace(result.Response.ID), core.ItemIDPrefix+"-") {
			itemID = strings.TrimSpace(result.Response.ID)
		}
		gw := ctrl.GatewayURL()
		if gw == "" {
			showMainWindow("", nil)
			return
		}
		if itemID != "" {
			showMainWindow(
				fmt.Sprintf("%s/?item=%s", gw, url.QueryEscape(itemID)),
				&desktop.DesktopClientEvent{
					Type:   "desktop.focus_item",
					ItemID: itemID,
				},
			)
			return
		}
		showMainWindow(gw+"/", &desktop.DesktopClientEvent{
			Type: "desktop.navigate_tab",
			Tab:  "workbench",
		})
	})

	openMain := func() {
		snap := ctrl.Snapshot()
		target := ctrl.SetupURL()
		if snap.State == desktop.StateConnected {
			target = ctrl.GatewayURL() + "/"
		}
		if ctrl.BackgroundMemoryMode() == core.BackgroundMemoryBrowserOnly {
			if openBrowserURL(target) {
				return
			}
		}
		mc.FocusOrOpen(target)
	}
	reloadMain := func() {
		snap := ctrl.Snapshot()
		if snap.State == desktop.StateConnected {
			showMainWindow(ctrl.GatewayURL()+"/", nil)
			return
		}
		showMainWindow(ctrl.SetupURL(), nil)
	}
	openSetup := func() {
		snap := ctrl.Snapshot()
		if snap.State == desktop.StateConnected {
			showMainWindow(ctrl.GatewayURL()+"/?tab=settings", &desktop.DesktopClientEvent{
				Type: "desktop.navigate_tab",
				Tab:  "settings",
			})
			return
		}
		if ctrl.BackgroundMemoryMode() == core.BackgroundMemoryBrowserOnly {
			if openBrowserURL(ctrl.SetupURL()) {
				return
			}
		}
		mc.FocusOrOpen(ctrl.SetupURL())
	}
	rebuildMain := func() {
		snap := ctrl.Snapshot()
		if snap.State == desktop.StateConnected {
			mc.Rebuild(ctrl.GatewayURL() + "/")
			return
		}
		mc.Rebuild(ctrl.SetupURL())
	}
	restartApp := func() {
		go func() {
			if err := ctrl.RestartSelf(); err != nil {
				log.Printf("restart askify failed: %v", err)
				ctrl.SendLocalNotification(
					"askify-restart-error",
					desktop.TrayText(desktop.DetectSystemLocale(), "notify.restart_failed.title"),
					err.Error(),
				)
			}
		}()
	}
	quitApp := func() {
		quitting.Store(true)
		app.Quit()
	}

	uiLocale := ctrl.Locale()

	pc := newPopupController(app, ctrl, &mainWinPtr, &quitting)
	popupCtrl.Store(pc)

	tc := newTrayController(app, ctrl, openMain, reloadMain, openSetup, rebuildMain, restartApp, quitApp, uiLocale)
	trayCtrl.Store(tc)

	if runtime.GOOS == "darwin" {
		installMacApplicationMenu(app, openMain, reloadMain, openSetup, rebuildMain, uiLocale)
	}

	if err := app.Run(); err != nil {
		log.Fatalf("askify desktop run failed: %v", err)
	}
}

// installMacApplicationMenu 为 macOS 补齐标准系统菜单栏（应用 / 编辑 / 视图 / 窗口），
// 保障 Cmd+C/V/A、Cmd+R 与设置入口符合原生直觉；Windows 端保持 40px 融合顶栏不叠加 Win32 菜单栏。
func installMacApplicationMenu(
	app *application.App,
	openMain func(),
	reloadMain func(),
	openSetup func(),
	rebuildMain func(),
	locale string,
) {
	menu := app.NewMenu()
	menu.AddRole(application.AppMenu)
	menu.AddRole(application.EditMenu)

	viewMenu := menu.AddSubmenu(desktop.TrayText(locale, "menu.view"))
	viewMenu.Add(desktop.TrayText(locale, "tray.open_workbench")).OnClick(func(_ *application.Context) { openMain() })
	viewMenu.Add(desktop.TrayText(locale, "menu.routing_and_settings")).SetAccelerator("CmdOrCtrl+,").OnClick(func(_ *application.Context) { openSetup() })
	viewMenu.AddSeparator()
	viewMenu.Add(desktop.TrayText(locale, "menu.reload_page")).SetAccelerator("CmdOrCtrl+R").OnClick(func(_ *application.Context) { reloadMain() })
	viewMenu.Add(desktop.TrayText(locale, "menu.rebuild_window")).OnClick(func(_ *application.Context) { rebuildMain() })
	viewMenu.AddSeparator()
	viewMenu.AddRole(application.ResetZoom)
	viewMenu.AddRole(application.ZoomIn)
	viewMenu.AddRole(application.ZoomOut)
	viewMenu.AddRole(application.ToggleFullscreen)

	menu.AddRole(application.WindowMenu)
	app.Menu.Set(menu)
}
