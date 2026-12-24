package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/mudssky/askify/internal/netproxy"
)

const (
	defaultUpdateRepo        = "mudssky/askify"
	defaultUpdateAPIBase     = "https://api.github.com"
	maxUpdateSHA256SumsBytes = 256 << 10 // 256 KiB
	maxUpdateArchiveBytes    = 256 << 20 // 256 MiB
	updateInstallBinary      = "binary"
	updateInstallNPM         = "npm"
	updateInstallHomebrew    = "homebrew"
	updateInstallScoop       = "scoop"
	updateSourceGitHub       = "github"
	updateSourceMirror       = "mirror"
)

var updateValueFlags = map[string]bool{
	cliCmdVersion:   true,
	"repo":          true,
	"api-base":      true,
	"download-base": true,
	"proxy":         true,
	shareFlagCfg:    true,
	shareFlagSrv:    true,
	shareFlagTok:    true,
	flagNameProfile: true,
}

type updateEnv struct {
	currentVersion string
	goos           string
	goarch         string
	exePath        string
	httpClient     *http.Client
	getenv         func(string) string
}

func defaultUpdateEnv() updateEnv {
	return updateEnv{
		currentVersion: version,
		goos:           runtime.GOOS,
		goarch:         runtime.GOARCH,
		httpClient:     netproxy.NewHTTPClient(60 * time.Second),
		getenv:         os.Getenv,
	}
}

type updateResult struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version"`
	UpdateAvailable bool   `json:"update_available"`
	Updated         bool   `json:"updated"`
	InstallMethod   string `json:"install_method"`
	UpgradeHint     string `json:"upgrade_hint,omitempty"`
	Source          string `json:"source,omitempty"`
	Proxy           string `json:"proxy,omitempty"`
	AssetName       string `json:"asset_name,omitempty"`
	DownloadURL     string `json:"download_url,omitempty"`
	SHA256          string `json:"sha256,omitempty"`
	BinaryPath      string `json:"binary_path,omitempty"`
}

type githubReleasePayload struct {
	TagName string               `json:"tag_name"`
	Assets  []githubReleaseAsset `json:"assets"`
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type semverParts struct {
	major int
	minor int
	patch int
	pre   string
	valid bool
}

func newUpdateCmd(globals *cliGlobalFlags, ioSet cliIO) *cobra.Command {
	cmd := newPassthroughCmd(
		"update",
		"检查并自更新 askify CLI 二进制（支持 --check、--version、SHA256 校验与原子替换）",
		cobraGroupOps,
		globals,
		ioSet,
		runUpdate,
	)
	cmd.Aliases = []string{"upgrade"}
	return cmd
}

func runUpdate(args []string, ioSet cliIO) error {
	return runUpdateWithEnv(args, ioSet, defaultUpdateEnv())
}

type updateFlags struct {
	check        bool
	force        bool
	asJSON       bool
	targetVer    string
	repo         string
	apiBase      string
	downloadBase string
	proxy        string
}

func parseUpdateFlags(args []string, ioSet cliIO, env updateEnv) (updateFlags, bool, error) {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		opts       updateFlags
		ignoredCfg string
		ignoredSrv string
		ignoredTok string
		ignoredPrf string
	)
	fs.StringVar(&ignoredCfg, shareFlagCfg, "", "配置文件路径（update 忽略）")
	fs.StringVar(&ignoredSrv, shareFlagSrv, "", "服务端地址（update 忽略）")
	fs.StringVar(&ignoredTok, shareFlagTok, "", "服务端 Token（update 忽略）")
	fs.StringVar(&ignoredPrf, flagNameProfile, "", "实例档案（update 忽略）")
	fs.BoolVar(&opts.check, "check", false, "仅检查是否有新版本，不下载或替换本地二进制")
	fs.StringVar(&opts.targetVer, cliCmdVersion, "", "指定升级或回退的目标版本号（如 v0.7.1 或 0.7.1）")
	fs.BoolVar(&opts.force, "force", false, "强制覆盖（允许从开发版、同版本或受管路径覆盖）")
	fs.StringVar(&opts.repo, "repo", firstNonEmpty(env.getenv("ASKIFY_UPDATE_REPO"), defaultUpdateRepo), "GitHub 发布仓库（owner/repo）")
	fs.StringVar(&opts.apiBase, "api-base", firstNonEmpty(env.getenv("ASKIFY_UPDATE_API_BASE"), defaultUpdateAPIBase), "GitHub API 基地址")
	fs.StringVar(&opts.downloadBase, "download-base", strings.TrimSpace(env.getenv("ASKIFY_UPDATE_DOWNLOAD_BASE")), "可选镜像/自托管下载基地址（优先拉取，失败回落 GitHub）")
	fs.StringVar(&opts.proxy, "proxy", strings.TrimSpace(env.getenv("ASKIFY_UPDATE_PROXY")), "可选 HTTP/HTTPS/SOCKS5 代理地址（默认自动读取环境变量与系统代理）")
	fs.BoolVar(&opts.asJSON, "json", false, "以 JSON 格式输出结果")

	if err := fs.Parse(reorderFlagArgs(args, updateValueFlags)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return opts, true, nil
		}
		return opts, false, err
	}
	return opts, false, nil
}

