package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mudssky/agent-bench/internal/desktop"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

var version = "0.2.0-dev"

func main() {
	var (
		configFlag    string
		dataDirFlag   string
		modeFlag      string
		serverFlag    string
		tokenFlag     string
		minimizedFlag bool
		waitPIDFlag   int
	)
	flag.StringVar(&configFlag, "config", "", "配置文件路径（默认 ~/.config/agent-bench/config.json）")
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

	if strings.TrimSpace(modeFlag) != "" {
		_ = os.Setenv("ABENCH_DESKTOP_MODE", strings.TrimSpace(modeFlag))
	}
	if strings.TrimSpace(serverFlag) != "" {
		_ = os.Setenv("ABENCH_SERVER", strings.TrimSpace(serverFlag))
	}
	if strings.TrimSpace(tokenFlag) != "" {
		_ = os.Setenv("ABENCH_TOKEN", strings.TrimSpace(tokenFlag))
	}

	var (
		trayCtrl   atomic.Pointer[trayController]
		popupCtrl  atomic.Pointer[popupController]
		mainWinPtr atomic.Pointer[application.WebviewWindow]
		appPtr     atomic.Pointer[application.App]
		quitting   atomic.Bool
	)

	showMainWindow := func(targetURL string) {
		application.InvokeAsync(func() {
			win := mainWinPtr.Load()
			if win == nil {
				return
			}
			if targetURL != "" {
				win.SetURL(targetURL)
			}
			win.UnMinimise()
			win.Show()
			win.Focus()
		})
	}

	notifier := notifications.New()

	var ctrl *desktop.Controller
	ctrl = desktop.NewController(desktop.Options{
		ConfigPath: configFlag,
		DataDir:    dataDirFlag,
		Version:    version,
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
				showMainWindow("")
				return
			}
			gw := ctrl.GatewayURL()
			if gw == "" {
				showMainWindow("")
				return
			}
			if strings.TrimSpace(itemID) != "" {
				showMainWindow(fmt.Sprintf("%s/?item=%s", gw, url.QueryEscape(strings.TrimSpace(itemID))))
				return
			}
			snap := ctrl.Snapshot()
			if snap.State == desktop.StateConnected {
				showMainWindow(gw + "/")
				return
			}
			showMainWindow(ctrl.SetupURL())
		},
		OnDismissPopup: func() {
			if pc := popupCtrl.Load(); pc != nil {
				pc.Hide()
			}
		},
		OnPopupReady: func(id string) {
			if pc := popupCtrl.Load(); pc != nil {
				pc.Reveal(id)
			}
		},
		OnDragPopup: func() {
			if pc := popupCtrl.Load(); pc != nil {
				pc.StartDrag()
			}
		},
		OnRequestRestart: func() {
			quitting.Store(true)
			if a := appPtr.Load(); a != nil {
				a.Quit()
			}
		},
	})

	startCtx, startCancel := context.WithTimeout(context.Background(), 15*time.Second)
	if err := ctrl.Start(startCtx); err != nil {
		startCancel()
		log.Fatalf("start agent-bench desktop runtime: %v", err)
	}
	startCancel()

	var app *application.App
	app = application.New(application.Options{
		Name:        "agent-bench",
		Description: "Local AI review, visual comparison & decision workbench",
		Icon:        appIconPNG,
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Windows: application.WindowsOptions{
			AdditionalBrowserArgs: []string{"--autoplay-policy=no-user-gesture-required"},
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
			UniqueID: "io.github.mudssky.agent-bench",
			OnSecondInstanceLaunch: func(_ application.SecondInstanceData) {
				showMainWindow("")
			},
		},
		OnShutdown: func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = ctrl.Shutdown(ctx)
		},
	})
	appPtr.Store(app)

	mainWin := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      "main",
		Title:     "agent-bench",
		Width:     1320,
		Height:    860,
		MinWidth:  420,
		MinHeight: 540,
		Hidden:    minimizedFlag,
		URL:       ctrl.InitialURL(),
	})
	mainWinPtr.Store(mainWin)

	// 开启 close_to_tray 时，点击关闭按钮仅隐藏窗口驻留后台托盘，避免漏掉 Agent 阻塞提问。
	mainWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !quitting.Load() && ctrl.CloseToTray() {
			mainWin.Hide()
			e.Cancel()
		}
	})

	// macOS 点击 Dock 图标时立即恢复隐藏的主窗口。
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(_ *application.ApplicationEvent) {
		showMainWindow("")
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
		if itemID == "" && strings.HasPrefix(strings.TrimSpace(result.Response.ID), "ab-") {
			itemID = strings.TrimSpace(result.Response.ID)
		}
		gw := ctrl.GatewayURL()
		if gw == "" {
			showMainWindow("")
			return
		}
		if itemID != "" {
			showMainWindow(fmt.Sprintf("%s/?item=%s", gw, url.QueryEscape(itemID)))
			return
		}
		showMainWindow(gw + "/")
	})

	openMain := func() {
		snap := ctrl.Snapshot()
		if snap.State == desktop.StateConnected {
			showMainWindow(ctrl.GatewayURL() + "/")
			return
		}
		showMainWindow(ctrl.SetupURL())
	}
	openSetup := func() {
		snap := ctrl.Snapshot()
		if snap.State == desktop.StateConnected {
			showMainWindow(ctrl.GatewayURL() + "/?tab=settings")
			return
		}
		showMainWindow(ctrl.SetupURL())
	}
	quitApp := func() {
		quitting.Store(true)
		app.Quit()
	}

	pc := newPopupController(app, ctrl, &mainWinPtr, &quitting)
	popupCtrl.Store(pc)

	tc := newTrayController(app, ctrl, openMain, openSetup, quitApp)
	trayCtrl.Store(tc)

	if err := app.Run(); err != nil {
		log.Fatalf("agent-bench desktop run failed: %v", err)
	}
}
