package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/core"
)

// RemoteProbeResult 描述桌面端探测远端 Askify 控制面的连通性与认证模式结果。
type RemoteProbeResult struct {
	Reachable       bool   `json:"reachable"`
	Server          string `json:"server"`
	Version         string `json:"version,omitempty"`
	AuthMode        string `json:"auth_mode,omitempty"` // "none" | "token" | "multi-user" | "setup"
	NeedsSetup      bool   `json:"needs_setup"`
	NeedsModeChoice bool   `json:"needs_mode_choice"`
	DingTalkEnabled bool   `json:"dingtalk_enabled"`
	Error           string `json:"error,omitempty"`
}

// ProbeRemoteServer 由本地桌面网关探测远端 Askify 控制面的健康状态与认证模式（规避 WebView CORS）。
func (c *Controller) ProbeRemoteServer(ctx context.Context, rawURL string) RemoteProbeResult {
	normURL, err := normalizeBaseURL(rawURL)
	if err != nil {
		return RemoteProbeResult{
			Reachable: false,
			Server:    strings.TrimSpace(rawURL),
			Error:     err.Error(),
		}
	}

	probeCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 6 * time.Second}

	healthReq, err := http.NewRequestWithContext(probeCtx, http.MethodGet, normURL+"/api/health", http.NoBody)
	if err != nil {
		return RemoteProbeResult{Reachable: false, Server: normURL, Error: err.Error()}
	}
	healthResp, err := client.Do(healthReq)
	if err != nil {
		return RemoteProbeResult{
			Reachable: false,
			Server:    normURL,
			Error:     fmt.Sprintf("无法连接远端控制面: %v", err),
		}
	}
	defer func() { _ = healthResp.Body.Close() }()
	if healthResp.StatusCode != http.StatusOK {
		return RemoteProbeResult{
			Reachable: false,
			Server:    normURL,
			Error:     fmt.Sprintf("远端健康检查返回 HTTP %d", healthResp.StatusCode),
		}
	}

	var healthPayload struct {
		OK              bool   `json:"ok"`
		Version         string `json:"version"`
		AuthMode        string `json:"auth_mode"`
		AuthRequired    bool   `json:"auth_required"`
		NeedsSetup      bool   `json:"needs_setup"`
		NeedsModeChoice bool   `json:"needs_mode_choice"`
	}
	if err := json.NewDecoder(io.LimitReader(healthResp.Body, 1<<20)).Decode(&healthPayload); err != nil || !healthPayload.OK {
		return RemoteProbeResult{
			Reachable: false,
			Server:    normURL,
			Error:     "远端响应不是有效的 Askify 控制面",
		}
	}

	res := RemoteProbeResult{
		Reachable:       true,
		Server:          normURL,
		Version:         strings.TrimSpace(healthPayload.Version),
		AuthMode:        strings.TrimSpace(healthPayload.AuthMode),
		NeedsSetup:      healthPayload.NeedsSetup,
		NeedsModeChoice: healthPayload.NeedsModeChoice,
	}
	if res.AuthMode == "" {
		if healthPayload.AuthRequired {
			res.AuthMode = "token"
		} else {
			res.AuthMode = "none"
		}
	}

	// 进一步读取 /api/auth/status 以获取钉钉 OAuth 开关等完整认证能力（旧版服务端缺失时静默兜底）
	probeRemoteAuthStatus(probeCtx, client, normURL, &res)
	return res
}

func probeRemoteAuthStatus(ctx context.Context, client *http.Client, normURL string, res *RemoteProbeResult) {
	statusReq, err := http.NewRequestWithContext(ctx, http.MethodGet, normURL+"/api/auth/status", http.NoBody)
	if err != nil {
		return
	}
	statusResp, err := client.Do(statusReq)
	if err != nil {
		return
	}
	defer func() { _ = statusResp.Body.Close() }()
	if statusResp.StatusCode != http.StatusOK {
		return
	}
	var authSt struct {
		AuthMode        string `json:"auth_mode"`
		NeedsSetup      bool   `json:"needs_setup"`
		NeedsModeChoice bool   `json:"needs_mode_choice"`
		DingTalkEnabled bool   `json:"dingtalk_enabled"`
	}
	if json.NewDecoder(io.LimitReader(statusResp.Body, 1<<20)).Decode(&authSt) != nil {
		return
	}
	if mode := strings.TrimSpace(authSt.AuthMode); mode != "" {
		res.AuthMode = mode
	}
	res.NeedsSetup = authSt.NeedsSetup
	res.NeedsModeChoice = authSt.NeedsModeChoice
	res.DingTalkEnabled = authSt.DingTalkEnabled
}

