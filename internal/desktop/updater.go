package desktop

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/netproxy"
)

var (
	plistShortVersionRe = regexp.MustCompile(`(<key>CFBundleShortVersionString</key>\s*<string>)([^<]*)(</string>)`)
	plistBundleVerRe    = regexp.MustCompile(`(<key>CFBundleVersion</key>\s*<string>)([^<]*)(</string>)`)
)

// syncMacOSBundleInfoPlist 当可执行文件位于 *.app/Contents/MacOS/ 内时，
// 同步更新同级 Contents/Info.plist 的 CFBundleShortVersionString 与 CFBundleVersion，
// 返回所属 .app 根路径以及是否实际修改了 plist。
func syncMacOSBundleInfoPlist(exePath, newVersion string) (string, bool) {
	ver := strings.TrimSpace(newVersion)
	if ver == "" {
		return "", false
	}
	macosDir := filepath.Dir(filepath.Clean(exePath))
	if filepath.Base(macosDir) != "MacOS" {
		return "", false
	}
	contentsDir := filepath.Dir(macosDir)
	if filepath.Base(contentsDir) != "Contents" {
		return "", false
	}
	appBundle := filepath.Dir(contentsDir)
	if !strings.HasSuffix(strings.ToLower(appBundle), ".app") {
		return "", false
	}
	plistPath := filepath.Join(contentsDir, "Info.plist")
	raw, err := os.ReadFile(plistPath)
	if err != nil {
		return "", false
	}
	escaped := html.EscapeString(ver)
	orig := string(raw)
	updated := plistShortVersionRe.ReplaceAllString(orig, "${1}"+escaped+"${3}")
	updated = plistBundleVerRe.ReplaceAllString(updated, "${1}"+escaped+"${3}")
	if updated == orig {
		return appBundle, false
	}
	tmpPlist := plistPath + ".tmp"
	if err := os.WriteFile(tmpPlist, []byte(updated), 0o600); err != nil { // #nosec G703 -- derived from executable's own .app/Contents/Info.plist
		_ = os.Remove(tmpPlist)
		return appBundle, false
	}
	if err := os.Rename(tmpPlist, plistPath); err != nil {
		_ = os.Remove(tmpPlist)
		return appBundle, false
	}
	return appBundle, true
}

// UpdateStatus 描述桌面端自动更新的生命周期状态。
type UpdateStatus string

const (
	UpdateStatusIdle        UpdateStatus = "idle"
	UpdateStatusChecking    UpdateStatus = "checking"
	UpdateStatusAvailable   UpdateStatus = "available"
	UpdateStatusDownloading UpdateStatus = "downloading"
	UpdateStatusApplying    UpdateStatus = "applying"
	UpdateStatusUpToDate    UpdateStatus = "up_to_date"
	UpdateStatusUnavailable UpdateStatus = "unavailable"
	UpdateStatusError       UpdateStatus = "error"
)

