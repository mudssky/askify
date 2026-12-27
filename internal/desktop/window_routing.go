package desktop

import (
	"strings"
	"unicode/utf8"

	"github.com/mudssky/askify/internal/core"
)

// IncomingWindowAction 描述新待办条目到达桌面端时应执行的窗口呈现动作。
type IncomingWindowAction string

const (
	WindowActionNone        IncomingWindowAction = "none"
	WindowActionPopup       IncomingWindowAction = "popup"
	WindowActionToastNotice IncomingWindowAction = "toast_notice"
	WindowActionOpenMain    IncomingWindowAction = "open_main"
	WindowActionOpenBrowser IncomingWindowAction = "open_browser"
)

// IncomingWindowRouteDecision 封装一次新待办路由计算结果，供桌面运行时与壳层执行。
type IncomingWindowRouteDecision struct {
	Action       IncomingWindowAction
	ExpandAction IncomingWindowAction
	Maximise     bool
	IsRichItem   bool
	MotionStyle  core.DesktopWindowMotionStyle
	LargeTarget  core.DesktopLargeWindowTarget
}

const simpleAskSummaryRuneLimit = 280

// IsSimpleTextOnlyItem 判断待办条目是否属于“极简纯文字单题”（适合 1 秒聚焦小窗秒回）。
// 凡包含 HTML 原型、图片/附件、对比图、多题连问、代码块、长说明或非 Ask 审阅类型，均返回 false（走大窗/浏览器）。
func IsSimpleTextOnlyItem(it *core.Item) bool {
	if it == nil {
		return false
	}
	if it.Kind != "" && it.Kind != core.KindAsk {
		return false
	}
	if len(it.Candidates) > 0 {
		return false
	}
	if summary := strings.TrimSpace(it.Summary); summary != "" {
		if utf8.RuneCountInString(summary) > simpleAskSummaryRuneLimit || hasRichMarkdownBlock(summary) {
			return false
		}
	}
	ask := it.Ask
	if ask == nil {
		return true
	}
	if ask.Compare != nil && (ask.Compare.Before != nil || ask.Compare.After != nil) {
		return false
	}
	if len(ask.Attachments) > 0 {
		return false
	}
	if len(ask.Questions) > 1 {
		return false
	}
	if hasOptionPreviews(ask.Options) {
		return false
	}
	if len(ask.Questions) == 1 {
		q := ask.Questions[0]
		if q.Compare != nil && (q.Compare.Before != nil || q.Compare.After != nil) {
			return false
		}
		if len(q.Attachments) > 0 || hasOptionPreviews(q.Options) {
			return false
		}
		if qText := strings.TrimSpace(q.Question); utf8.RuneCountInString(qText) > simpleAskSummaryRuneLimit || hasRichMarkdownBlock(qText) {
			return false
		}
	}
	return true
}

func hasOptionPreviews(opts []core.AskOption) bool {
	for _, opt := range opts {
		if opt.Preview != nil || len(opt.Previews) > 0 {
			return true
		}
	}
	return false
}

func hasRichMarkdownBlock(text string) bool {
	if strings.Contains(text, "```") {
		return true
	}
	if strings.Contains(text, "\n|---") || strings.Contains(text, "\n| ---") {
		return true
	}
	return false
}

// EvaluateIncomingItemWindowRoute 根据用户可配置的 1/2/3/4 窗口策略与条目内容复杂度，
// 计算新待办到达时的确定性窗口动作（纯函数，无 GUI 依赖）。
func EvaluateIncomingItemWindowRoute(it *core.Item, cfg core.DesktopConfig) IncomingWindowRouteDecision {
	motion := cfg.EffectiveWindowMotionStyle()
	largeTarget := cfg.EffectiveLargeWindowTarget()
	isRich := !IsSimpleTextOnlyItem(it)

	if cfg.EffectivePopupMode() == core.PopupModeOff {
		return IncomingWindowRouteDecision{
			Action:       WindowActionNone,
			ExpandAction: WindowActionNone,
			IsRichItem:   isRich,
			MotionStyle:  motion,
			LargeTarget:  largeTarget,
		}
	}

	// browser_only（极简浏览器 · 0 WebView）：不拉起任何 WebView 主窗或小窗，
	// 由运行时发送系统原生通知，用户点击通知后再交由系统默认浏览器打开对应待办条目。
	if cfg.EffectiveBackgroundMemoryMode() == core.BackgroundMemoryBrowserOnly {
		return IncomingWindowRouteDecision{
			Action:       WindowActionNone,
			ExpandAction: WindowActionOpenBrowser,
			IsRichItem:   isRich,
			MotionStyle:  motion,
			LargeTarget:  core.LargeWindowBrowser,
		}
	}

	split := cfg.EffectiveWindowSplitPolicy()
	useLarge := split == core.WindowSplitAlwaysLarge || (split == core.WindowSplitSmart && isRich)

	expandAction := WindowActionPopup
	maximise := false
	if useLarge {
		switch largeTarget {
		case core.LargeWindowBrowser:
			expandAction = WindowActionOpenBrowser
		case core.LargeWindowDesktopNormal:
			expandAction = WindowActionOpenMain
			maximise = false
		default:
			expandAction = WindowActionOpenMain
			maximise = true
		}
	}

	action := expandAction
	switch cfg.EffectiveWindowInterruptMode() {
	case core.WindowInterruptDirect:
		// 直接执行展开动作
	case core.WindowInterruptToastFirst:
		action = WindowActionToastNotice
	case core.WindowInterruptUrgentOnly:
		priority := core.PriorityNormal
		if it != nil && it.Priority != "" {
			priority = it.Priority
		}
		if priority != core.PriorityUrgent && priority != core.PriorityHigh {
			action = WindowActionToastNotice
		}
	}

	return IncomingWindowRouteDecision{
		Action:       action,
		ExpandAction: expandAction,
		Maximise:     maximise,
		IsRichItem:   isRich,
		MotionStyle:  motion,
		LargeTarget:  largeTarget,
	}
}