// PasswordLoginResult 描述桌面端使用账号密码向多用户服务端换取设备 PAT 并保存连接后的结果。
type PasswordLoginResult struct {
	Status      Snapshot          `json:"status"`
	User        *core.UserSummary `json:"user,omitempty"`
	ProfileName string            `json:"profile_name,omitempty"`
}

// PasswordLoginToRemote 向多用户远端服务端的 POST /api/auth/token 凭账号密码换取个人设备 PAT，
// 并按需写入指定命名档案（Profile）或直接切换远端连接。
func (c *Controller) PasswordLoginToRemote(
	ctx context.Context,
	rawURL, username, password, profileName, label string,
	activate bool,
) (PasswordLoginResult, error) {
	normURL, err := normalizeBaseURL(rawURL)
	if err != nil {
		return PasswordLoginResult{}, err
	}
	if strings.TrimSpace(username) == "" || password == "" {
		return PasswordLoginResult{}, errors.New("用户名和密码不能为空")
	}

	c.mu.RLock()
	deviceName := "Askify Desktop (" + c.cfg.Desktop.EffectiveDeviceName() + ")"
	c.mu.RUnlock()

	//nolint:gosec // G117: 发送用户主动提交的登录凭据至远端 Askify /api/auth/token 端点换取设备 PAT
	bodyBytes, err := json.Marshal(struct {
		Username   string `json:"username"`
		Password   string `json:"password"`
		DeviceName string `json:"device_name"`
	}{
		Username:   strings.TrimSpace(username),
		Password:   password,
		DeviceName: deviceName,
	})
	if err != nil {
		return PasswordLoginResult{}, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, normURL+"/api/auth/token", bytes.NewReader(bodyBytes))
	if err != nil {
		return PasswordLoginResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return PasswordLoginResult{}, fmt.Errorf("连接远端登录接口失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return PasswordLoginResult{}, err
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		var errPayload struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(rawResp, &errPayload) == nil && strings.TrimSpace(errPayload.Error) != "" {
			return PasswordLoginResult{}, errors.New(strings.TrimSpace(errPayload.Error))
		}
		return PasswordLoginResult{}, fmt.Errorf("远端登录失败 (HTTP %d)", resp.StatusCode)
	}

	var parsed struct {
		Plaintext string           `json:"plaintext"`
		User      core.UserSummary `json:"user"`
	}
	if err := json.Unmarshal(rawResp, &parsed); err != nil || !strings.HasPrefix(parsed.Plaintext, core.PersonalTokenPrefix) {
		return PasswordLoginResult{}, errors.New("远端未返回有效的个人访问令牌")
	}

	savedProfile := ""
	if strings.TrimSpace(profileName) != "" {
		key, err := c.UpsertProfile(ctx, profileName, label, normURL, parsed.Plaintext, activate)
		if err != nil {
			return PasswordLoginResult{}, err
		}
		savedProfile = key
	} else {
		if err := c.SwitchToRemote(ctx, normURL, parsed.Plaintext, true); err != nil {
			return PasswordLoginResult{}, err
		}
	}

	u := parsed.User
	return PasswordLoginResult{
		Status:      c.Snapshot(),
		User:        &u,
		ProfileName: savedProfile,
	}, nil
}

func (g *gatewayServer) handleRemoteProbe(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Server string `json:"server"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeDesktopError(w, http.StatusBadRequest, "请求体 JSON 格式错误")
		return
	}
	res := g.ctrl.ProbeRemoteServer(r.Context(), payload.Server)
	writeDesktopJSON(w, http.StatusOK, res)
}

func (g *gatewayServer) handleRemotePasswordLogin(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Server      string `json:"server"`
		Username    string `json:"username"`
		Password    string `json:"password"`
		ProfileName string `json:"profile_name,omitempty"`
		Label       string `json:"label,omitempty"`
		Activate    *bool  `json:"activate,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeDesktopError(w, http.StatusBadRequest, "请求体 JSON 格式错误")
		return
	}
	activate := true
	if payload.Activate != nil {
		activate = *payload.Activate
	}
	res, err := g.ctrl.PasswordLoginToRemote(
		r.Context(),
		payload.Server,
		payload.Username,
		payload.Password,
		payload.ProfileName,
		payload.Label,
		activate,
	)
	if err != nil {
		writeDesktopError(w, http.StatusUnauthorized, err.Error())
		return
	}
	writeDesktopJSON(w, http.StatusOK, res)
}