// DesktopReleaseInfo 与服务端 GET /api/desktop/release 响应保持一致，并支持标注 GitHub Releases 来源。
type DesktopReleaseInfo struct {
	Available   bool   `json:"available"`
	Source      string `json:"source,omitempty"` // "server" 或 "github"
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	Version     string `json:"version,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	Size        int64  `json:"size,omitempty"`
	Filename    string `json:"filename,omitempty"`
	PublishedAt string `json:"published_at,omitempty"`
	Notes       string `json:"notes,omitempty"`
	DownloadURL string `json:"download_url,omitempty"`
}

// UpdateState 描述桌面端自更新的实时状态与下载进度。
type UpdateState struct {
	Status          UpdateStatus `json:"status"`
	Source          string       `json:"source,omitempty"`
	CurrentVersion  string       `json:"current_version"`
	CurrentSHA256   string       `json:"current_sha256,omitempty"`
	LatestVersion   string       `json:"latest_version,omitempty"`
	LatestSHA256    string       `json:"latest_sha256,omitempty"`
	Filename        string       `json:"filename,omitempty"`
	Size            int64        `json:"size,omitempty"`
	DownloadedBytes int64        `json:"downloaded_bytes,omitempty"`
	Progress        int          `json:"progress,omitempty"`
	PublishedAt     string       `json:"published_at,omitempty"`
	Notes           string       `json:"notes,omitempty"`
	Error           string       `json:"error,omitempty"`
	LastCheckedAt   string       `json:"last_checked_at,omitempty"`
}

const (
	defaultMinReleaseBinaryBytes int64 = 1 << 20   // 1 MiB 防截断/误下 HTML 页面
	maxExtractedBinaryBytes      int64 = 256 << 20 // 256 MiB 防压缩炸弹
	maxSHA256SumsBytes           int64 = 256 << 10 // 256 KiB
	defaultGitHubReleaseAPIURL         = "https://api.github.com/repos/mudssky/askify/releases/latest"
	releaseSourceGitHub                = "github"
	releaseSourceServer                = "server"
)

// CleanupOldExecutable 在启动时静默清理上一次自更新遗留的 .old / .new / .download.tmp 临时文件。
func CleanupOldExecutable() {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
		exe = resolved
	}
	_ = os.Remove(exe + ".old")
	_ = os.Remove(exe + ".new")
	_ = os.Remove(exe + ".download.tmp")
}

func computeFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func validateBinaryHeader(goos string, header []byte) error {
	if len(header) < 4 {
		return errors.New("下载文件过短，不是有效的可执行程序")
	}
	switch goos {
	case "windows":
		if header[0] != 'M' || header[1] != 'Z' {
			return errors.New("下载文件不是有效的 Windows PE 可执行程序（缺少 MZ 头）")
		}
	case "linux":
		if header[0] != 0x7f || header[1] != 'E' || header[2] != 'L' || header[3] != 'F' {
			return errors.New("下载文件不是有效的 Linux ELF 可执行程序")
		}
	case "darwin":
		isMachO := (header[0] == 0xcf && header[1] == 0xfa && header[2] == 0xed && header[3] == 0xfe) ||
			(header[0] == 0xfe && header[1] == 0xed && header[2] == 0xfa && header[3] == 0xcf) ||
			(header[0] == 0xca && header[1] == 0xfe && header[2] == 0xba && header[3] == 0xbe) ||
			(header[0] == 0xbe && header[1] == 0xba && header[2] == 0xfe && header[3] == 0xca)
		if !isMachO {
			return errors.New("下载文件不是有效的 macOS Mach-O 可执行程序")
		}
	}
	return nil
}

func stripWaitPIDArgs(args []string) []string {
	return stripRestartArgs(args, false)
}

func stripRestartArgs(args []string, stripMinimized bool) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--wait-pid" || a == "-wait-pid" {
			i++ // 跳过紧随其后的 pid 值
			continue
		}
		if strings.HasPrefix(a, "--wait-pid=") || strings.HasPrefix(a, "-wait-pid=") {
			continue
		}
		if stripMinimized && (a == "--minimized" || a == "-minimized" ||
			strings.HasPrefix(a, "--minimized=") || strings.HasPrefix(a, "-minimized=")) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// SendLocalNotification 绕过远端弹窗路由与勿扰策略，向当前系统发送桌面端自身的状态反馈通知
// （如手动在托盘检查更新、更新失败或重启失败，确保 WebView 黑屏时仍有清晰反馈）。
func (c *Controller) SendLocalNotification(id, title, body string) {
	if c == nil {
		return
	}
	c.mu.RLock()
	cb := c.onNotify
	c.mu.RUnlock()
	if cb == nil {
		return
	}
	cb(NotificationEvent{
		ID:    strings.TrimSpace(id),
		Title: strings.TrimSpace(title),
		Body:  strings.TrimSpace(body),
	})
}

// RestartSelf 拉起一个带 --wait-pid 的新桌面进程并请求当前进程优雅退出（用于托盘一键重启与黑屏恢复）。
func (c *Controller) RestartSelf() error {
	if c == nil {
		return errors.New("desktop controller is nil")
	}
	c.mu.RLock()
	exePath := strings.TrimSpace(c.selfExePath)
	spawnFn := c.spawnRestart
	restartFn := c.onRequestRestart
	c.mu.RUnlock()

	if exePath == "" {
		detected, err := os.Executable()
		if err != nil || strings.TrimSpace(detected) == "" {
			return fmt.Errorf("无法定位当前桌面端可执行文件路径: %w", err)
		}
		if resolved, rErr := filepath.EvalSymlinks(detected); rErr == nil && resolved != "" {
			detected = resolved
		}
		exePath = detected
	}

	launchArgs := append(stripRestartArgs(os.Args[1:], true), "--wait-pid", strconv.Itoa(os.Getpid()))
	if err := c.launchSelfProcess(exePath, launchArgs, spawnFn); err != nil {
		return fmt.Errorf("拉起新进程失败: %w", err)
	}
	if restartFn != nil {
		time.AfterFunc(150*time.Millisecond, func() {
			restartFn()
		})
	}
	return nil
}

func (c *Controller) launchSelfProcess(exePath string, launchArgs []string, spawnFn func(string, []string) error) error {
	if spawnFn != nil {
		return spawnFn(exePath, launchArgs)
	}
	cmd := exec.Command(exePath, launchArgs...)
	cmd.Dir = filepath.Dir(exePath)
	hideCommandWindow(cmd)
	return cmd.Start()
}

func (c *Controller) initSelfBinaryInfo() {
	exe := strings.TrimSpace(c.selfExePath)
	if exe == "" {
		if detected, err := os.Executable(); err == nil && detected != "" {
			if resolved, rErr := filepath.EvalSymlinks(detected); rErr == nil && resolved != "" {
				detected = resolved
			}
			exe = detected
		}
	}
	c.selfExePath = exe
	if c.selfOS == "" {
		c.selfOS = runtime.GOOS
	}
	if c.selfArch == "" {
		c.selfArch = runtime.GOARCH
	}
	if c.minReleaseBytes <= 0 {
		c.minReleaseBytes = defaultMinReleaseBinaryBytes
	}
	if exe != "" && c.selfSHA256 == "" {
		if sum, err := computeFileSHA256(exe); err == nil {
			c.selfSHA256 = sum
		}
	}
	c.updateState = UpdateState{
		Status:         UpdateStatusIdle,
		CurrentVersion: c.version,
		CurrentSHA256:  c.selfSHA256,
	}
}

func (c *Controller) setUpdateState(st UpdateState) {
	c.mu.Lock()
	c.updateState = st
	c.mu.Unlock()
	c.emitStateChange()
}

func isValidSHA256Hex(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 64 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			continue
		}
		return false
	}
	return true
}

func parseSemVer(raw string) (major, minor, patch int, prerelease string, ok bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	if s == "" {
		return 0, 0, 0, "", false
	}
	corePart := s
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		corePart = s[:idx]
		prerelease = s[idx+1:]
	}
	parts := strings.Split(corePart, ".")
	if len(parts) != 3 {
		return 0, 0, 0, "", false
	}
	maj, err1 := strconv.Atoi(parts[0])
	mnr, err2 := strconv.Atoi(parts[1])
	pat, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || maj < 0 || mnr < 0 || pat < 0 {
		return 0, 0, 0, "", false
	}
	return maj, mnr, pat, prerelease, true
}

// compareSemVer 比较两个 SemVer 字符串（a > b 返回 1，a < b 返回 -1，相等返回 0）。
// 当主次修订号一致时，正式版高于预发布版（如 0.7.0 > 0.7.0-dev）。
func compareSemVer(a, b string) (int, bool) {
	aMaj, aMin, aPat, aPre, okA := parseSemVer(a)
	bMaj, bMin, bPat, bPre, okB := parseSemVer(b)
	if !okA || !okB {
		return 0, false
	}
	if aMaj != bMaj {
		if aMaj > bMaj {
			return 1, true
		}
		return -1, true
	}
	if aMin != bMin {
		if aMin > bMin {
			return 1, true
		}
		return -1, true
	}
	if aPat != bPat {
		if aPat > bPat {
			return 1, true
		}
		return -1, true
	}
	switch {
	case aPre == "" && bPre == "":
		return 0, true
	case aPre == "":
		return 1, true
	case bPre == "":
		return -1, true
	default:
		return strings.Compare(aPre, bPre), true
	}
}

func isArchiveFilename(filename string) bool {
	lower := strings.ToLower(strings.TrimSpace(filename))
	return strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".zip")
}

func isReleaseNewer(rel DesktopReleaseInfo, curVer, curSHA string) bool {
	relSHA := strings.ToLower(strings.TrimSpace(rel.SHA256))
	if curSHA != "" && relSHA != "" && strings.EqualFold(curSHA, relSHA) {
		return false
	}
	if rel.Source == releaseSourceGitHub || (isArchiveFilename(rel.Filename) && strings.TrimSpace(rel.Version) != "") {
		if cmp, ok := compareSemVer(rel.Version, curVer); ok {
			return cmp > 0
		}
		relVer := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(rel.Version), "v"), "V")
		curNorm := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(curVer), "v"), "V")
		return relVer != "" && !strings.EqualFold(relVer, curNorm)
	}
	return true
}

func githubDesktopAssetCandidates(goos, goarch string) []string {
	prefix := fmt.Sprintf("%s%s-%s", core.DesktopBinaryPrefix, goos, goarch)
	switch goos {
	case "windows":
		// 优先下载标准化命名的 *-portable.zip（兼作免安装绿色版与省流自更新包，较裸 exe 省 ~60% 流量），
		// 同时无缝向后兼容历史 Release 的 .zip 与裸 .exe。
		return []string{prefix + "-portable.zip", prefix + ".zip", prefix + ".exe"}
	case "darwin":
		return []string{prefix + ".app.tar.gz", prefix}
	default:
		return []string{prefix}
	}
}

func parseSHA256Sums(content, filename string) string {
	target := strings.TrimSpace(filename)
	for line := range strings.SplitSeq(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(strings.TrimSpace(fields[0]))
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		name = strings.TrimPrefix(name, "./")
		if name == target && isValidSHA256Hex(sum) {
			return sum
		}
	}
	return ""
}

func summarizeReleaseNotes(body string) string {
	var kept []string
	for raw := range strings.SplitSeq(body, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "<!--") || strings.HasPrefix(line, "---") {
			continue
		}
		line = strings.TrimLeft(line, "#*- ")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		kept = append(kept, line)
		if len(kept) >= 2 {
			break
		}
	}
	summary := strings.Join(kept, " · ")
	runes := []rune(summary)
	if len(runes) > 220 {
		return string(runes[:217]) + "..."
	}
	return summary
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}

type githubReleasePayload struct {
	TagName     string               `json:"tag_name"`
	Name        string               `json:"name"`
	Body        string               `json:"body"`
	PublishedAt string               `json:"published_at"`
	Draft       bool                 `json:"draft"`
	Prerelease  bool                 `json:"prerelease"`
	Assets      []githubReleaseAsset `json:"assets"`
}

func fetchServerDesktopRelease(ctx context.Context, targetURL, token, goos, goarch string) (DesktopReleaseInfo, error) {
	reqURL := fmt.Sprintf(
		"%s/api/desktop/release?os=%s&arch=%s",
		strings.TrimRight(targetURL, "/"),
		url.QueryEscape(goos),
		url.QueryEscape(goarch),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, http.NoBody)
	if err != nil {
		return DesktopReleaseInfo{}, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := netproxy.NewHTTPClient(12 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return DesktopReleaseInfo{}, fmt.Errorf("检查服务端更新失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return DesktopReleaseInfo{Available: false, Source: releaseSourceServer, OS: goos, Arch: goarch}, nil
	}
	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return DesktopReleaseInfo{}, fmt.Errorf("检查服务端更新返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
	}

	var rel DesktopReleaseInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return DesktopReleaseInfo{}, fmt.Errorf("解析服务端更新清单失败: %w", err)
	}
	rel.Source = releaseSourceServer
	if !rel.Available || strings.TrimSpace(rel.DownloadURL) == "" || !isValidSHA256Hex(rel.SHA256) {
		rel.Available = false
		return rel, nil
	}
	rel.SHA256 = strings.ToLower(strings.TrimSpace(rel.SHA256))
	return rel, nil
}

func matchGitHubDesktopAsset(assets []githubReleaseAsset, goos, goarch string) (matched, sumsAsset *githubReleaseAsset) {
	for i := range assets {
		if assets[i].Name == "SHA256SUMS.txt" {
			sumsAsset = &assets[i]
			break
		}
	}
	for _, want := range githubDesktopAssetCandidates(goos, goarch) {
		for i := range assets {
			if assets[i].Name == want {
				return &assets[i], sumsAsset
			}
		}
	}
	return nil, sumsAsset
}

func resolveGitHubAssetSHA256(ctx context.Context, client *http.Client, ua string, matched, sumsAsset *githubReleaseAsset) (string, error) {
	if rawDigest := strings.TrimSpace(matched.Digest); strings.HasPrefix(strings.ToLower(rawDigest), "sha256:") {
		cand := strings.ToLower(strings.TrimSpace(rawDigest[len("sha256:"):]))
		if isValidSHA256Hex(cand) {
			return cand, nil
		}
	}
	if sumsAsset == nil || strings.TrimSpace(sumsAsset.BrowserDownloadURL) == "" {
		return "", fmt.Errorf("GitHub Release 缺少有效的 SHA-256 校验值（%s）", matched.Name)
	}
	sumReq, err := http.NewRequestWithContext(ctx, http.MethodGet, sumsAsset.BrowserDownloadURL, http.NoBody)
	if err != nil {
		return "", fmt.Errorf("构造 SHA256SUMS 请求失败: %w", err)
	}
	sumReq.Header.Set("User-Agent", ua)
	sumResp, err := client.Do(sumReq)
	if err != nil {
		return "", fmt.Errorf("下载 SHA256SUMS.txt 失败: %w", err)
	}
	sumBody, _ := io.ReadAll(io.LimitReader(sumResp.Body, maxSHA256SumsBytes))
	_ = sumResp.Body.Close()
	if sumResp.StatusCode == http.StatusOK {
		if sha := parseSHA256Sums(string(sumBody), matched.Name); isValidSHA256Hex(sha) {
			return sha, nil
		}
	}
	return "", fmt.Errorf("GitHub Release 缺少有效的 SHA-256 校验值（%s）", matched.Name)
}

func fetchGitHubDesktopRelease(ctx context.Context, apiURL, curVer, goos, goarch string) (DesktopReleaseInfo, error) {
	endpoint := strings.TrimSpace(apiURL)
	if endpoint == "" {
		endpoint = defaultGitHubReleaseAPIURL
	}
	uaVer := strings.TrimSpace(curVer)
	if uaVer == "" {
		uaVer = "dev"
	}
	ua := "askify-desktop/" + uaVer

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return DesktopReleaseInfo{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", ua)

	client := netproxy.NewHTTPClient(12 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return DesktopReleaseInfo{}, fmt.Errorf("检查 GitHub Releases 更新失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return DesktopReleaseInfo{Available: false, Source: releaseSourceGitHub, OS: goos, Arch: goarch}, nil
	}
	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return DesktopReleaseInfo{}, fmt.Errorf("GitHub Releases API 返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
	}

	var payload githubReleasePayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&payload); err != nil {
		return DesktopReleaseInfo{}, fmt.Errorf("解析 GitHub Release 元数据失败: %w", err)
	}
	if payload.Draft {
		return DesktopReleaseInfo{Available: false, Source: releaseSourceGitHub, OS: goos, Arch: goarch}, nil
	}

	matched, sumsAsset := matchGitHubDesktopAsset(payload.Assets, goos, goarch)
	if matched == nil || strings.TrimSpace(matched.BrowserDownloadURL) == "" {
		return DesktopReleaseInfo{Available: false, Source: releaseSourceGitHub, OS: goos, Arch: goarch}, nil
	}
	sha, err := resolveGitHubAssetSHA256(ctx, client, ua, matched, sumsAsset)
	if err != nil {
		return DesktopReleaseInfo{}, err
	}

	version := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(payload.TagName), "v"), "V")
	if version == "" {
		version = strings.TrimSpace(payload.Name)
	}
	return DesktopReleaseInfo{
		Available:   true,
		Source:      releaseSourceGitHub,
		OS:          goos,
		Arch:        goarch,
		Version:     version,
		SHA256:      sha,
		Size:        matched.Size,
		Filename:    matched.Name,
		PublishedAt: strings.TrimSpace(payload.PublishedAt),
		Notes:       summarizeReleaseNotes(payload.Body),
		DownloadURL: strings.TrimSpace(matched.BrowserDownloadURL),
	}, nil
}

func isMatchingMacOSAppBinary(tarEntryName, exePath string) bool {
	cleaned := path.Clean(strings.ReplaceAll(strings.TrimSpace(tarEntryName), "\\", "/"))
	cleaned = strings.TrimPrefix(cleaned, "./")
	if cleaned == "" || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "..") {
		return false
	}
	parts := strings.Split(cleaned, "/")
	if len(parts) < 4 {
		return false
	}
	appDir := parts[len(parts)-4]
	contentsDir := parts[len(parts)-3]
	macosDir := parts[len(parts)-2]
	binName := parts[len(parts)-1]
	if !strings.HasSuffix(strings.ToLower(appDir), ".app") || contentsDir != "Contents" || macosDir != "MacOS" {
		return false
	}
	wantBase := filepath.Base(strings.TrimSpace(exePath))
	return strings.EqualFold(binName, "Askify") || (wantBase != "" && strings.EqualFold(binName, wantBase))
}

func writeExtractedBinary(src io.Reader, outPath, goos string, minBytes int64) (int64, error) {
	outFile, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, fmt.Errorf("创建解压后的临时程序失败: %w", err)
	}
	var header [8]byte
	headerLen := 0
	var written int64
	buf := make([]byte, 64*1024)
	limited := io.LimitReader(src, maxExtractedBinaryBytes+1)
	for {
		n, rErr := limited.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if headerLen < len(header) {
				headerLen += copy(header[headerLen:], chunk)
			}
			if _, wErr := outFile.Write(chunk); wErr != nil {
				_ = outFile.Close()
				return 0, fmt.Errorf("写入解压后的程序失败: %w", wErr)
			}
			written += int64(n)
			if written > maxExtractedBinaryBytes {
				_ = outFile.Close()
				return 0, errors.New("解压后的程序体积超出安全上限，已取消替换")
			}
		}
		if errors.Is(rErr, io.EOF) {
			break
		}
		if rErr != nil {
			_ = outFile.Close()
			return 0, fmt.Errorf("读取归档内程序流失败: %w", rErr)
		}
	}
	if err := outFile.Sync(); err != nil {
		_ = outFile.Close()
		return 0, fmt.Errorf("落盘解压后的程序失败: %w", err)
	}
	if err := outFile.Close(); err != nil {
		return 0, fmt.Errorf("关闭解压后的程序失败: %w", err)
	}
	if written < minBytes {
		return 0, fmt.Errorf("解压后的程序体积异常（仅 %d 字节），已取消替换", written)
	}
	if err := validateBinaryHeader(goos, header[:headerLen]); err != nil {
		return 0, err
	}
	return written, nil
}

func extractMacOSAppBinary(archivePath, outPath, exePath, goos string, minBytes int64) (int64, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return 0, fmt.Errorf("打开更新压缩包失败: %w", err)
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return 0, fmt.Errorf("解压 gzip 更新包失败: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("读取 tar 更新包失败: %w", err)
		}
		if hdr.Typeflag == tar.TypeReg && isMatchingMacOSAppBinary(hdr.Name, exePath) {
			return writeExtractedBinary(tr, outPath, goos, minBytes)
		}
	}
	return 0, errors.New("更新压缩包内未找到 Askify.app/Contents/MacOS/Askify 可执行程序")
}

func isMatchingWindowsZipBinary(entryName, exePath string) bool {
	cleaned := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(entryName), "\\", "/"), "/")
	if cleaned == "" || strings.HasSuffix(cleaned, "/") || strings.Contains(cleaned, "..") {
		return false
	}
	base := filepath.Base(cleaned)
	if !strings.HasSuffix(strings.ToLower(base), ".exe") {
		return false
	}
	wantBase := filepath.Base(strings.TrimSpace(exePath))
	if wantBase != "" && strings.EqualFold(base, wantBase) {
		return true
	}
	return strings.HasPrefix(strings.ToLower(base), strings.ToLower(core.DesktopBinaryPrefix))
}

func extractWindowsZipBinary(archivePath, outPath, exePath, goos string, minBytes int64) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("打开 zip 更新包失败: %w", err)
	}
	defer zr.Close()

	// 优先匹配精确/标准命名 .exe；若仅包含单个 .exe 条目亦安全兜底
	var fallback *zip.File
	var matched *zip.File
	exeCount := 0
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		cleaned := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(f.Name), "\\", "/"), "/")
		if cleaned == "" || strings.Contains(cleaned, "..") {
			continue
		}
		if strings.HasSuffix(strings.ToLower(filepath.Base(cleaned)), ".exe") {
			exeCount++
			if fallback == nil {
				fallback = f
			}
		}
		if isMatchingWindowsZipBinary(f.Name, exePath) {
			matched = f
			break
		}
	}
	if matched == nil && exeCount == 1 {
		matched = fallback
	}
	if matched == nil {
		return errors.New("zip 更新包内未找到有效的 Windows 可执行程序 (.exe)")
	}
	rc, err := matched.Open()
	if err != nil {
		return fmt.Errorf("读取 zip 内可执行程序失败: %w", err)
	}
	defer rc.Close()
	_, err = writeExtractedBinary(rc, outPath, goos, minBytes)
	return err
}

// CheckForUpdate 按配置的更新源（auto / github / server）查询适用于本机 OS/Arch 的最新桌面端产物。
func (c *Controller) CheckForUpdate(ctx context.Context) (UpdateState, error) {
	targetURL, token, _, _, connected := c.activeUpstream()
	c.mu.RLock()
	prev := c.updateState
	goos := c.selfOS
	goarch := c.selfArch
	curVer := c.version
	curSHA := c.selfSHA256
	updateSource := c.cfg.Desktop.EffectiveUpdateSource()
	ghAPIURL := c.githubReleaseAPIURL
	c.mu.RUnlock()

	if prev.Status == UpdateStatusDownloading || prev.Status == UpdateStatusApplying {
		return prev, nil
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	if updateSource == core.UpdateSourceServer && (!connected || strings.TrimSpace(targetURL) == "") {
		st := UpdateState{
			Status:         UpdateStatusUnavailable,
			Source:         releaseSourceServer,
			CurrentVersion: curVer,
			CurrentSHA256:  curSHA,
			LastCheckedAt:  nowStr,
			Error:          "尚未连接到上游服务端，无法检查更新",
		}
		c.setUpdateState(st)
		return st, errors.New(st.Error)
	}

	c.setUpdateState(UpdateState{
		Status:         UpdateStatusChecking,
		Source:         prev.Source,
		CurrentVersion: curVer,
		CurrentSHA256:  curSHA,
		LatestVersion:  prev.LatestVersion,
		LatestSHA256:   prev.LatestSHA256,
		PublishedAt:    prev.PublishedAt,
		Notes:          prev.Notes,
		LastCheckedAt:  prev.LastCheckedAt,
	})

	var rel DesktopReleaseInfo
	var checkErr error

	switch updateSource {
	case core.UpdateSourceServer:
		rel, checkErr = fetchServerDesktopRelease(ctx, targetURL, token, goos, goarch)
	case core.UpdateSourceGitHub:
		rel, checkErr = fetchGitHubDesktopRelease(ctx, ghAPIURL, curVer, goos, goarch)
	default: // core.UpdateSourceAuto：自托管服务端优先，无包或单机模式自动回落 GitHub Releases
		var srvErr error
		if connected && strings.TrimSpace(targetURL) != "" {
			rel, srvErr = fetchServerDesktopRelease(ctx, targetURL, token, goos, goarch)
		}
		if srvErr != nil || !rel.Available {
			ghRel, ghErr := fetchGitHubDesktopRelease(ctx, ghAPIURL, curVer, goos, goarch)
			if ghErr == nil {
				rel = ghRel
				checkErr = nil
			} else {
				checkErr = ghErr
			}
		}
	}

	if checkErr != nil {
		st := UpdateState{
			Status:         UpdateStatusError,
			CurrentVersion: curVer,
			CurrentSHA256:  curSHA,
			LastCheckedAt:  nowStr,
			Error:          checkErr.Error(),
		}
		c.setUpdateState(st)
		return st, checkErr
	}

	if !rel.Available || strings.TrimSpace(rel.DownloadURL) == "" || !isValidSHA256Hex(rel.SHA256) {
		st := UpdateState{
			Status:         UpdateStatusUnavailable,
			Source:         rel.Source,
			CurrentVersion: curVer,
			CurrentSHA256:  curSHA,
			LastCheckedAt:  nowStr,
		}
		c.setUpdateState(st)
		return st, nil
	}

	relSHA := strings.ToLower(strings.TrimSpace(rel.SHA256))
	status := UpdateStatusUpToDate
	if isReleaseNewer(rel, curVer, curSHA) {
		status = UpdateStatusAvailable
	}

	st := UpdateState{
		Status:         status,
		Source:         rel.Source,
		CurrentVersion: curVer,
		CurrentSHA256:  curSHA,
		LatestVersion:  rel.Version,
		LatestSHA256:   relSHA,
		Filename:       rel.Filename,
		Size:           rel.Size,
		PublishedAt:    rel.PublishedAt,
		Notes:          rel.Notes,
		LastCheckedAt:  nowStr,
	}
	c.mu.Lock()
	relCopy := rel
	c.latestRelease = &relCopy
	c.updateState = st
	c.mu.Unlock()
	c.emitStateChange()
	return st, nil
}

// StartApplyUpdate 异步启动下载、SHA-256 校验、原子替换可执行文件与重启流程。
func (c *Controller) StartApplyUpdate() (UpdateState, error) {
	c.mu.Lock()
	cur := c.updateState
	if cur.Status == UpdateStatusDownloading || cur.Status == UpdateStatusApplying {
		c.mu.Unlock()
		return cur, nil
	}
	c.mu.Unlock()

	if cur.Status != UpdateStatusAvailable {
		checkCtx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		st, err := c.CheckForUpdate(checkCtx)
		cancel()
		if err != nil {
			return st, err
		}
		if st.Status != UpdateStatusAvailable {
			return st, fmt.Errorf("当前没有可安装的桌面端更新（状态：%s）", st.Status)
		}
		cur = st
	}

	// 立即切到 downloading 态，方便前端开始轮询进度条
	cur.Status = UpdateStatusDownloading
	cur.DownloadedBytes = 0
	cur.Progress = 0
	cur.Error = ""
	c.setUpdateState(cur)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		_ = c.applyUpdateSync(ctx)
	}()

	return cur, nil
}

func (c *Controller) applyUpdateSync(ctx context.Context) error {
	targetURL, token, _, _, connected := c.activeUpstream()
	c.mu.RLock()
	rel := c.latestRelease
	exePath := c.selfExePath
	goos := c.selfOS
	minBytes := c.minReleaseBytes
	spawnFn := c.spawnRestart
	restartFn := c.onRequestRestart
	baseState := c.updateState
	c.mu.RUnlock()

	fail := func(err error) error {
		st := baseState
		st.Status = UpdateStatusError
		st.Error = err.Error()
		c.setUpdateState(st)
		c.SendLocalNotification("askify-update-error", "askify 更新失败", err.Error())
		return err
	}

	if rel == nil || !rel.Available || rel.DownloadURL == "" {
		return fail(errors.New("未找到可用的桌面端更新包"))
	}
	isGitHub := rel.Source == releaseSourceGitHub
	if !isGitHub && (!connected || targetURL == "") {
		return fail(errors.New("尚未连接到上游服务端"))
	}
	if strings.TrimSpace(exePath) == "" {
		return fail(errors.New("无法定位当前桌面端可执行文件路径"))
	}

	dlURL := strings.TrimSpace(rel.DownloadURL)
	if !strings.HasPrefix(dlURL, "http://") && !strings.HasPrefix(dlURL, "https://") {
		if isGitHub {
			return fail(errors.New("GitHub Release 下载地址无效"))
		}
		if !strings.HasPrefix(dlURL, "/") {
			dlURL = "/" + dlURL
		}
		dlURL = strings.TrimRight(targetURL, "/") + dlURL
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, http.NoBody)
	if err != nil {
		return fail(fmt.Errorf("构造下载请求失败: %w", err))
	}
	// 仅向已绑定的自托管服务端携带 Bearer Token，绝不向 GitHub 等第三方主机外泄凭据。
	if !isGitHub && token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if isGitHub {
		req.Header.Set("User-Agent", "askify-desktop/"+strings.TrimSpace(baseState.CurrentVersion))
	}

	client := netproxy.NewHTTPClient(5 * time.Minute)
	resp, err := client.Do(req)
	if err != nil {
		return fail(fmt.Errorf("下载更新包失败: %w", err))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fail(fmt.Errorf("下载更新包返回 HTTP %d", resp.StatusCode))
	}

	lowerName := strings.ToLower(strings.TrimSpace(rel.Filename))
	isTarGz := strings.HasSuffix(lowerName, ".tar.gz")
	isZip := strings.HasSuffix(lowerName, ".zip")
	isArchive := isTarGz || isZip
	tmpPath := exePath + ".new"
	downloadPath := tmpPath
	if isArchive {
		downloadPath = exePath + ".download.tmp"
	}
	_ = os.Remove(tmpPath)
	if isArchive {
		_ = os.Remove(downloadPath)
	}
	outFile, err := os.OpenFile(downloadPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fail(fmt.Errorf("创建临时更新文件失败（请确认程序目录可写）: %w", err))
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
		if isArchive {
			_ = os.Remove(downloadPath)
		}
	}()

	totalSize := rel.Size
	if totalSize <= 0 && resp.ContentLength > 0 {
		totalSize = resp.ContentLength
	}

	hasher := sha256.New()
	var written int64
	var header [8]byte
	headerLen := 0
	buf := make([]byte, 64*1024)
	lastEmit := time.Now()
	lastPct := -1

	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if headerLen < len(header) {
				copied := copy(header[headerLen:], chunk)
				headerLen += copied
			}
			if _, wErr := outFile.Write(chunk); wErr != nil {
				_ = outFile.Close()
				return fail(fmt.Errorf("写入更新文件失败: %w", wErr))
			}
			_, _ = hasher.Write(chunk)
			written += int64(n)

			pct := 0
			if totalSize > 0 {
				pct = int((written * 100) / totalSize)
				if pct > 100 {
					pct = 100
				}
			}
			if pct != lastPct && (time.Since(lastEmit) >= 120*time.Millisecond || pct == 100) {
				lastPct = pct
				lastEmit = time.Now()
				st := baseState
				st.Status = UpdateStatusDownloading
				st.Size = totalSize
				st.DownloadedBytes = written
				st.Progress = pct
				c.setUpdateState(st)
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			_ = outFile.Close()
			return fail(fmt.Errorf("读取更新流中断: %w", rErr))
		}
	}
	if err := outFile.Sync(); err != nil {
		_ = outFile.Close()
		return fail(fmt.Errorf("落盘更新文件失败: %w", err))
	}
	if err := outFile.Close(); err != nil {
		return fail(fmt.Errorf("关闭更新文件失败: %w", err))
	}

	if written < minBytes {
		return fail(fmt.Errorf("下载文件体积异常（仅 %d 字节），已取消替换", written))
	}
	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actualSHA, strings.TrimSpace(rel.SHA256)) {
		return fail(fmt.Errorf("SHA-256 校验失败：期望 %s，实际 %s", rel.SHA256[:12], actualSHA[:12]))
	}
	switch {
	case isTarGz:
		if _, err := extractMacOSAppBinary(downloadPath, tmpPath, exePath, goos, minBytes); err != nil {
			return fail(err)
		}
	case isZip:
		if err := extractWindowsZipBinary(downloadPath, tmpPath, exePath, goos, minBytes); err != nil {
			return fail(err)
		}
	default:
		if err := validateBinaryHeader(goos, header[:headerLen]); err != nil {
			return fail(err)
		}
	}

	if runtime.GOOS != "windows" {
		_ = os.Chmod(tmpPath, 0o755)
	}

	applyingState := baseState
	applyingState.Status = UpdateStatusApplying
	applyingState.Size = written
	applyingState.DownloadedBytes = written
	applyingState.Progress = 100
	c.setUpdateState(applyingState)

	oldPath := exePath + ".old"
	_ = os.Remove(oldPath)
	if err := os.Rename(exePath, oldPath); err != nil {
		return fail(fmt.Errorf("备份当前程序失败（请检查目录权限或杀毒软件占用）: %w", err))
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		// 立即回滚旧程序，保证桌面端绝不损坏
		_ = os.Rename(oldPath, exePath)
		return fail(fmt.Errorf("替换新版程序失败，已自动回滚: %w", err))
	}
	cleanupTmp = false

	// macOS .app bundle 内自更新后同步刷新 Info.plist 版本号（并刷新 ad-hoc 签名），
	// 避免菜单栏「关于」与 Finder 简介继续显示旧版 CFBundleShortVersionString。
	if runtime.GOOS == "darwin" {
		if appBundle, updated := syncMacOSBundleInfoPlist(exePath, rel.Version); updated {
			signCtx, signCancel := context.WithTimeout(ctx, 15*time.Second)
			_ = exec.CommandContext(signCtx, "codesign", "--force", "--deep", "--sign", "-", appBundle).Run()
			signCancel()
		}
	}

	launchArgs := append(stripWaitPIDArgs(os.Args[1:]), "--wait-pid", strconv.Itoa(os.Getpid()))
	if err := c.launchSelfProcess(exePath, launchArgs, spawnFn); err != nil {
		// 新文件已就位，但拉起失败时提示手动重启
		return fail(fmt.Errorf("已替换为新版文件，但自动拉起失败（请手动重新打开程序）: %w", err))
	}

	// 留出极短缓冲让状态轮询拿到 applying=100%，随后退出当前旧进程
	if restartFn != nil {
		time.AfterFunc(300*time.Millisecond, func() {
			restartFn()
		})
	}
	return nil
}

const (
	autoUpdateInterval  = 30 * time.Minute
	autoUpdateProbeTick = 1 * time.Minute
)

// isUpdateCheckDue 按墙钟时间（而非易受系统休眠暂停影响的单调时钟）判断后台检查是否到期。
func isUpdateCheckDue(lastCheckedAt string, now time.Time) bool {
	ts := strings.TrimSpace(lastCheckedAt)
	if ts == "" {
		return true
	}
	parsed, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return true
	}
	return now.UTC().Sub(parsed.UTC()) >= autoUpdateInterval
}

func (c *Controller) startAutoUpdateLoop() {
	c.mu.Lock()
	if c.updateLoopStop != nil {
		c.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	c.updateLoopStop = stopCh
	c.mu.Unlock()

	go func() {
		initialTimer := time.NewTimer(8 * time.Second)
		defer initialTimer.Stop()

		select {
		case <-stopCh:
			return
		case <-initialTimer.C:
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			_, _ = c.CheckForUpdate(ctx)
			cancel()
		}

		// 每分钟比对一次墙钟时间，避免 Windows/macOS 休眠唤醒后 30 分钟单调定时器停滞。
		ticker := time.NewTicker(autoUpdateProbeTick)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				c.mu.RLock()
				lastChecked := c.updateState.LastCheckedAt
				st := c.updateState.Status
				c.mu.RUnlock()
				if st == UpdateStatusChecking || st == UpdateStatusDownloading || st == UpdateStatusApplying {
					continue
				}
				if !isUpdateCheckDue(lastChecked, time.Now()) {
					continue
				}
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				_, _ = c.CheckForUpdate(ctx)
				cancel()
			}
		}
	}()
}

func (c *Controller) stopAutoUpdateLoop() {
	c.mu.Lock()
	stopCh := c.updateLoopStop
	c.updateLoopStop = nil
	c.mu.Unlock()
	if stopCh != nil {
		close(stopCh)
	}
}
