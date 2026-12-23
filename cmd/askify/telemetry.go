package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/server"
)

const (
	cliTelemetryTimeout = 350 * time.Millisecond
	cliFlagAgent        = "agent"
	cliCmdVersion       = "version"
	cliErrTimeout       = "timeout"
)

func resolveCLIDeviceID(configured, host string) string {
	if s := strings.TrimSpace(configured); s != "" {
		return s
	}
	home, _ := os.UserHomeDir()
	seed := strings.Join([]string{
		strings.TrimSpace(host),
		runtime.GOOS,
		runtime.GOARCH,
		strings.TrimSpace(home),
	}, "|")
	sum := sha256.Sum256([]byte("askify-cli-device:" + seed))
	return "dev-" + hex.EncodeToString(sum[:8])
}

func detectCLIAgent(explicit string, getenv func(string) string) string {
	if s := strings.ToLower(strings.TrimSpace(explicit)); s != "" {
		return s
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	if s := strings.ToLower(strings.TrimSpace(getenv(core.EnvKey("AGENT")))); s != "" {
		return s
	}
	switch {
	case getenv("CLAUDECODE") != "" || getenv("CLAUDE_CODE_ENTRYPOINT") != "":
		return "claude"
	case getenv("CODEX_CI") != "" || getenv("CODEX_THREAD_ID") != "" || getenv("CODEX_SANDBOX") != "":
		return "codex"
	case getenv("OPENCODE") != "" || getenv("OPENCODE_CLIENT") != "":
		return "opencode"
	case getenv("CURSOR_TRACE_ID") != "" || getenv("CURSOR_AGENT") != "":
		return "cursor"
	case getenv("GEMINI_CLI") != "" || getenv("ANTIGRAVITY_CLI") != "":
		return "gemini"
	default:
		return "unknown"
	}
}

func (c *apiClient) applyClientMetaHeaders(req *http.Request) {
	if c == nil || req == nil {
		return
	}
	if c.deviceID != "" {
		req.Header.Set(server.HeaderDeviceID, c.deviceID)
	}
	if c.deviceName != "" {
		req.Header.Set(server.HeaderDeviceName, c.deviceName)
	}
	if c.host != "" {
		req.Header.Set(server.HeaderHost, c.host)
	}
	req.Header.Set(server.HeaderOS, runtime.GOOS)
	req.Header.Set(server.HeaderArch, runtime.GOARCH)
	req.Header.Set(server.HeaderClientVersion, version)
	if c.agent != "" {
		req.Header.Set(server.HeaderAgent, c.agent)
	}
}

type parsedCLIInvocation struct {
	Command    string
	Flags      []string
	ServerFlag string
	TokenFlag  string
	ConfigFlag string
	AgentFlag  string
	Skip       bool
}

// parseCLIInvocation 仅提取命令名、flag 名称（不含值）与连接路由参数，绝不读取提问正文或文件路径。
func parseCLIInvocation(args []string) parsedCLIInvocation {
	var out parsedCLIInvocation
	if len(args) == 0 {
		out.Skip = true
		return out
	}

	var cmdParts []string
	for i := 0; i < len(args); i++ {
		tok := strings.TrimSpace(args[i])
		if tok == "" {
			continue
		}
		if tok == "-h" || tok == shareFlagHelp || tok == shareCmdHelp {
			out.Skip = true
			return out
		}
		if strings.HasPrefix(tok, "-") {
			i = consumeCLIFlag(args, i, tok, &out)
			continue
		}
		if len(cmdParts) < 2 {
			cmdParts = append(cmdParts, tok)
		}
	}

	if len(cmdParts) == 0 {
		out.Skip = true
		return out
	}
	switch strings.ToLower(cmdParts[0]) {
	case "serve", "db", cliCmdVersion, shareCmdHelp, "completion", "__complete", "__completeNoDesc":
		out.Skip = true
		return out
	}
	out.Command = strings.ToLower(strings.Join(cmdParts, " "))
	return out
}

func consumeCLIFlag(args []string, idx int, tok string, out *parsedCLIInvocation) int {
	name := tok
	val := ""
	hasEq := false
	if cut, after, ok := strings.Cut(tok, "="); ok {
		name = cut
		val = after
		hasEq = true
	}
	cleanName := strings.TrimLeft(name, "-")
	if cleanName != "" {
		out.Flags = append(out.Flags, "--"+cleanName)
	}
	nextVal := func() string {
		if hasEq {
			return val
		}
		if idx+1 < len(args) && !strings.HasPrefix(args[idx+1], "-") {
			idx++
			return args[idx]
		}
		return ""
	}
	switch cleanName {
	case shareFlagSrv:
		out.ServerFlag = nextVal()
	case shareFlagTok:
		out.TokenFlag = nextVal()
	case shareFlagCfg:
		out.ConfigFlag = nextVal()
	case cliFlagAgent:
		out.AgentFlag = nextVal()
	default:
		if !hasEq && idx+1 < len(args) && !strings.HasPrefix(args[idx+1], "-") && !isBoolCLIFlag(cleanName) {
			idx++
		}
	}
	return idx
}

func isBoolCLIFlag(name string) bool {
	switch name {
	case "json", "allow-text", "multi-select", "force-upload", "no-wait", "wait", "read-only", "pinned", "bundle-single":
		return true
	default:
		return false
	}
}

func classifyCLIError(err error) string {
	if err == nil {
		return ""
	}
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "flag provided but not defined") || strings.Contains(lower, "unknown flag") || strings.Contains(lower, "unknown shorthand flag"):
		return "invalid_flag"
	case strings.Contains(lower, "unknown command"):
		return "unknown_command"
	case strings.Contains(lower, "401") || strings.Contains(lower, "403") || strings.Contains(lower, "unauthorized") || strings.Contains(lower, "forbidden"):
		return "auth_unauthorized"
	case strings.Contains(lower, "404") || strings.Contains(lower, "not found"):
		return "not_found"
	case strings.Contains(lower, cliErrTimeout) || strings.Contains(lower, "deadline exceeded"):
		return cliErrTimeout
	case strings.Contains(lower, "connection refused") || strings.Contains(lower, "no such host") || strings.Contains(lower, "is `askify serve` running"):
		return "network_error"
	case strings.Contains(lower, "server error (5"):
		return "server_error"
	case strings.Contains(lower, "required") || strings.Contains(lower, "invalid") || strings.Contains(lower, "must be"):
		return "invalid_input"
	default:
		return "command_error"
	}
}