func runUpdateWithEnv(args []string, ioSet cliIO, env updateEnv) error {
	opts, helpShown, err := parseUpdateFlags(args, ioSet, env)
	if err != nil {
		return err
	}
	if helpShown {
		return nil
	}

	exePath, err := resolveCurrentExecutablePath(env.exePath)
	if err != nil {
		return err
	}
	cleanupUpdateArtifacts(exePath)

	method, hint := detectInstallMethod(exePath)
	httpClient, proxyDesc, err := resolveUpdateHTTPClient(opts, env)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	rel, err := fetchGitHubRelease(ctx, httpClient, opts.apiBase, opts.repo, opts.targetVer, env.getenv)
	if err != nil {
		return err
	}

	latestVer := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	if latestVer == "" {
		return errors.New("release 响应缺少 tag_name")
	}
	assetName := expectedCLIAssetName(latestVer, env.goos, env.goarch)
	assetURL, sumsURL, err := resolveReleaseAssets(rel, assetName)
	if err != nil {
		return err
	}

	avail := isUpdateAvailable(env.currentVersion, latestVer, opts.targetVer != "")
	res := updateResult{
		CurrentVersion:  env.currentVersion,
		LatestVersion:   latestVer,
		UpdateAvailable: avail,
		InstallMethod:   method,
		UpgradeHint:     hint,
		Source:          updateSourceGitHub,
		Proxy:           proxyDesc,
		AssetName:       assetName,
		DownloadURL:     assetURL,
		BinaryPath:      exePath,
	}

	if opts.check {
		return writeUpdateOutput(ioSet.out, res, opts.asJSON)
	}
	if method != updateInstallBinary && !opts.force {
		return fmt.Errorf("检测到当前 askify 由 %s 托管（%s），请运行: %s（若确需强行覆写可追加 --force）", method, exePath, hint)
	}
	if !avail && !opts.force {
		return writeUpdateOutput(ioSet.out, res, opts.asJSON)
	}

	if err := downloadAndReplaceCLIBinary(ctx, httpClient, opts.downloadBase, rel.TagName, assetName, assetURL, sumsURL, exePath, env.goos, &res); err != nil {
		return err
	}
	return writeUpdateOutput(ioSet.out, res, opts.asJSON)
}

func resolveUpdateHTTPClient(opts updateFlags, env updateEnv) (*http.Client, string, error) {
	httpClient := env.httpClient
	resolverOpts := []netproxy.Option{netproxy.WithGetenv(env.getenv)}
	if strings.TrimSpace(opts.proxy) != "" {
		if _, err := netproxy.ParseProxyURL(opts.proxy, "http"); err != nil {
			return nil, "", fmt.Errorf("无效的 --proxy 地址: %w", err)
		}
		resolverOpts = append(resolverOpts, netproxy.WithExplicitProxy(opts.proxy))
		httpClient = netproxy.NewHTTPClient(60*time.Second, resolverOpts...)
	}
	if httpClient == nil {
		httpClient = netproxy.NewHTTPClient(60*time.Second, resolverOpts...)
	}
	proxyDesc := netproxy.NewResolver(resolverOpts...).DescribeTarget(opts.apiBase)
	return httpClient, proxyDesc, nil
}

