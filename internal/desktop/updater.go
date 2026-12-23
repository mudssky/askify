package desktop

import (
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
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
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

// DesktopReleaseInfo 与服务端 GET /api/desktop/release 响应保持一致。
type DesktopReleaseInfo struct {
	Available   bool   `json:"available"`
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

const defaultMinReleaseBinaryBytes int64 = 1 << 20 // 1 MiB 防截断/误下 HTML 页面

// CleanupOldExecutable 在启动时静默清理上一次自更新遗留的 .old / .new 临时文件。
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

// CheckForUpdate 向当前已连接的上游控制面查询适用于本机 OS/Arch 的最新桌面端产物。
func (c *Controller) CheckForUpdate(ctx context.Context) (UpdateState, error) {
	targetURL, token, _, _, connected := c.activeUpstream()
	c.mu.RLock()
	prev := c.updateState
	goos := c.selfOS
	goarch := c.selfArch
	curVer := c.version
	curSHA := c.selfSHA256
	c.mu.RUnlock()

	if prev.Status == UpdateStatusDownloading || prev.Status == UpdateStatusApplying {
		return prev, nil
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	if !connected || strings.TrimSpace(targetURL) == "" {
		st := UpdateState{
			Status:         UpdateStatusUnavailable,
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
		CurrentVersion: curVer,
		CurrentSHA256:  curSHA,
		LatestVersion:  prev.LatestVersion,
		LatestSHA256:   prev.LatestSHA256,
		PublishedAt:    prev.PublishedAt,
		Notes:          prev.Notes,
		LastCheckedAt:  prev.LastCheckedAt,
	})

	reqURL := fmt.Sprintf(
		"%s/api/desktop/release?os=%s&arch=%s",
		strings.TrimRight(targetURL, "/"),
		url.QueryEscape(goos),
		url.QueryEscape(goarch),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		st := UpdateState{
			Status:         UpdateStatusError,
			CurrentVersion: curVer,
			CurrentSHA256:  curSHA,
			LastCheckedAt:  nowStr,
			Error:          err.Error(),
		}
		c.setUpdateState(st)
		return st, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		st := UpdateState{
			Status:         UpdateStatusError,
			CurrentVersion: curVer,
			CurrentSHA256:  curSHA,
			LastCheckedAt:  nowStr,
			Error:          fmt.Sprintf("检查更新失败: %v", err),
		}
		c.setUpdateState(st)
		return st, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		st := UpdateState{
			Status:         UpdateStatusUnavailable,
			CurrentVersion: curVer,
			CurrentSHA256:  curSHA,
			LastCheckedAt:  nowStr,
			Error:          "服务端暂未启用桌面端发布分发接口",
		}
		c.setUpdateState(st)
		return st, nil
	}
	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := fmt.Sprintf("检查更新返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
		st := UpdateState{
			Status:         UpdateStatusError,
			CurrentVersion: curVer,
			CurrentSHA256:  curSHA,
			LastCheckedAt:  nowStr,
			Error:          msg,
		}
		c.setUpdateState(st)
		return st, errors.New(msg)
	}

	var rel DesktopReleaseInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		st := UpdateState{
			Status:         UpdateStatusError,
			CurrentVersion: curVer,
			CurrentSHA256:  curSHA,
			LastCheckedAt:  nowStr,
			Error:          fmt.Sprintf("解析更新清单失败: %v", err),
		}
		c.setUpdateState(st)
		return st, err
	}

	if !rel.Available || strings.TrimSpace(rel.DownloadURL) == "" || len(strings.TrimSpace(rel.SHA256)) != 64 {
		st := UpdateState{
			Status:         UpdateStatusUnavailable,
			CurrentVersion: curVer,
			CurrentSHA256:  curSHA,
			LastCheckedAt:  nowStr,
		}
		c.setUpdateState(st)
		return st, nil
	}

	relSHA := strings.ToLower(strings.TrimSpace(rel.SHA256))
	status := UpdateStatusAvailable
	if curSHA != "" && strings.EqualFold(curSHA, relSHA) {
		status = UpdateStatusUpToDate
	}

	st := UpdateState{
		Status:         status,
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

	if !connected || targetURL == "" {
		return fail(errors.New("尚未连接到上游服务端"))
	}
	if rel == nil || !rel.Available || rel.DownloadURL == "" {
		return fail(errors.New("未找到可用的桌面端更新包"))
	}
	if strings.TrimSpace(exePath) == "" {
		return fail(errors.New("无法定位当前桌面端可执行文件路径"))
	}

	dlURL := strings.TrimSpace(rel.DownloadURL)
	if !strings.HasPrefix(dlURL, "http://") && !strings.HasPrefix(dlURL, "https://") {
		if !strings.HasPrefix(dlURL, "/") {
			dlURL = "/" + dlURL
		}
		dlURL = strings.TrimRight(targetURL, "/") + dlURL
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return fail(fmt.Errorf("构造下载请求失败: %w", err))
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return fail(fmt.Errorf("下载更新包失败: %w", err))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fail(fmt.Errorf("下载更新包返回 HTTP %d", resp.StatusCode))
	}

	tmpPath := exePath + ".new"
	_ = os.Remove(tmpPath)
	outFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fail(fmt.Errorf("创建临时更新文件失败（请确认程序目录可写）: %w", err))
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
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
	if err := validateBinaryHeader(goos, header[:headerLen]); err != nil {
		return fail(err)
	}
	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actualSHA, strings.TrimSpace(rel.SHA256)) {
		return fail(fmt.Errorf("SHA-256 校验失败：期望 %s，实际 %s", rel.SHA256[:12], actualSHA[:12]))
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
