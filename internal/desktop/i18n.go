package desktop

import (
	"fmt"
	"os"
	"strings"

	"github.com/mudssky/askify/internal/core"
)

const (
	// LocaleEN 表示英文语言标识，同时作为未识别语言时的默认兜底值。
	LocaleEN = "en"
	// LocaleZHCN 表示简体中文语言标识。
	LocaleZHCN = "zh-CN"
)

var localeEnvPriority = []string{
	core.EnvKey("LANG"),
	"LC_ALL",
	"LC_MESSAGES",
	"LANG",
}

// trayCatalog 维护桌面端面向用户的静态双语词典（零外部依赖），覆盖托盘菜单、弹窗标题与本地通知。
var trayCatalog = map[string]map[string]string{
	LocaleEN: {
		"app.description":                         "Local AI review, visual comparison & decision workbench",
		"popup.title":                             "askify Notification",
		"menu.view":                               "View",
		"menu.routing_and_settings":               "Routing & Settings",
		"menu.reload_page":                        "Reload Page",
		"menu.rebuild_window":                     "Force Rebuild Window",
		"tray.status.initializing":                "askify · Initializing",
		"tray.status.line":                        "Status: %s · %s",
		"tray.tooltip":                            "askify · %s · %s",
		"tray.open_workbench":                     "Open Workbench",
		"tray.open_workbench.pending":             "Open Workbench (%d Pending)",
		"tray.open_popup":                         "Review Pending in Popup",
		"tray.open_popup.pending":                 "Review Pending in Popup (%d)",
		"tray.open_popup.empty":                   "Review Pending in Popup (None)",
		"tray.open_in_browser":                    "Open in Browser",
		"tray.open_settings":                      "Desktop & Connection Settings…",
		"tray.claim_popup":                        "Receive Popups on This Device",
		"tray.claim_popup.owner":                  "Receiving Popups Here (Click to Pin)",
		"tray.claim_popup.other":                  "Receive Popups Here (Active: %s)",
		"tray.claim_popup.local":                  "Receive Popups Here (Local Mode)",
		"tray.dnd.menu":                           "Do Not Disturb (Mute Locally)",
		"tray.dnd.status_normal":                  "Status: Receiving Popups",
		"tray.dnd.status_active":                  "Status: DND Active",
		"tray.dnd.status_until":                   "Status: DND (Until %s)",
		"tray.dnd.status_indefinite":              "Status: DND (Until Turned Off)",
		"tray.dnd.enable_indefinite":              "Enable DND (Until Turned Off)",
		"tray.dnd.enable_1h":                      "DND for 1 Hour",
		"tray.dnd.enable_2h":                      "DND for 2 Hours",
		"tray.dnd.disable":                        "Turn Off DND & Resume Popups",
		"tray.memory.menu":                        "Background Memory Mode",
		"tray.memory.keep":                        "Keep Warm (Instant)",
		"tray.memory.idle":                        "Auto-Release When Idle",
		"tray.memory.aggressive":                  "Release Immediately on Close",
		"tray.memory.browser_only":                "Browser Only (0 WebView)",
		"tray.mode.menu":                          "Connection Mode",
		"tray.mode.remote":                        "Remote Mode",
		"tray.mode.local":                         "Local Mode",
		"tray.profiles.menu":                      "Switch Server Instance",
		"tray.profiles.manage":                    "Manage Instances…",
		"tray.mode_state.disconnected":            "Disconnected",
		"tray.mode_state.local_attached":          "Local (Attached)",
		"tray.mode_state.local_embedded":          "Local (Embedded)",
		"tray.mode_state.remote_connected":        "Remote Connected",
		"tray.mode_state.setup":                   "Setup Required",
		"tray.mode_state.error":                   "Connection Error",
		"tray.mode_state.with_dnd":                "%s · DND",
		"tray.pending.clear":                      "All Clear",
		"tray.pending.count":                      "%d Pending",
		"tray.tools.menu":                         "Tools & Maintenance",
		"tray.tools.test_ask_popup":               "Test Ask Popup",
		"tray.tools.test_notify_popup":            "Test Notification Popup",
		"tray.tools.cache_initial":                "Cache: 0 B",
		"tray.tools.cache_stats":                  "Cache: %s / %s (%d items)",
		"tray.tools.clear_cache":                  "Clear Local Cache",
		"tray.tools.rebuild_main":                 "Rebuild Main Window (Fix Blank Screen)",
		"tray.tools.release_memory":               "Release Background WebView Memory",
		"tray.tools.install_cli":                  "Install 'askify' CLI to PATH",
		"tray.autostart":                          "Launch at Login",
		"tray.update.check":                       "Check for Desktop Updates",
		"tray.update.available":                   "Update Available · Update & Restart",
		"tray.update.available_version":           "Update Available (%s) · Update & Restart",
		"tray.update.downloading":                 "Downloading Update (%d%%)…",
		"tray.update.applying":                    "Applying Update & Restarting…",
		"tray.update.checking":                    "Checking for Updates…",
		"tray.update.uptodate":                    "Check for Updates (Up to Date)",
		"tray.update.error":                       "Update Check Failed · Click to Retry",
		"tray.restart":                            "Restart askify",
		"tray.quit":                               "Quit askify",
		"notify.popup_open_failed.title":          "Failed to Fetch Pending Items",
		"notify.popup_empty.title":                "No Pending Items",
		"notify.popup_empty.body":                 "All review items have been cleared.",
		"notify.autostart_failed.title":           "Failed to Update Launch at Login",
		"notify.restart_failed.title":             "Failed to Restart askify",
		"notify.update_start_failed.title":        "Failed to Start Update",
		"notify.update_latest_fallback":           "the latest version",
		"notify.update_downloading.title":         "Updating askify",
		"notify.update_downloading.body":          "Downloading %s in the background. askify will replace itself and restart after verification.",
		"notify.update_check_failed.title":        "Update Check Failed",
		"notify.update_new_fallback":              "a new version",
		"notify.update_available.title":           "New askify Desktop Version Available",
		"notify.update_available.body":            "Detected %s. Click \"Update Available · Update & Restart\" in the tray menu again to download and restart automatically.",
		"notify.update_available.body_with_notes": "Detected %s: %s (click the tray update item again to update and restart automatically).",
		"notify.update_current_fallback":          "current version",
		"notify.update_uptodate.title":            "Desktop App Is Up to Date",
		"notify.update_uptodate.body":             "Current version %s matches the server.",
		"notify.update_unavailable.title":         "No Update Package Available",
		"notify.update_unavailable.default_body":  "No desktop installer package is available for this platform on the server.",
	},
	LocaleZHCN: {
		"app.description":                         "本地 AI 审查、视觉对比与决策工作台",
		"popup.title":                             "askify 通知",
		"menu.view":                               "视图",
		"menu.routing_and_settings":               "路由与设置",
		"menu.reload_page":                        "重新加载页面",
		"menu.rebuild_window":                     "强制重建窗口",
		"tray.status.initializing":                "askify · 初始化中",
		"tray.status.line":                        "状态：%s · %s",
		"tray.tooltip":                            "askify · %s · %s",
		"tray.open_workbench":                     "打开工作台",
		"tray.open_workbench.pending":             "打开工作台（%d 待办）",
		"tray.open_popup":                         "弹窗处理待办",
		"tray.open_popup.pending":                 "弹窗处理待办（%d 条）",
		"tray.open_popup.empty":                   "弹窗处理待办（无待办）",
		"tray.open_in_browser":                    "在浏览器打开",
		"tray.open_settings":                      "桌面与连接设置…",
		"tray.claim_popup":                        "由本机接收弹窗",
		"tray.claim_popup.owner":                  "本机正在接收弹窗（点击锁定本机）",
		"tray.claim_popup.other":                  "由本机接收弹窗（当前：%s）",
		"tray.claim_popup.local":                  "由本机接收弹窗（单机模式）",
		"tray.dnd.menu":                           "勿扰模式（本机静默）",
		"tray.dnd.status_normal":                  "状态：正常接收弹窗",
		"tray.dnd.status_active":                  "状态：勿扰中",
		"tray.dnd.status_until":                   "状态：勿扰中（至 %s）",
		"tray.dnd.status_indefinite":              "状态：勿扰中（直到手动关闭）",
		"tray.dnd.enable_indefinite":              "开启勿扰（直到手动关闭）",
		"tray.dnd.enable_1h":                      "勿扰 1 小时",
		"tray.dnd.enable_2h":                      "勿扰 2 小时",
		"tray.dnd.disable":                        "关闭勿扰，恢复弹窗",
		"tray.memory.menu":                        "后台内存模式",
		"tray.memory.keep":                        "常驻极速（保留窗口）",
		"tray.memory.idle":                        "闲置自动释放",
		"tray.memory.aggressive":                  "关闭即释放",
		"tray.memory.browser_only":                "极简浏览器（0 WebView）",
		"tray.mode.menu":                          "连接模式",
		"tray.mode.remote":                        "远端模式",
		"tray.mode.local":                         "本机模式",
		"tray.profiles.menu":                      "切换实例档案",
		"tray.profiles.manage":                    "管理实例档案…",
		"tray.mode_state.disconnected":            "未连接",
		"tray.mode_state.local_attached":          "本机（复用）",
		"tray.mode_state.local_embedded":          "本机（内嵌）",
		"tray.mode_state.remote_connected":        "远端已连接",
		"tray.mode_state.setup":                   "等待连接配置",
		"tray.mode_state.error":                   "连接异常",
		"tray.mode_state.with_dnd":                "%s · 勿扰中",
		"tray.pending.clear":                      "已清零",
		"tray.pending.count":                      "%d 待办",
		"tray.tools.menu":                         "工具与维护",
		"tray.tools.test_ask_popup":               "测试提问弹窗",
		"tray.tools.test_notify_popup":            "测试通知弹窗",
		"tray.tools.cache_initial":                "缓存：0 B",
		"tray.tools.cache_stats":                  "缓存：%s / %s（%d 项）",
		"tray.tools.clear_cache":                  "清空本地缓存",
		"tray.tools.rebuild_main":                 "重建主窗口（修复黑屏/白屏）",
		"tray.tools.release_memory":               "释放后台 WebView 内存",
		"tray.tools.install_cli":                  "安装 askify 命令到 PATH",
		"tray.autostart":                          "开机自动启动",
		"tray.update.check":                       "检查桌面端更新",
		"tray.update.available":                   "发现新版 · 点击更新并重启",
		"tray.update.available_version":           "发现新版（%s）· 点击更新并重启",
		"tray.update.downloading":                 "正在下载更新（%d%%）…",
		"tray.update.applying":                    "正在替换并重启…",
		"tray.update.checking":                    "正在检查更新…",
		"tray.update.uptodate":                    "检查桌面端更新（已是最新）",
		"tray.update.error":                       "检查更新失败 · 点击重试",
		"tray.restart":                            "重启 askify",
		"tray.quit":                               "退出 askify",
		"notify.popup_open_failed.title":          "拉取待办失败",
		"notify.popup_empty.title":                "当前无待办条目",
		"notify.popup_empty.body":                 "所有待审项均已清零。",
		"notify.autostart_failed.title":           "切换开机自启动失败",
		"notify.restart_failed.title":             "重启 askify 失败",
		"notify.update_start_failed.title":        "启动更新失败",
		"notify.update_latest_fallback":           "最新版本",
		"notify.update_downloading.title":         "正在更新 askify",
		"notify.update_downloading.body":          "正在后台下载 %s，校验通过后会自动替换并重启。",
		"notify.update_check_failed.title":        "检查桌面端更新失败",
		"notify.update_new_fallback":              "新版本",
		"notify.update_available.title":           "发现 askify 桌面端新版",
		"notify.update_available.body":            "检测到 %s，再次点击托盘「发现新版 · 点击更新并重启」即可自动下载并重启（不依赖窗口界面）。",
		"notify.update_available.body_with_notes": "检测到 %s：%s（再次点击托盘更新项即可自动更新并重启）",
		"notify.update_current_fallback":          "当前版本",
		"notify.update_uptodate.title":            "桌面端已是最新版本",
		"notify.update_uptodate.body":             "当前版本 %s 与服务端一致。",
		"notify.update_unavailable.title":         "暂无可用更新包",
		"notify.update_unavailable.default_body":  "服务端暂未发布适用于当前平台的桌面端安装包。",
	},
}