func downloadAndReplaceCLIBinary(
	ctx context.Context,
	httpClient *http.Client,
	downloadBase, tagName, assetName, assetURL, sumsURL, exePath, goos string,
	res *updateResult,
) error {
	archiveBytes, actualSHA, sourceUsed, usedURL, err := downloadAndVerifyReleaseArchive(
		ctx, httpClient, downloadBase, tagName, assetName, assetURL, sumsURL,
	)
	if err != nil {
		return err
	}
	binBytes, err := extractCLIBinaryFromArchive(archiveBytes, assetName, goos)
	if err != nil {
		return err
	}
	if err := validateCLIBinaryHeader(goos, binBytes); err != nil {
		return err
	}
	if err := replaceExecutableAtomic(exePath, binBytes, goos); err != nil {
		return err
	}
	res.Updated = true
	res.Source = sourceUsed
	res.DownloadURL = usedURL
	res.SHA256 = actualSHA
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func resolveCurrentExecutablePath(override string) (string, error) {
	p := strings.TrimSpace(override)
	if p == "" {
		detected, err := os.Executable()
		if err != nil {
			return "", fmt.Errorf("无法定位当前 askify 可执行路径: %w", err)
		}
		p = detected
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil && resolved != "" {
		p = resolved
	}
	return filepath.Clean(p), nil
}

func cleanupUpdateArtifacts(exePath string) {
	_ = os.Remove(exePath + ".old")
	_ = os.Remove(exePath + ".new")
}

// detectInstallMethod 判断当前可执行文件属于独立二进制还是包管理器托管路径。
func detectInstallMethod(exePath string) (string, string) {
	norm := strings.ToLower(filepath.ToSlash(filepath.Clean(exePath)))
	if strings.Contains(norm, "/node_modules/@mudssky/askify") {
		return updateInstallNPM, "npm install -g @mudssky/askify@latest"
	}
	if strings.Contains(norm, "/cellar/askify/") {
		return updateInstallHomebrew, "brew upgrade askify"
	}
	if strings.Contains(norm, "/scoop/apps/askify/") || strings.Contains(norm, "/scoop/shims/") {
		return updateInstallScoop, "scoop update askify"
	}
	return updateInstallBinary, ""
}

func parseSemverCore(raw string) semverParts {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "v"))
	if s == "" {
		return semverParts{}
	}
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	pre := ""
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return semverParts{}
	}
	maj, err1 := strconv.Atoi(parts[0])
	minVal, err2 := strconv.Atoi(parts[1])
	pat := 0
	var err3 error
	if len(parts) == 3 {
		pat, err3 = strconv.Atoi(parts[2])
	}
	if err1 != nil || err2 != nil || err3 != nil || maj < 0 || minVal < 0 || pat < 0 {
		return semverParts{}
	}
	return semverParts{major: maj, minor: minVal, patch: pat, pre: pre, valid: true}
}

// compareSemver 返回 -1（a < b）、0（a == b）、1（a > b）。
func compareSemver(a, b string) int {
	pa := parseSemverCore(a)
	pb := parseSemverCore(b)
	if !pa.valid || !pb.valid {
		return strings.Compare(strings.TrimPrefix(strings.TrimSpace(a), "v"), strings.TrimPrefix(strings.TrimSpace(b), "v"))
	}
	if pa.major != pb.major {
		return cmpInt(pa.major, pb.major)
	}
	if pa.minor != pb.minor {
		return cmpInt(pa.minor, pb.minor)
	}
	if pa.patch != pb.patch {
		return cmpInt(pa.patch, pb.patch)
	}
	if pa.pre == pb.pre {
		return 0
	}
	if pa.pre == "" {
		return 1
	}
	if pb.pre == "" {
		return -1
	}
	return strings.Compare(pa.pre, pb.pre)
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	return 1
}

