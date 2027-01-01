package core

import (
	"strings"
	"testing"
	"time"
)

func TestEvaluateWindowsNotificationPrivacyAndFilters(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

	// 1. 默认配置：关闭状态下绝不接管
	def := DefaultWindowsNotifyBridgeConfig()
	resDisabled := EvaluateWindowsNotification(def, WindowsCapturedNotification{
		ID:        1,
		AppID:     "com.tencent.xinWeChat",
		AppName:   "WeChat",
		Title:     "Alice",
		Body:      "下午开会",
		CreatedAt: now,
	})
	if resDisabled.TakeOver || resDisabled.SkipReason != "disabled" {
		t.Fatalf("expected disabled skip, got %+v", resDisabled)
	}

	// 2. 永远屏蔽 Askify 自身通知防止死循环
	enabledAll := def.Clone()
	enabledAll.Enabled = true
	enabledAll.Mode = WinNotifyModeBlacklist
	resSelf := EvaluateWindowsNotification(enabledAll, WindowsCapturedNotification{
		ID:      2,
		AppID:   "Mudssky.Askify_12345!Askify",
		AppName: "Askify",
		Title:   "测试通知",
	})
	if resSelf.TakeOver || resSelf.SkipReason != "self_app" {
		t.Fatalf("expected self_app skip, got %+v", resSelf)
	}

	// 3. 白名单模式：仅接管显式允许的应用；默认将非敏感通知同步至通知中心与通知记录
	wlCfg := def.Clone()
	wlCfg.Enabled = true
	wlCfg.Mode = WinNotifyModeWhitelist
	wlCfg.AllowedApps = []string{"Slack", "com.microsoft.Outlook"}

	resSkip := EvaluateWindowsNotification(wlCfg, WindowsCapturedNotification{
		ID:      3,
		AppID:   "com.tencent.xinWeChat",
		AppName: "WeChat",
		Title:   "闲聊群",
		Body:    "午餐吃啥",
	})
	if resSkip.TakeOver || resSkip.SkipReason != "not_in_whitelist" {
		t.Fatalf("expected not_in_whitelist skip, got %+v", resSkip)
	}

	resAllowed := EvaluateWindowsNotification(wlCfg, WindowsCapturedNotification{
		ID:      4,
		AppID:   "com.tinyspeck.slackdesktop",
		AppName: "Slack",
		Title:   "#releases",
		Body:    "v0.4.0 tagged",
	})
	if !resAllowed.TakeOver || !resAllowed.ForwardToHub || !resAllowed.RemoveOriginal || resAllowed.Redacted {
		t.Fatalf("expected whitelisted Slack to take over and sync to notice center by default, got %+v", resAllowed)
	}

	// 3b. 关闭 SyncToNoticeCenter 后回退为纯本机消费，除非应用显式在 ForwardToHubApps 中
	localOnly := false
	wlLocalCfg := wlCfg.Clone()
	wlLocalCfg.SyncToNoticeCenter = &localOnly
	resLocalOnly := EvaluateWindowsNotification(wlLocalCfg, WindowsCapturedNotification{
		ID:      41,
		AppID:   "com.tinyspeck.slackdesktop",
		AppName: "Slack",
		Title:   "#releases",
		Body:    "v0.4.0 tagged",
	})
	if !resLocalOnly.TakeOver || resLocalOnly.ForwardToHub || !resLocalOnly.RemoveOriginal || resLocalOnly.Redacted {
		t.Fatalf("expected local-only takeover when SyncToNoticeCenter=false, got %+v", resLocalOnly)
	}

	// 4. 显式允许同步中心服的应用：普通通知可转发，但命中 2FA 验证码脱敏时强制拦截转发并隐藏正文
	wlLocalCfg.ForwardToHubApps = []string{"Slack"}
	resForward := EvaluateWindowsNotification(wlLocalCfg, WindowsCapturedNotification{
		ID:      5,
		AppName: "Slack",
		Title:   "CI Bot",
		Body:    "Build green",
	})
	if !resForward.TakeOver || !resForward.ForwardToHub || resForward.Redacted {
		t.Fatalf("expected forward_to_hub=true for normal Slack msg, got %+v", resForward)
	}

	resOTP := EvaluateWindowsNotification(wlCfg, WindowsCapturedNotification{
		ID:      6,
		AppName: "Slack",
		Title:   "登录验证码 849201",
		Body:    "您的动态验证码为 849201，5分钟内有效",
	})
	if !resOTP.TakeOver || !resOTP.Redacted || resOTP.ForwardToHub {
		t.Fatalf("expected OTP to be redacted and NEVER forwarded to hub, got %+v", resOTP)
	}
	if strings.Contains(resOTP.DisplayTitle, "849201") || strings.Contains(resOTP.DisplayBody, "849201") {
		t.Fatalf("expected OTP digits redacted from title & body, got title=%q body=%q", resOTP.DisplayTitle, resOTP.DisplayBody)
	}
	if resOTP.DisplayBody != RedactedSensitivePlaceholder {
		t.Fatalf("expected placeholder body, got %q", resOTP.DisplayBody)
	}

	// 5. 黑名单模式 + 自定义敏感关键词
	blCfg := def.Clone()
	blCfg.Enabled = true
	blCfg.Mode = WinNotifyModeBlacklist
	blCfg.BlockedApps = []string{"WeChat"}
	blCfg.CustomRedactKeywords = []string{"工资条"}

	resBlocked := EvaluateWindowsNotification(blCfg, WindowsCapturedNotification{
		ID:      7,
		AppName: "WeChat",
		Title:   "刷屏消息",
	})
	if resBlocked.TakeOver || resBlocked.SkipReason != "blocked_app" {
		t.Fatalf("expected blocked_app skip, got %+v", resBlocked)
	}

	resCustom := EvaluateWindowsNotification(blCfg, WindowsCapturedNotification{
		ID:      8,
		AppName: "Mail",
		Title:   "12月工资条通知",
		Body:    "实发金额 xxx",
	})
	if !resCustom.TakeOver || !resCustom.Redacted || resCustom.DisplayBody != RedactedSensitivePlaceholder {
		t.Fatalf("expected custom keyword redaction, got %+v", resCustom)
	}

	// 6. 未打包 Win32 / Electron 应用 AppInfo 为空时，兜底通过标题匹配白名单（如 Orca）
	orcaCfg := def.Clone()
	orcaCfg.Enabled = true
	orcaCfg.Mode = WinNotifyModeWhitelist
	orcaCfg.AllowedApps = []string{"Orca"}
	resUnidentified := EvaluateWindowsNotification(orcaCfg, WindowsCapturedNotification{
		ID:      9,
		AppName: UnidentifiedWinAppName,
		Title:   "Orca · Agent 任务已完成",
		Body:    "点击查看结果",
	})
	if !resUnidentified.TakeOver {
		t.Fatalf("expected unidentified Win32 app matching title rule to be taken over, got %+v", resUnidentified)
	}
}