// NormalizeLocale 将任意 BCP-47 / POSIX 语言标识归一化为受支持的桌面端语言代码。
// 命中 zh*（不区分大小写，如 zh、zh-CN、zh_CN.UTF-8、zh-TW）返回 "zh-CN"，其余默认兜底返回 "en"。
func NormalizeLocale(raw string) string {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(normalized, "zh") {
		return LocaleZHCN
	}
	return LocaleEN
}

var detectOSLocaleFn = detectOSLocale

// DetectSystemLocale 按优先级 ASKIFY_LANG > LC_ALL > LC_MESSAGES > LANG > OS 区域设置
// 检测当前系统语言环境；命中首个非空来源后通过 NormalizeLocale 归一化，全部为空时返回 "en"。
func DetectSystemLocale() string {
	for _, envName := range localeEnvPriority {
		if val := strings.TrimSpace(os.Getenv(envName)); val != "" {
			return NormalizeLocale(val)
		}
	}
	if osLoc := strings.TrimSpace(detectOSLocaleFn()); osLoc != "" {
		return NormalizeLocale(osLoc)
	}
	return LocaleEN
}

// TrayText 按给定 locale 与词典 key 获取桌面端本地化文案，并按需使用 fmt.Sprintf 渲染占位符。
// 未命中目标语言词条时自动回退至英文词典；若 key 不存在则原样返回 key。
func TrayText(locale, key string, args ...any) string {
	lang := NormalizeLocale(locale)
	tmpl, ok := trayCatalog[lang][key]
	if !ok {
		tmpl, ok = trayCatalog[LocaleEN][key]
		if !ok {
			return key
		}
	}
	if len(args) == 0 {
		return tmpl
	}
	return fmt.Sprintf(tmpl, args...)
}
