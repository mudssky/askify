package desktop

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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
	osWindows        = "windows"
	mcpTransportHTTP = "http"
)

type onboardingErrorResp struct {
	Error string `json:"error"`
}

// CLIInstallStatus 描述本机 askify CLI 的探测与安装状态。
type CLIInstallStatus struct {
	Installed  bool   `json:"installed"`
	Path       string `json:"path,omitempty"`
	Version    string `json:"version,omitempty"`
	InPath     bool   `json:"in_path"`
	InstallDir string `json:"install_dir"`
}

// MCPClientStatus 描述本机常见 AI 客户端（Claude Desktop / Cursor / Claude Code）的 MCP 配置探测结果。
type MCPClientStatus struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ConfigPath string `json:"config_path"`
	FileExists bool   `json:"file_exists"`
	Configured bool   `json:"configured"`
	Supported  bool   `json:"supported"`
}

// OnboardingStatus 汇总桌面端“接入你的 AI 助手”所需的全部实时状态。
type OnboardingStatus struct {
	ServerURL string            `json:"server_url"`
	MCPURL    string            `json:"mcp_url"`
	Mode      string            `json:"mode"`
	HasToken  bool              `json:"has_token"`
	CLI       CLIInstallStatus  `json:"cli"`
	Clients   []MCPClientStatus `json:"clients"`
}

// MCPWriteResult 描述一键写入 AI 客户端 MCP 配置的执行结果。
type MCPWriteResult struct {
	OK         bool   `json:"ok"`
	Client     string `json:"client"`
	ConfigPath string `json:"config_path"`
	BackupPath string `json:"backup_path,omitempty"`
	Transport  string `json:"transport"`
}

// MCPTestResult 描述对当前服务端 /mcp 端点的真实 JSON-RPC 连通性测试结果。
type MCPTestResult struct {
	OK              bool   `json:"ok"`
	ServerURL       string `json:"server_url"`
	MCPURL          string `json:"mcp_url"`
	LatencyMS       int64  `json:"latency_ms"`
	ToolCount       int    `json:"tool_count,omitempty"`
	ProtocolVersion string `json:"protocol_version,omitempty"`
	Error           string `json:"error,omitempty"`
}

// CLIInstallResult 描述桌面端按需安装 askify CLI 到用户 PATH 目录的结果。
type CLIInstallResult struct {
	OK            bool   `json:"ok"`
	InstalledPath string `json:"installed_path,omitempty"`
	Version       string `json:"version,omitempty"`
	InPath        bool   `json:"in_path"`
	Source        string `json:"source,omitempty"` // "existing" | "sibling" | "download"
	InstallDir    string `json:"install_dir,omitempty"`
	Error         string `json:"error,omitempty"`
}

func (c *Controller) activeServerAndToken() (serverURL, token, mode string) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	mode = string(c.mode)
	if mode == "" {
		mode = string(core.DesktopModeLocal)
	}
	serverURL = strings.TrimRight(strings.TrimSpace(c.targetURL), "/")
	if serverURL == "" {
		listen := strings.TrimSpace(c.cfg.Desktop.EffectiveLocalListen())
		if strings.HasPrefix(listen, ":") {
			listen = "127.0.0.1" + listen
		}
		serverURL = "http://" + listen
	}
	token = strings.TrimSpace(c.token)
	if token == "" {
		token = strings.TrimSpace(c.cfg.Token)
	}
	return serverURL, token, mode
}

