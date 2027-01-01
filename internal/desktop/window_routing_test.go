package desktop

import (
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mudssky/askify/internal/core"
)

func TestIsSimpleTextOnlyItem(t *testing.T) {
	t.Parallel()
	simpleAsk := &core.Item{
		ID:      "ask-simple",
		Kind:    core.KindAsk,
		Title:   "继续 push 吗？",
		Summary: "全部测试已通过。",
		Ask: &core.AskSpec{
			Options: []core.AskOption{
				{Key: "yes", Label: "立即推送"},
				{Key: "no", Label: "暂不推送"},
			},
		},
	}
	if !IsSimpleTextOnlyItem(simpleAsk) {
		t.Fatalf("expected simple 2-option ask to be classified as simple text-only")
	}

	protoAsk := &core.Item{
		ID:   "ask-proto",
		Kind: core.KindAsk,
		Ask: &core.AskSpec{
			Attachments: []core.MediaAsset{{Kind: "html", RefType: "blob", Ref: "f-proto"}},
			Options:     []core.AskOption{{Key: "a", Label: "A"}},
		},
	}
	if IsSimpleTextOnlyItem(protoAsk) {
		t.Fatalf("expected ask with HTML attachment to be rich")
	}

	multiQAsk := &core.Item{
		ID:   "ask-multi",
		Kind: core.KindAsk,
		Ask: &core.AskSpec{
			Questions: []core.AskQuestion{
				{ID: "q1", Question: "Q1"},
				{ID: "q2", Question: "Q2"},
			},
		},
	}
	if IsSimpleTextOnlyItem(multiQAsk) {
		t.Fatalf("expected multi-step ask to be rich")
	}

	codeAsk := &core.Item{
		ID:      "ask-code",
		Kind:    core.KindAsk,
		Summary: "改动如下：\n```go\nfmt.Println(1)\n```",
		Ask:     &core.AskSpec{Options: []core.AskOption{{Key: "ok", Label: "OK"}}},
	}
	if IsSimpleTextOnlyItem(codeAsk) {
		t.Fatalf("expected ask with fenced code block to be rich")
	}

	longAsk := &core.Item{
		ID:      "ask-long",
		Kind:    core.KindAsk,
		Summary: strings.Repeat("长摘要说明", 80),
		Ask:     &core.AskSpec{Options: []core.AskOption{{Key: "ok", Label: "OK"}}},
	}
	if IsSimpleTextOnlyItem(longAsk) {
		t.Fatalf("expected ask with long summary to be rich")
	}

	visualItem := &core.Item{
		ID:   "vis-1",
		Kind: core.KindVisual,
	}
	if IsSimpleTextOnlyItem(visualItem) {
		t.Fatalf("expected visual item to be rich")
	}
}

func TestEvaluateIncomingItemWindowRoute(t *testing.T) {
	t.Parallel()
	simpleAsk := &core.Item{
		ID:       "ask-1",
		Kind:     core.KindAsk,
		Priority: core.PriorityNormal,
		Ask:      &core.AskSpec{Options: []core.AskOption{{Key: "y", Label: "Yes"}}},
	}
	richAsk := &core.Item{
		ID:       "ask-2",
		Kind:     core.KindAsk,
		Priority: core.PriorityNormal,
		Ask: &core.AskSpec{
			Attachments: []core.MediaAsset{{Kind: "html", RefType: "blob", Ref: "f-1"}},
		},
	}
	urgentRichAsk := &core.Item{
		ID:       "ask-3",
		Kind:     core.KindAsk,
		Priority: core.PriorityUrgent,
		Ask: &core.AskSpec{
			Attachments: []core.MediaAsset{{Kind: "image", RefType: "blob", Ref: "f-2"}},
		},
	}

	// 1. 默认配置：smart + desktop_max + direct + tray
	defCfg := core.DefaultDesktopConfig()
	if got := EvaluateIncomingItemWindowRoute(simpleAsk, defCfg); got.Action != WindowActionPopup || got.MotionStyle != core.WindowMotionTray {
		t.Fatalf("default config on simple ask: got %+v", got)
	}
	if got := EvaluateIncomingItemWindowRoute(richAsk, defCfg); got.Action != WindowActionOpenMain || !got.Maximise || !got.IsRichItem {
		t.Fatalf("default config on rich ask: expected open_main maximised, got %+v", got)
	}

	// 2. always_large + browser
	browserCfg := defCfg
	browserCfg.WindowSplitPolicy = core.WindowSplitAlwaysLarge
	browserCfg.LargeWindowTarget = core.LargeWindowBrowser
	if got := EvaluateIncomingItemWindowRoute(simpleAsk, browserCfg); got.Action != WindowActionOpenBrowser {
		t.Fatalf("always_large+browser: expected open_browser, got %+v", got)
	}

	// 3. always_small
	smallCfg := defCfg
	smallCfg.WindowSplitPolicy = core.WindowSplitAlwaysSmall
	if got := EvaluateIncomingItemWindowRoute(richAsk, smallCfg); got.Action != WindowActionPopup {
		t.Fatalf("always_small on rich ask: expected popup, got %+v", got)
	}

	// 4. toast_first：先托盘轻通知，保留展开目标
	toastCfg := defCfg
	toastCfg.WindowInterruptMode = core.WindowInterruptToastFirst
	gotToast := EvaluateIncomingItemWindowRoute(richAsk, toastCfg)
	if gotToast.Action != WindowActionToastNotice || gotToast.ExpandAction != WindowActionOpenMain || !gotToast.Maximise {
		t.Fatalf("toast_first on rich ask: got %+v", gotToast)
	}

	// 5. urgent_only：普通走轻通知，urgent 直接开最大化大窗
	urgentCfg := defCfg
	urgentCfg.WindowInterruptMode = core.WindowInterruptUrgentOnly
	if got := EvaluateIncomingItemWindowRoute(richAsk, urgentCfg); got.Action != WindowActionToastNotice {
		t.Fatalf("urgent_only on normal rich ask: expected toast_notice, got %+v", got)
	}
	if got := EvaluateIncomingItemWindowRoute(urgentRichAsk, urgentCfg); got.Action != WindowActionOpenMain || !got.Maximise {
		t.Fatalf("urgent_only on urgent rich ask: expected open_main maximised, got %+v", got)
	}

	// 6. popup_mode=off：禁用弹屏
	offCfg := defCfg
	offCfg.PopupMode = core.PopupModeOff
	if got := EvaluateIncomingItemWindowRoute(richAsk, offCfg); got.Action != WindowActionNone {
		t.Fatalf("popup_mode=off: expected none, got %+v", got)
	}
}

