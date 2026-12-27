package desktop

import (
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/mudssky/askify/internal/core"
)

func TestNoticeChannelModesAndAskIsolation(t *testing.T) {
	t.Parallel()

	var nativeCount atomic.Int32
	var popupCount atomic.Int32

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		OnNotify: func(_ NotificationEvent) {
			nativeCount.Add(1)
		},
		OnPopup: func(_ PopupEvent) {
			popupCount.Add(1)
		},
	})

	// 默认模式：单向通知仅走系统原生通知，不拉起 WebView 浮窗
	if got := ctrl.NoticeChannel(); got != core.NoticeChannelNative {
		t.Fatalf("expected default notice_channel=native, got %q", got)
	}
	ctrl.handleWatcherNotice(&core.Notice{ID: "ntc-1", Title: "构建完成", Body: "全部通过"})
	if nativeCount.Load() != 1 || popupCount.Load() != 0 {
		t.Fatalf("native mode expected (native=1, popup=0), got (%d, %d)", nativeCount.Load(), popupCount.Load())
	}

	// 切到 custom：仅弹 Askify 自定义美观通知浮窗，不重复发系统原生通知
	custom := core.NoticeChannelCustom
	if err := ctrl.UpdatePrefs(PrefsPatch{NoticeChannel: &custom}); err != nil {
		t.Fatalf("UpdatePrefs custom: %v", err)
	}
	ctrl.handleWatcherNotice(&core.Notice{ID: "ntc-2", Title: "部署完成", Body: "已生效"})
	if nativeCount.Load() != 1 || popupCount.Load() != 1 {
		t.Fatalf("custom mode expected (native=1, popup=1), got (%d, %d)", nativeCount.Load(), popupCount.Load())
	}

	// 切到 both：系统原生与自定义浮窗两边都弹
	both := core.NoticeChannelBoth
	if err := ctrl.UpdatePrefs(PrefsPatch{NoticeChannel: &both}); err != nil {
		t.Fatalf("UpdatePrefs both: %v", err)
	}
	ctrl.handleWatcherNotice(&core.Notice{ID: "ntc-3", Title: "告警提醒", Body: "磁盘水位 85%"})
	if nativeCount.Load() != 2 || popupCount.Load() != 2 {
		t.Fatalf("both mode expected (native=2, popup=2), got (%d, %d)", nativeCount.Load(), popupCount.Load())
	}

	// 切到 off：单向通知静默，但 Ask 交互式提问弹窗必须完全不受影响
	off := core.NoticeChannelOff
	if err := ctrl.UpdatePrefs(PrefsPatch{NoticeChannel: &off}); err != nil {
		t.Fatalf("UpdatePrefs off: %v", err)
	}
	ctrl.handleWatcherNotice(&core.Notice{ID: "ntc-4", Title: "静默测试", Body: "不弹"})
	if nativeCount.Load() != 2 || popupCount.Load() != 2 {
		t.Fatalf("off mode expected no notice alerts, got (%d, %d)", nativeCount.Load(), popupCount.Load())
	}

	ctrl.handleWatcherItemCreated(&core.Item{
		ID:      "ask-keep-popup",
		Kind:    core.KindAsk,
		Title:   "请拍板方案",
		Summary: "确认单向通知静默不影响 Ask 弹窗",
	})
	if popupCount.Load() != 3 {
		t.Fatalf("expected Ask popup to remain unaffected when notice_channel=off, got popup=%d", popupCount.Load())
	}

	// browser_only 护栏：即使选了 custom 也严守 0 WebView，仅发系统原生通知
	browserOnly := core.BackgroundMemoryBrowserOnly
	if err := ctrl.UpdatePrefs(PrefsPatch{
		NoticeChannel:        &custom,
		BackgroundMemoryMode: &browserOnly,
	}); err != nil {
		t.Fatalf("UpdatePrefs browser_only + custom: %v", err)
	}
	beforeNative := nativeCount.Load()
	beforePopup := popupCount.Load()
	ctrl.handleWatcherNotice(&core.Notice{ID: "ntc-5", Title: "零 WebView 校验", Body: "只走原生"})
	if nativeCount.Load() != beforeNative+1 || popupCount.Load() != beforePopup {
		t.Fatalf("browser_only guard failed: native %d->%d, popup %d->%d",
			beforeNative, nativeCount.Load(), beforePopup, popupCount.Load())
	}

	// 非法值应返回错误
	invalid := core.DesktopNoticeChannel("invalid")
	if err := ctrl.UpdatePrefs(PrefsPatch{NoticeChannel: &invalid}); err == nil {
		t.Fatalf("expected invalid notice_channel to fail")
	}

	// 验证落盘持久化
	persisted, err := core.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if persisted.Desktop.EffectiveNoticeChannel() != core.NoticeChannelCustom {
		t.Fatalf("expected persisted notice_channel=custom, got %q", persisted.Desktop.EffectiveNoticeChannel())
	}
}