// OnboardingStatusSnapshot 汇总桌面端 AI 助手引导页的实时探测状态。
func (c *Controller) OnboardingStatusSnapshot(ctx context.Context) OnboardingStatus {
	serverURL, token, mode := c.activeServerAndToken()
	homeDir, _ := os.UserHomeDir()
	appDataDir := os.Getenv("APPDATA")
	xdgConfigDir := os.Getenv("XDG_CONFIG_HOME")
	codexHomeDir := os.Getenv("CODEX_HOME")

	clients := make([]MCPClientStatus, 0, 4)
	defs := []struct {
		id   string
		name string
	}{
		{id: "claude_desktop", name: "Claude Desktop"},
		{id: "cursor", name: "Cursor"},
		{id: "claude_code", name: "Claude Code"},
		{id: "codex", name: "Codex"},
	}
	for _, d := range defs {
		cfgPath, err := resolveMCPClientConfigPath(d.id, runtime.GOOS, homeDir, appDataDir, xdgConfigDir, codexHomeDir)
		st := MCPClientStatus{
			ID:         d.id,
			Name:       d.name,
			ConfigPath: cfgPath,
			Supported:  err == nil && cfgPath != "",
		}
		if st.Supported {
			if raw, readErr := os.ReadFile(cfgPath); readErr == nil { // #nosec G304 -- path derived from fixed client allowlist
				st.FileExists = true
				if d.id == "codex" {
					st.Configured = hasAskifyCodexMCPServer(raw)
				} else {
					st.Configured = hasAskifyMCPServer(raw)
				}
			}
		}
		clients = append(clients, st)
	}

	return OnboardingStatus{
		ServerURL: serverURL,
		MCPURL:    serverURL + "/mcp",
		Mode:      mode,
		HasToken:  token != "",
		CLI:       detectLocalCLIStatus(ctx, runtime.GOOS, homeDir),
		Clients:   clients,
	}
}

func resolveMCPClientConfigPath(clientID, goos, homeDir, appDataDir, xdgConfigDir, codexHomeDir string) (string, error) {
	if strings.TrimSpace(homeDir) == "" {
		return "", errors.New("cannot resolve user home directory")
	}
	switch clientID {
	case "claude_desktop":
		switch goos {
		case "darwin":
			return filepath.Join(homeDir, "Library", "Application Support", "Claude", "claude_desktop_config.json"), nil
		case osWindows:
			base := strings.TrimSpace(appDataDir)
			if base == "" {
				base = filepath.Join(homeDir, "AppData", "Roaming")
			}
			return filepath.Join(base, "Claude", "claude_desktop_config.json"), nil
		default:
			base := strings.TrimSpace(xdgConfigDir)
			if base == "" {
				base = filepath.Join(homeDir, ".config")
			}
			return filepath.Join(base, "Claude", "claude_desktop_config.json"), nil
		}
	case "cursor":
		return filepath.Join(homeDir, ".cursor", "mcp.json"), nil
	case "claude_code":
		return filepath.Join(homeDir, ".claude.json"), nil
	case "codex":
		base := strings.TrimSpace(codexHomeDir)
		if base == "" {
			base = filepath.Join(homeDir, ".codex")
		}
		return filepath.Join(base, "config.toml"), nil
	default:
		return "", fmt.Errorf("unsupported mcp client %q", clientID)
	}
}

func isCodexAskifyTableHeader(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "[") {
		return false
	}
	closeIdx := strings.IndexByte(trimmed, ']')
	if closeIdx <= 1 {
		return false
	}
	header := strings.TrimSpace(trimmed[1:closeIdx])
	return header == "mcp_servers.askify" ||
		header == `mcp_servers."askify"` ||
		strings.HasPrefix(header, "mcp_servers.askify.") ||
		strings.HasPrefix(header, `mcp_servers."askify".`)
}

func hasAskifyCodexMCPServer(raw []byte) bool {
	for line := range strings.SplitSeq(string(raw), "\n") {
		if isCodexAskifyTableHeader(line) {
			return true
		}
	}
	return false
}

// mergeCodexMCPServerConfig 无损合并 ~/.codex/config.toml 中的 [mcp_servers.askify] 段，保留其余配置与注释。
func mergeCodexMCPServerConfig(existing []byte, serverURL, token string) []byte {
	normalized := strings.ReplaceAll(string(existing), "\r\n", "\n")
	var kept []string
	if strings.TrimSpace(normalized) != "" {
		inAskifyBlock := false
		for line := range strings.SplitSeq(normalized, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "[") && strings.Contains(trimmed, "]") {
				inAskifyBlock = isCodexAskifyTableHeader(trimmed)
			}
			if !inAskifyBlock {
				kept = append(kept, line)
			}
		}
		for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
			kept = kept[:len(kept)-1]
		}
	}

	var out strings.Builder
	if len(kept) > 0 {
		out.WriteString(strings.Join(kept, "\n"))
		out.WriteString("\n\n")
	}
	out.WriteString("[mcp_servers.askify]\n")
	out.WriteString("url = " + strconv.Quote(strings.TrimRight(serverURL, "/")+"/mcp") + "\n")
	if token != "" {
		out.WriteString("http_headers = { Authorization = " + strconv.Quote("Bearer "+token) + " }\n")
	}
	return []byte(out.String())
}