// reportCLITelemetry 以极短超时、静默降级的方式向当前已配置的 Askify 实例上报脱敏 CLI 遥测。
// 当 ASKIFY_TELEMETRY=0 或服务端不可达时静默跳过，绝不影响业务退出码与标准输出。
func reportCLITelemetry(args []string, duration time.Duration, execErr error) {
	if core.IsTelemetryDisabledByEnv(os.Getenv) {
		return
	}
	inv := parseCLIInvocation(args)
	if inv.Skip || inv.Command == "" {
		return
	}

	client := newAPIClient(inv.ServerFlag, inv.TokenFlag, inv.ConfigFlag)
	if client == nil || strings.TrimSpace(client.baseURL) == "" {
		return
	}
	agent := detectCLIAgent(inv.AgentFlag, os.Getenv)
	client.agent = agent

	ev := core.TelemetryEvent{
		Entry:         "cli",
		Agent:         agent,
		Command:       inv.Command,
		OK:            execErr == nil,
		ExitCode:      0,
		ErrorCode:     classifyCLIError(execErr),
		DurationMS:    duration.Milliseconds(),
		DeviceID:      client.deviceID,
		DeviceName:    client.deviceName,
		Host:          client.host,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		ClientVersion: version,
	}
	if execErr != nil {
		ev.ExitCode = 1
		if ev.ErrorCode == "invalid_flag" || ev.ErrorCode == "unknown_command" {
			ev.ExitCode = 2
		}
	}
	if len(inv.Flags) > 0 {
		ev.Meta = map[string]any{"flags": inv.Flags}
	}

	payload, err := json.Marshal(ev)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), cliTelemetryTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, client.baseURL+"/api/telemetry/events", bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if client.token != "" {
		req.Header.Set("Authorization", "Bearer "+client.token)
	}
	client.applyClientMetaHeaders(req)

	httpClient := &http.Client{Timeout: cliTelemetryTimeout}
	resp, err := httpClient.Do(req)
	if err != nil {
		return
	}
	_ = resp.Body.Close()
}
