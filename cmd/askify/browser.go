package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/core"
)

const (
	defaultBrowserOpenCooldown = 60 * time.Second
	browserOSWindows           = "windows"
)

// 可注入的系统调用钩子，便于在单元测试中零副作用验证浏览器打开与环境探测行为。
var (
	browserOpenFunc      = openSystemBrowser
	browserEnvFunc       = os.Getenv
	browserHeadlessCheck = detectHeadlessEnvironment
	browserCooldownDir   = core.DefaultCacheDir
	browserNowFunc       = time.Now
)

type browserOpenOptions struct {
	policy         core.BrowserOpenPolicy
	explicitOpen   bool
	explicitNoOpen bool
	activeClients  int
	cooldown       time.Duration
	cooldownDir    string
	env            func(string) string
	openFn         func(string) error
	isHeadlessFn   func(func(string) string) (bool, string)
	nowFn          func() time.Time
}

type browserOpenResult struct {
	Opened bool
	Reason string
	Err    error
}

// validateBrowserURL 严格校验仅允许 http / https 绝对链接，阻断危险协议或控制字符注入。
func validateBrowserURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", errors.New("empty url")
	}
	if strings.ContainsAny(u, "\r\n\x00") {
		return "", errors.New("url contains control characters")
	}
	parsed, err := url.Parse(u)
	if err != nil {
		return "", fmt.Errorf("invalid url: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(parsed.Host) == "" {
		return "", fmt.Errorf("unsupported url scheme %q (only http/https allowed)", parsed.Scheme)
	}
	return parsed.String(), nil
}

// detectHeadlessEnvironment 检测当前终端是否处于 SSH、CI 或无图形界面环境，
// 避免在远程/无头机器上徒劳拉起浏览器或打印报错噪音。
func detectHeadlessEnvironment(getenv func(string) string) (bool, string) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if strings.TrimSpace(getenv("SSH_CONNECTION")) != "" ||
		strings.TrimSpace(getenv("SSH_TTY")) != "" ||
		strings.TrimSpace(getenv("SSH_CLIENT")) != "" {
		return true, "ssh"
	}
	if strings.TrimSpace(getenv("CI")) != "" ||
		strings.TrimSpace(getenv("GITHUB_ACTIONS")) != "" {
		return true, "ci"
	}
	if runtime.GOOS == "linux" &&
		strings.TrimSpace(getenv("DISPLAY")) == "" &&
		strings.TrimSpace(getenv("WAYLAND_DISPLAY")) == "" {
		return true, "no_display"
	}
	return false, ""
}

func openSystemBrowser(rawURL string) error {
	cleanURL, err := validateBrowserURL(rawURL)
	if err != nil {
		return err
	}
	ctx := context.Background()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "open", cleanURL)
	case browserOSWindows:
		cmd = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", cleanURL)
	default:
		cmd = exec.CommandContext(ctx, "xdg-open", cleanURL)
	}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Start()
}

func browserOriginKey(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	origin := rawURL
	if err == nil && parsed.Host != "" {
		origin = strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host)
	}
	sum := sha256.Sum256([]byte(origin))
	return hex.EncodeToString(sum[:8])
}

func browserCooldownPath(dir, rawURL string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, "browser-open-"+browserOriginKey(rawURL)+".ts")
}

func isWithinBrowserCooldown(dir, rawURL string, cooldown time.Duration, now time.Time) bool {
	if cooldown <= 0 || strings.TrimSpace(dir) == "" {
		return false
	}
	p := browserCooldownPath(dir, rawURL)
	raw, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	ns, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil || ns <= 0 {
		return false
	}
	last := time.Unix(0, ns)
	return now.Sub(last) >= 0 && now.Sub(last) < cooldown
}

func recordBrowserOpenTimestamp(dir, rawURL string, now time.Time) {
	if strings.TrimSpace(dir) == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	p := browserCooldownPath(dir, rawURL)
	_ = os.WriteFile(p, []byte(strconv.FormatInt(now.UnixNano(), 10)), 0o600)
}