func TestControllerWindowRoutingDispatchAndPrefsPersistence(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	var openMainID atomic.Value
	var openBrowserURL atomic.Value
	var lastPopup atomic.Value

	ctrl := NewController(Options{
		ConfigPath: filepath.Join(tmp, "config.json"),
		DataDir:    filepath.Join(tmp, "data"),
		OnOpenMain: func(itemID string) {
			openMainID.Store(itemID)
		},
		OnOpenURL: func(rawURL string) error {
			openBrowserURL.Store(rawURL)
			return nil
		},
		OnPopup: func(ev PopupEvent) {
			lastPopup.Store(ev)
		},
	})
	ctrl.mu.Lock()
	ctrl.targetURL = "http://127.0.0.1:4173"
	ctrl.mu.Unlock()

	// 非法配置值被拒绝
	badTarget := core.DesktopLargeWindowTarget("invalid")
	if err := ctrl.UpdatePrefs(PrefsPatch{LargeWindowTarget: &badTarget}); err == nil {
		t.Fatalf("expected invalid large_window_target to fail")
	}

	// 1. 默认 smart + desktop_max：富媒体条目直接拉起主窗，不走小窗
	richItem := &core.Item{
		ID:   "ask-rich-1",
		Kind: core.KindAsk,
		Ask:  &core.AskSpec{Attachments: []core.MediaAsset{{Kind: "html", RefType: "blob", Ref: "f-proto"}}},
	}
	ctrl.handleWatcherItemCreated(richItem)
	if got, _ := openMainID.Load().(string); got != "ask-rich-1" {
		t.Fatalf("expected rich item to open main window, got %q", got)
	}

	// 2. 切换为 browser + always_large + center 动效：直接打开浏览器 URL
	targetBrowser := core.LargeWindowBrowser
	splitLarge := core.WindowSplitAlwaysLarge
	motionCenter := core.WindowMotionCenter
	if err := ctrl.UpdatePrefs(PrefsPatch{
		LargeWindowTarget: &targetBrowser,
		WindowSplitPolicy: &splitLarge,
		WindowMotionStyle: &motionCenter,
	}); err != nil {
		t.Fatalf("UpdatePrefs browser+always_large: %v", err)
	}
	snap := ctrl.Snapshot()
	if snap.LargeWindowTarget != core.LargeWindowBrowser ||
		snap.WindowSplitPolicy != core.WindowSplitAlwaysLarge ||
		snap.WindowMotionStyle != core.WindowMotionCenter {
		t.Fatalf("snapshot did not reflect updated prefs: %+v", snap)
	}
	ctrl.handleWatcherItemCreated(&core.Item{ID: "ask-br-1", Kind: core.KindAsk})
	if got, _ := openBrowserURL.Load().(string); got != "http://127.0.0.1:4173/?item=ask-br-1" {
		t.Fatalf("expected browser url, got %q", got)
	}

	// 3. 切换为 toast_first：发送 ToastMode=true 的轻通知浮窗，并保留 ExpandAction=open_browser
	toastMode := core.WindowInterruptToastFirst
	if err := ctrl.UpdatePrefs(PrefsPatch{WindowInterruptMode: &toastMode}); err != nil {
		t.Fatalf("UpdatePrefs toast_first: %v", err)
	}
	ctrl.handleWatcherItemCreated(&core.Item{ID: "ask-toast-1", Kind: core.KindAsk, Title: "轻通知测试"})
	ev, ok := lastPopup.Load().(PopupEvent)
	if !ok || !ev.ToastMode || ev.ExpandAction != WindowActionOpenBrowser || ev.MotionStyle != core.WindowMotionCenter {
		t.Fatalf("expected toast popup event with open_browser expand action, got %+v", ev)
	}

	// 4. 切换为 browser_only（极简浏览器 · 0 WebView）：路由不创建任何 WebView 弹窗，改由系统原生通知提醒
	browserOnlyMode := core.BackgroundMemoryBrowserOnly
	if err := ctrl.UpdatePrefs(PrefsPatch{BackgroundMemoryMode: &browserOnlyMode}); err != nil {
		t.Fatalf("UpdatePrefs browser_only: %v", err)
	}
	route := EvaluateIncomingItemWindowRoute(
		&core.Item{ID: "ask-zero-wv-1", Kind: core.KindAsk, Title: "零 WebView 路由"},
		core.DesktopConfig{BackgroundMemoryMode: core.BackgroundMemoryBrowserOnly},
	)
	if route.Action != WindowActionNone || route.ExpandAction != WindowActionOpenBrowser || route.LargeTarget != core.LargeWindowBrowser {
		t.Fatalf("expected browser_only route to avoid WebView windows, got %+v", route)
	}
}