func isUpdateAvailable(currentVer, targetVer string, explicitVersion bool) bool {
	curClean := strings.TrimPrefix(strings.TrimSpace(currentVer), "v")
	tgtClean := strings.TrimPrefix(strings.TrimSpace(targetVer), "v")
	if explicitVersion {
		return curClean != tgtClean
	}
	return compareSemver(curClean, tgtClean) < 0
}

func expectedCLIAssetName(ver, goos, goarch string) string {
	ext := "tar.gz"
	if goos == "windows" {
		ext = "zip"
	}
	return fmt.Sprintf("askify_%s_%s_%s.%s", strings.TrimPrefix(strings.TrimSpace(ver), "v"), goos, goarch, ext)
}

func fetchGitHubRelease(
	ctx context.Context,
	client *http.Client,
	apiBase, repo, targetVer string,
	getenv func(string) string,
) (*githubReleasePayload, error) {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	repoClean := strings.Trim(strings.TrimSpace(repo), "/")
	if base == "" || repoClean == "" {
		return nil, errors.New("更新源 api-base 与 repo 不能为空")
	}

	endpoint := fmt.Sprintf("%s/repos/%s/releases/latest", base, repoClean)
	if tv := strings.TrimSpace(targetVer); tv != "" {
		if !strings.HasPrefix(tv, "v") {
			tv = "v" + tv
		}
		endpoint = fmt.Sprintf("%s/repos/%s/releases/tags/%s", base, repoClean, tv)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "askify-cli/"+version)
	if tok := firstNonEmpty(getenv("GITHUB_TOKEN"), getenv("GH_TOKEN")); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	resp, err := client.Do(req) // #nosec G107 -- update endpoint is controlled by trusted flag/default GitHub API
	if err != nil {
		return nil, fmt.Errorf("查询 Release 元数据失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("查询 Release 失败（HTTP %d）: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var rel githubReleasePayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("解析 Release JSON 失败: %w", err)
	}
	return &rel, nil
}

func resolveReleaseAssets(rel *githubReleasePayload, assetName string) (string, string, error) {
	var assetURL, sumsURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case assetName:
			assetURL = strings.TrimSpace(a.BrowserDownloadURL)
		case "SHA256SUMS.txt":
			sumsURL = strings.TrimSpace(a.BrowserDownloadURL)
		}
	}
	if assetURL == "" {
		return "", "", fmt.Errorf("release %s 中未找到当前平台产物 %s", rel.TagName, assetName)
	}
	if sumsURL == "" {
		return "", "", fmt.Errorf("release %s 缺少 SHA256SUMS.txt，为安全起见中止更新", rel.TagName)
	}
	return assetURL, sumsURL, nil
}

func parseSHA256Sums(content []byte) map[string]string {
	out := make(map[string]string)
	for line := range strings.SplitSeq(string(content), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(strings.TrimSpace(fields[0]))
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		if len(sum) == 64 && name != "" {
			out[filepath.Base(name)] = sum
		}
	}
	return out
}

func httpGetBytes(ctx context.Context, client *http.Client, targetURL string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "askify-cli/"+version)
	resp, err := client.Do(req) // #nosec G107 -- download URL comes from Release metadata or explicit mirror base
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("下载内容超过体积上限（%d bytes）", maxBytes)
	}
	return data, nil
}