// maybeOpenBrowser 按策略、在线客户端感知、SSH/无头护栏与冷却节流决定是否打开浏览器。
// 绝不会让 CLI 主流程因打开浏览器失败而中断。
func maybeOpenBrowser(rawURL string, opts browserOpenOptions) browserOpenResult {
	cleanURL, err := validateBrowserURL(rawURL)
	if err != nil {
		return browserOpenResult{Opened: false, Reason: "invalid_url", Err: err}
	}
	if opts.explicitNoOpen {
		return browserOpenResult{Opened: false, Reason: "disabled_by_flag"}
	}

	policy := opts.policy
	if !policy.IsValid() {
		policy = core.BrowserOpenNever
	}
	if opts.explicitOpen {
		policy = core.BrowserOpenAlways
	}
	if policy == core.BrowserOpenNever {
		return browserOpenResult{Opened: false, Reason: "policy_never"}
	}

	getenv := opts.env
	if getenv == nil {
		getenv = browserEnvFunc
	}
	headlessFn := opts.isHeadlessFn
	if headlessFn == nil {
		headlessFn = browserHeadlessCheck
	}
	if headless, reason := headlessFn(getenv); headless {
		return browserOpenResult{Opened: false, Reason: "headless:" + reason}
	}

	nowFn := opts.nowFn
	if nowFn == nil {
		nowFn = browserNowFunc
	}
	now := nowFn()
	cooldownDir := opts.cooldownDir
	if cooldownDir == "" {
		cooldownDir = browserCooldownDir()
	}
	cooldown := opts.cooldown
	if cooldown == 0 {
		cooldown = defaultBrowserOpenCooldown
	}

	if policy == core.BrowserOpenWhenNoClient {
		if opts.activeClients > 0 {
			return browserOpenResult{Opened: false, Reason: "active_client_online"}
		}
		if isWithinBrowserCooldown(cooldownDir, cleanURL, cooldown, now) {
			return browserOpenResult{Opened: false, Reason: "cooldown"}
		}
	}

	openFn := opts.openFn
	if openFn == nil {
		openFn = browserOpenFunc
	}
	if err := openFn(cleanURL); err != nil {
		return browserOpenResult{Opened: false, Reason: "open_failed", Err: err}
	}
	recordBrowserOpenTimestamp(cooldownDir, cleanURL, now)
	return browserOpenResult{Opened: true, Reason: "opened"}
}

// isTerminalWriter 判断输出目标是否为交互式 TTY。
func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

// formatTerminalLink 在交互式终端下输出 OSC 8 可点击超链接；
// 在管道/重定向/CI/NO_COLOR 下回退为纯文本 URL，保证脚本和 Agent 日志干净无转义噪音。
func formatTerminalLink(w io.Writer, rawURL, label string) string {
	cleanURL := strings.TrimSpace(rawURL)
	if cleanURL == "" {
		return ""
	}
	getenv := browserEnvFunc
	if getenv == nil {
		getenv = os.Getenv
	}
	if !isTerminalWriter(w) ||
		strings.TrimSpace(getenv("NO_COLOR")) != "" ||
		strings.EqualFold(strings.TrimSpace(getenv("TERM")), "dumb") {
		return cleanURL
	}
	display := strings.TrimSpace(label)
	if display == "" {
		display = cleanURL
	}
	return fmt.Sprintf("\x1b]8;;%s\x1b\\%s\x1b]8;;\x1b\\", cleanURL, display)
}

func emitBrowserOpenOutcome(w io.Writer, rawURL string, res browserOpenResult, explicitOpen bool) {
	if res.Err != nil {
		fmt.Fprintf(w, "note: unable to open browser (%v); open link manually: %s\n", res.Err, formatTerminalLink(w, rawURL, rawURL))
		return
	}
	if explicitOpen && !res.Opened && strings.HasPrefix(res.Reason, "headless:") {
		fmt.Fprintf(w, "note: skipped opening browser (%s); open link manually: %s\n", res.Reason, formatTerminalLink(w, rawURL, rawURL))
	}
}

func runOpen(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("open", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag string
		tokenFlag  string
		configFlag string
		printOnly  bool
	)
	fs.StringVar(&serverFlag, shareFlagSrv, "", "服务端地址")
	fs.StringVar(&tokenFlag, shareFlagTok, "", "鉴权 Token")
	fs.StringVar(&configFlag, shareFlagCfg, "", "配置文件路径")
	fs.BoolVar(&printOnly, "print-only", false, "仅输出工作台/条目直达链接，不尝试拉起本机浏览器")

	normalized := reorderFlagArgs(args, map[string]bool{
		shareFlagSrv: true, shareFlagTok: true, shareFlagCfg: true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	targetURL := strings.TrimRight(client.baseURL, "/") + "/"
	if fs.NArg() > 0 {
		if id := strings.TrimSpace(fs.Arg(0)); id != "" {
			targetURL = client.itemPreviewURL(id)
		}
	}

	if printOnly {
		fmt.Fprintln(ioSet.out, targetURL)
		return nil
	}

	res := maybeOpenBrowser(targetURL, browserOpenOptions{
		explicitOpen: true,
	})
	fmt.Fprintln(ioSet.out, formatTerminalLink(ioSet.out, targetURL, targetURL))
	if res.Err != nil {
		fmt.Fprintf(ioSet.err, "note: unable to open browser (%v); copy/click the URL above\n", res.Err)
	} else if !res.Opened && strings.HasPrefix(res.Reason, "headless:") {
		fmt.Fprintf(ioSet.err, "note: remote/headless session (%s); copy/click the URL above\n", res.Reason)
	}
	return nil
}