func hasAskifyMCPServer(raw []byte) bool {
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return false
	}
	servers, ok := root["mcpServers"].(map[string]any)
	if !ok {
		return false
	}
	_, exists := servers["askify"]
	return exists
}

func buildMCPServerEntry(clientID, transport, serverURL, token, cliCommand string) (map[string]any, string) {
	tr := strings.ToLower(strings.TrimSpace(transport))
	if tr == "" {
		if clientID == "claude_desktop" {
			tr = "stdio"
		} else {
			tr = mcpTransportHTTP
		}
	}
	if tr == "stdio" {
		cmd := strings.TrimSpace(cliCommand)
		if cmd == "" {
			cmd = "askify"
		}
		entry := map[string]any{
			"command": cmd,
			"args":    []string{"mcp", "--server", serverURL},
		}
		if token != "" {
			entry["env"] = map[string]string{
				"ASKIFY_TOKEN": token,
			}
		}
		return entry, "stdio"
	}

	entry := map[string]any{
		"type": mcpTransportHTTP,
		"url":  strings.TrimRight(serverURL, "/") + "/mcp",
	}
	if token != "" {
		entry["headers"] = map[string]string{
			"Authorization": "Bearer " + token,
		}
	}
	return entry, mcpTransportHTTP
}

// mergeMCPServerConfig 无损合并已有配置文件中的 mcpServers.askify 节点，保留所有其它字段与其他 MCP 服务。
func mergeMCPServerConfig(existing []byte, serverEntry map[string]any) ([]byte, error) {
	root := map[string]any{}
	if len(bytes.TrimSpace(existing)) > 0 {
		if err := json.Unmarshal(existing, &root); err != nil {
			return nil, fmt.Errorf("existing config is not valid JSON: %w", err)
		}
	}
	servers, ok := root["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		servers = map[string]any{}
	}
	servers["askify"] = serverEntry
	root["mcpServers"] = servers

	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// WriteMCPClientConfig 一键将当前 askify 服务端配置安全合并写入指定 AI 客户端配置文件（带自动备份与原子替换）。
func (c *Controller) WriteMCPClientConfig(ctx context.Context, clientID, transport string) (MCPWriteResult, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return MCPWriteResult{}, err
	}
	cfgPath, err := resolveMCPClientConfigPath(clientID, runtime.GOOS, homeDir, os.Getenv("APPDATA"), os.Getenv("XDG_CONFIG_HOME"), os.Getenv("CODEX_HOME"))
	if err != nil {
		return MCPWriteResult{}, err
	}
	serverURL, token, _ := c.activeServerAndToken()
	cliStatus := detectLocalCLIStatus(ctx, runtime.GOOS, homeDir)
	cliCmd := "askify"
	if cliStatus.Installed && !cliStatus.InPath && cliStatus.Path != "" {
		cliCmd = cliStatus.Path
	}

	var existing []byte
	var backupPath string
	if raw, readErr := os.ReadFile(cfgPath); readErr == nil { // #nosec G304 -- allowlisted client config path
		existing = raw
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return MCPWriteResult{}, fmt.Errorf("read %s: %w", cfgPath, readErr)
	}

	var (
		merged            []byte
		resolvedTransport string
	)
	if clientID == "codex" {
		merged = mergeCodexMCPServerConfig(existing, serverURL, token)
		resolvedTransport = mcpTransportHTTP
	} else {
		var entry map[string]any
		entry, resolvedTransport = buildMCPServerEntry(clientID, transport, serverURL, token, cliCmd)
		merged, err = mergeMCPServerConfig(existing, entry)
		if err != nil {
			return MCPWriteResult{}, err
		}
	}
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o750); err != nil {
		return MCPWriteResult{}, fmt.Errorf("mkdir %s: %w", filepath.Dir(cfgPath), err)
	}
	if len(existing) > 0 {
		backupPath = cfgPath + ".askify.bak"
		if err := os.WriteFile(backupPath, existing, 0o600); err != nil { // #nosec G703 -- allowlisted client config path + fixed suffix
			return MCPWriteResult{}, fmt.Errorf("write backup %s: %w", backupPath, err)
		}
	}

	tmpPath := fmt.Sprintf("%s.askify.tmp.%d", cfgPath, os.Getpid())
	if err := os.WriteFile(tmpPath, merged, 0o600); err != nil { // #nosec G703 -- allowlisted client config path + fixed suffix
		return MCPWriteResult{}, fmt.Errorf("write temp config: %w", err)
	}
	if err := os.Rename(tmpPath, cfgPath); err != nil { // #nosec G703 -- allowlisted client config path
		_ = os.Remove(tmpPath)
		return MCPWriteResult{}, fmt.Errorf("replace config: %w", err)
	}

	return MCPWriteResult{
		OK:         true,
		Client:     clientID,
		ConfigPath: cfgPath,
		BackupPath: backupPath,
		Transport:  resolvedTransport,
	}, nil
}

type mcpRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

func postMCPRPC(ctx context.Context, client *http.Client, mcpURL, token string, reqBody mcpRPCRequest) ([]byte, error) {
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, mcpURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

// TestMCPConnection 实际向当前激活的 /mcp 端点发送 initialize + tools/list 探测连通性与工具数量。
func (c *Controller) TestMCPConnection(ctx context.Context) MCPTestResult {
	serverURL, token, _ := c.activeServerAndToken()
	mcpURL := serverURL + "/mcp"
	started := time.Now()
	res := MCPTestResult{
		ServerURL: serverURL,
		MCPURL:    mcpURL,
	}

	httpClient := &http.Client{Timeout: 8 * time.Second}
	initRaw, err := postMCPRPC(ctx, httpClient, mcpURL, token, mcpRPCRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "initialize",
		Params: map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "askify-desktop-onboarding", "version": c.version},
		},
	})
	if err != nil {
		res.LatencyMS = time.Since(started).Milliseconds()
		res.Error = err.Error()
		return res
	}
	var initParsed struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(initRaw, &initParsed); err != nil {
		res.LatencyMS = time.Since(started).Milliseconds()
		res.Error = "invalid MCP initialize response: " + err.Error()
		return res
	}
	if initParsed.Error != nil {
		res.LatencyMS = time.Since(started).Milliseconds()
		res.Error = initParsed.Error.Message
		return res
	}
	res.ProtocolVersion = initParsed.Result.ProtocolVersion

	toolsRaw, err := postMCPRPC(ctx, httpClient, mcpURL, token, mcpRPCRequest{
		JSONRPC: "2.0",
		ID:      2,
		Method:  "tools/list",
		Params:  map[string]any{},
	})
	res.LatencyMS = time.Since(started).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		return res
	}
	var toolsParsed struct {
		Result struct {
			Tools []json.RawMessage `json:"tools"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(toolsRaw, &toolsParsed); err != nil {
		res.Error = "invalid MCP tools/list response: " + err.Error()
		return res
	}
	if toolsParsed.Error != nil {
		res.Error = toolsParsed.Error.Message
		return res
	}

	res.OK = true
	res.ToolCount = len(toolsParsed.Result.Tools)
	return res
}

func defaultCLIInstallDir(goos, homeDir string) string {
	if goos == osWindows {
		if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
			return filepath.Join(localAppData, "askify", "bin")
		}
		return filepath.Join(homeDir, "AppData", "Local", "askify", "bin")
	}
	return filepath.Join(homeDir, ".local", "bin")
}

func cliBinaryName(goos string) string {
	if goos == osWindows {
		return "askify.exe"
	}
	return "askify"
}

func isDirInPATH(targetDir string) bool {
	cleanTarget := filepath.Clean(targetDir)
	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		if entry == "" {
			continue
		}
		if runtime.GOOS == osWindows {
			if strings.EqualFold(filepath.Clean(entry), cleanTarget) {
				return true
			}
		} else if filepath.Clean(entry) == cleanTarget {
			return true
		}
	}
	return false
}

func probeCLIVersion(ctx context.Context, binPath string) string {
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, binPath, "--version")
	hideCommandWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func detectLocalCLIStatus(ctx context.Context, goos, homeDir string) CLIInstallStatus {
	installDir := defaultCLIInstallDir(goos, homeDir)
	st := CLIInstallStatus{
		InstallDir: installDir,
	}
	if p, err := exec.LookPath("askify"); err == nil && p != "" {
		st.Installed = true
		st.InPath = true
		st.Path = p
		st.Version = probeCLIVersion(ctx, p)
		return st
	}
	candidate := filepath.Join(installDir, cliBinaryName(goos))
	if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
		st.Installed = true
		st.InPath = isDirInPATH(installDir)
		st.Path = candidate
		st.Version = probeCLIVersion(ctx, candidate)
	}
	return st
}

// InstallCLIToPath 按需将 askify CLI 安装到用户目录（优先复用同级自带二进制，其次从 GitHub Release 拉取）。
func (c *Controller) InstallCLIToPath(ctx context.Context) CLIInstallResult {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return CLIInstallResult{OK: false, Error: err.Error()}
	}
	installDir := defaultCLIInstallDir(runtime.GOOS, homeDir)
	binName := cliBinaryName(runtime.GOOS)
	destPath := filepath.Join(installDir, binName)

	// 1. 若已在 PATH 中，直接返回已安装状态
	if existing, lookErr := exec.LookPath("askify"); lookErr == nil && existing != "" {
		return CLIInstallResult{
			OK:            true,
			InstalledPath: existing,
			Version:       probeCLIVersion(ctx, existing),
			InPath:        true,
			Source:        "existing",
			InstallDir:    filepath.Dir(existing),
		}
	}

	if err := os.MkdirAll(installDir, 0o750); err != nil {
		return CLIInstallResult{OK: false, InstallDir: installDir, Error: fmt.Sprintf("mkdir %s: %v", installDir, err)}
	}

	// 2. 优先检查桌面端可执行文件同级目录是否自带 askify CLI 二进制
	if exePath, exeErr := os.Executable(); exeErr == nil {
		sibling := filepath.Join(filepath.Dir(exePath), binName)
		if info, statErr := os.Stat(sibling); statErr == nil && !info.IsDir() && sibling != destPath {
			if copyErr := copyExecutableAtomically(sibling, destPath); copyErr != nil {
				return CLIInstallResult{OK: false, InstallDir: installDir, Error: copyErr.Error()}
			}
			return CLIInstallResult{
				OK:            true,
				InstalledPath: destPath,
				Version:       probeCLIVersion(ctx, destPath),
				InPath:        isDirInPATH(installDir),
				Source:        "sibling",
				InstallDir:    installDir,
			}
		}
	}

	// 3. 若目标目录已有独立安装的二进制（仅尚未加入 PATH）
	if info, statErr := os.Stat(destPath); statErr == nil && !info.IsDir() {
		return CLIInstallResult{
			OK:            true,
			InstalledPath: destPath,
			Version:       probeCLIVersion(ctx, destPath),
			InPath:        isDirInPATH(installDir),
			Source:        "existing",
			InstallDir:    installDir,
		}
	}

	// 4. 从 GitHub Releases 按需下载匹配当前 OS/ARCH 的独立二进制压缩包
	if err := downloadCLIFromRelease(ctx, c.version, runtime.GOOS, runtime.GOARCH, destPath); err != nil {
		return CLIInstallResult{
			OK:         false,
			InstallDir: installDir,
			Error:      err.Error(),
		}
	}
	return CLIInstallResult{
		OK:            true,
		InstalledPath: destPath,
		Version:       probeCLIVersion(ctx, destPath),
		InPath:        isDirInPATH(installDir),
		Source:        "download",
		InstallDir:    installDir,
	}
}

func writeExecutableAtomically(dst string, r io.Reader) error {
	tmp := fmt.Sprintf("%s.tmp.%d", dst, os.Getpid())
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700) // #nosec G302,G304 -- executable CLI binary installed for current user
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func copyExecutableAtomically(src, dst string) error {
	in, err := os.Open(src) // #nosec G304 -- sibling CLI binary next to desktop executable
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	return writeExecutableAtomically(dst, in)
}

func downloadCLIFromRelease(ctx context.Context, version, goos, goarch, destPath string) error {
	ext := "tar.gz"
	if goos == osWindows {
		ext = "zip"
	}
	assetName := fmt.Sprintf("askify_%s_%s.%s", goos, goarch, ext)
	baseURL := "https://github.com/mudssky/askify/releases/latest/download/" + assetName
	cleanVer := strings.TrimSpace(version)
	if cleanVer != "" && cleanVer != "dev" && !strings.Contains(cleanVer, "-") {
		if !strings.HasPrefix(cleanVer, "v") {
			cleanVer = "v" + cleanVer
		}
		baseURL = fmt.Sprintf("https://github.com/mudssky/askify/releases/download/%s/%s", cleanVer, assetName)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL, http.NoBody)
	if err != nil {
		return err
	}
	httpClient := &http.Client{Timeout: 60 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("download CLI release failed (%s): %w", baseURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download CLI release returned HTTP %d (%s)", resp.StatusCode, baseURL)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 80*1024*1024))
	if err != nil {
		return fmt.Errorf("read CLI archive: %w", err)
	}
	wantBin := cliBinaryName(goos)
	if ext == "zip" {
		return extractBinaryFromZip(raw, wantBin, destPath)
	}
	return extractBinaryFromTarGz(raw, wantBin, destPath)
}

func extractBinaryFromTarGz(data []byte, wantBin, destPath string) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeReg && filepath.Base(hdr.Name) == wantBin {
			return writeExecutableAtomically(destPath, io.LimitReader(tr, 80*1024*1024))
		}
	}
	return fmt.Errorf("binary %q not found in tar.gz archive", wantBin)
}

func extractBinaryFromZip(data []byte, wantBin, destPath string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		if filepath.Base(f.Name) != wantBin {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		writeErr := writeExecutableAtomically(destPath, io.LimitReader(rc, 80*1024*1024))
		_ = rc.Close()
		return writeErr
	}
	return fmt.Errorf("binary %q not found in zip archive", wantBin)
}

// --- Gateway HTTP handlers for /_desktop/api/onboarding/* ---

func (g *gatewayServer) handleOnboardingStatus(w http.ResponseWriter, r *http.Request) {
	writeDesktopJSON(w, http.StatusOK, g.ctrl.OnboardingStatusSnapshot(r.Context()))
}

func (g *gatewayServer) handleOnboardingMCPWrite(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Client    string `json:"client"`
		Transport string `json:"transport,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeDesktopJSON(w, http.StatusBadRequest, onboardingErrorResp{Error: "invalid JSON body"})
		return
	}
	res, err := g.ctrl.WriteMCPClientConfig(r.Context(), strings.TrimSpace(payload.Client), strings.TrimSpace(payload.Transport))
	if err != nil {
		writeDesktopJSON(w, http.StatusBadRequest, onboardingErrorResp{Error: err.Error()})
		return
	}
	writeDesktopJSON(w, http.StatusOK, res)
}

func (g *gatewayServer) handleOnboardingMCPTest(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	res := g.ctrl.TestMCPConnection(r.Context())
	status := http.StatusOK
	if !res.OK {
		status = http.StatusBadGateway
	}
	writeDesktopJSON(w, status, res)
}

func (g *gatewayServer) handleOnboardingInstallCLI(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	res := g.ctrl.InstallCLIToPath(r.Context())
	status := http.StatusOK
	if !res.OK {
		status = http.StatusBadGateway
	}
	writeDesktopJSON(w, status, res)
}