func downloadAndVerifyReleaseArchive(
	ctx context.Context,
	client *http.Client,
	mirrorBase, tag, assetName, ghAssetURL, ghSumsURL string,
) ([]byte, string, string, string, error) {
	type candidate struct {
		source   string
		assetURL string
		sumsURL  string
	}
	candidates := make([]candidate, 0, 2)
	if base := strings.TrimRight(strings.TrimSpace(mirrorBase), "/"); base != "" {
		candidates = append(candidates, candidate{
			source:   updateSourceMirror,
			assetURL: fmt.Sprintf("%s/%s/%s", base, tag, assetName),
			sumsURL:  fmt.Sprintf("%s/%s/SHA256SUMS.txt", base, tag),
		})
	}
	candidates = append(candidates, candidate{
		source:   updateSourceGitHub,
		assetURL: ghAssetURL,
		sumsURL:  ghSumsURL,
	})

	var lastErr error
	for _, cand := range candidates {
		sumsRaw, err := httpGetBytes(ctx, client, cand.sumsURL, maxUpdateSHA256SumsBytes)
		if err != nil {
			lastErr = fmt.Errorf("下载 SHA256SUMS.txt 失败（%s）: %w", cand.source, err)
			continue
		}
		sums := parseSHA256Sums(sumsRaw)
		expected, ok := sums[assetName]
		if !ok {
			lastErr = fmt.Errorf("SHA256SUMS.txt 中未包含 %s 的校验值（%s）", assetName, cand.source)
			continue
		}
		archiveRaw, err := httpGetBytes(ctx, client, cand.assetURL, maxUpdateArchiveBytes)
		if err != nil {
			lastErr = fmt.Errorf("下载归档 %s 失败（%s）: %w", assetName, cand.source, err)
			continue
		}
		digest := sha256.Sum256(archiveRaw)
		actual := hex.EncodeToString(digest[:])
		if actual != expected {
			return nil, "", "", "", fmt.Errorf("SHA256 校验不匹配（期望 %s，实际 %s），已中止更新", expected, actual)
		}
		return archiveRaw, actual, cand.source, cand.assetURL, nil
	}
	return nil, "", "", "", lastErr
}

func extractCLIBinaryFromArchive(archiveBytes []byte, assetName, goos string) ([]byte, error) {
	targetName := "askify"
	if goos == "windows" {
		targetName = "askify.exe"
	}
	if strings.HasSuffix(assetName, ".zip") {
		return extractBinaryFromZip(archiveBytes, targetName)
	}
	return extractBinaryFromTarGz(archiveBytes, targetName)
}

func isSafeArchiveEntryPath(name string) bool {
	cleaned := filepath.ToSlash(filepath.Clean(name))
	return cleaned != "" && !strings.HasPrefix(cleaned, "/") && !strings.HasPrefix(cleaned, "../") && !strings.Contains(cleaned, "/../")
}

func extractBinaryFromTarGz(archiveBytes []byte, targetName string) ([]byte, error) {
	gzr, err := gzip.NewReader(bytes.NewReader(archiveBytes))
	if err != nil {
		return nil, fmt.Errorf("解压 gzip 归档失败: %w", err)
	}
	defer func() { _ = gzr.Close() }()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("读取 tar 归档失败: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if !isSafeArchiveEntryPath(hdr.Name) {
			return nil, fmt.Errorf("归档包含非法路径条目: %s", hdr.Name)
		}
		if filepath.Base(hdr.Name) != targetName {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxUpdateArchiveBytes+1))
		if err != nil {
			return nil, fmt.Errorf("提取 %s 失败: %w", targetName, err)
		}
		if int64(len(data)) > maxUpdateArchiveBytes {
			return nil, fmt.Errorf("提取的二进制超过体积上限（%d bytes）", maxUpdateArchiveBytes)
		}
		return data, nil
	}
	return nil, fmt.Errorf("归档中未找到可执行文件 %s", targetName)
}

func extractBinaryFromZip(archiveBytes []byte, targetName string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		return nil, fmt.Errorf("打开 zip 归档失败: %w", err)
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !isSafeArchiveEntryPath(f.Name) {
			return nil, fmt.Errorf("归档包含非法路径条目: %s", f.Name)
		}
		if !strings.EqualFold(filepath.Base(f.Name), targetName) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("打开 zip 条目失败: %w", err)
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, maxUpdateArchiveBytes+1))
		_ = rc.Close()
		if readErr != nil {
			return nil, fmt.Errorf("读取 zip 条目失败: %w", readErr)
		}
		if int64(len(data)) > maxUpdateArchiveBytes {
			return nil, fmt.Errorf("提取的二进制超过体积上限（%d bytes）", maxUpdateArchiveBytes)
		}
		return data, nil
	}
	return nil, fmt.Errorf("归档中未找到可执行文件 %s", targetName)
}

func validateCLIBinaryHeader(goos string, data []byte) error {
	if len(data) < 4 {
		return errors.New("提取的文件过短，不是有效的可执行程序")
	}
	switch goos {
	case "windows":
		if data[0] != 'M' || data[1] != 'Z' {
			return errors.New("提取的文件不是有效的 Windows PE 可执行程序")
		}
	case "linux":
		if data[0] != 0x7f || data[1] != 'E' || data[2] != 'L' || data[3] != 'F' {
			return errors.New("提取的文件不是有效的 Linux ELF 可执行程序")
		}
	case "darwin":
		isMachO := (data[0] == 0xcf && data[1] == 0xfa && data[2] == 0xed && data[3] == 0xfe) ||
			(data[0] == 0xfe && data[1] == 0xed && data[2] == 0xfa && data[3] == 0xcf) ||
			(data[0] == 0xca && data[1] == 0xfe && data[2] == 0xba && data[3] == 0xbe) ||
			(data[0] == 0xbe && data[1] == 0xba && data[2] == 0xfe && data[3] == 0xca)
		if !isMachO {
			return errors.New("提取的文件不是有效的 macOS Mach-O 可执行程序")
		}
	}
	return nil
}

func replaceExecutableAtomic(exePath string, binBytes []byte, goos string) error {
	mode := os.FileMode(0o755)
	if info, err := os.Stat(exePath); err == nil && info.Mode().Perm() != 0 {
		mode = info.Mode().Perm() | 0o111
	}

	tmpPath := exePath + ".new"
	if err := os.WriteFile(tmpPath, binBytes, mode); err != nil { // #nosec G306,G703 -- executable binary requires execute permission in its own install dir
		return fmt.Errorf("写入临时可执行文件失败（请检查 %s 写权限）: %w", filepath.Dir(exePath), err)
	}
	if err := os.Chmod(tmpPath, mode); err != nil { // #nosec G302,G703 -- executable binary requires execute bit
		_ = os.Remove(tmpPath)
		return fmt.Errorf("设置可执行权限失败: %w", err)
	}

	if goos != "windows" {
		if err := os.Rename(tmpPath, exePath); err != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("原子替换二进制失败（%s）: %w", exePath, err)
		}
		return nil
	}

	oldPath := exePath + ".old"
	_ = os.Remove(oldPath)
	if err := os.Rename(exePath, oldPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("备份当前可执行文件失败: %w", err)
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		_ = os.Rename(oldPath, exePath)
		_ = os.Remove(tmpPath)
		return fmt.Errorf("替换可执行文件失败: %w", err)
	}
	_ = os.Remove(oldPath)
	return nil
}

func writeUpdateOutput(w io.Writer, res updateResult, asJSON bool) error {
	if asJSON {
		return writePrettyJSON(w, res)
	}
	if res.Updated {
		fmt.Fprintf(w, "已更新 askify: %s → %s (%s)\n路径: %s\n", res.CurrentVersion, res.LatestVersion, res.Source, res.BinaryPath)
		return nil
	}
	if !res.UpdateAvailable {
		fmt.Fprintf(w, "当前已是最新版本: askify %s（最新 %s）\n", res.CurrentVersion, res.LatestVersion)
		return nil
	}
	fmt.Fprintf(w, "发现新版本: askify %s → %s（安装方式: %s）\n", res.CurrentVersion, res.LatestVersion, res.InstallMethod)
	if res.UpgradeHint != "" {
		fmt.Fprintf(w, "请运行: %s\n", res.UpgradeHint)
	} else {
		fmt.Fprintln(w, "运行 `askify update` 即可自动校验并替换当前二进制。")
	}
	return nil
}
