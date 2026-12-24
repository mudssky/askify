package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/cache"
	"github.com/mudssky/askify/internal/core"
)

type gatewayServer struct {
	ctrl       *Controller
	listener   net.Listener
	httpServer *http.Server
	baseURL    string
	host       string

	proxyTransport *http.Transport
	blobClient     *http.Client
}

func listenPreferredGateway(preferredPort int) (net.Listener, error) {
	if preferredPort >= 1 && preferredPort <= 65535 {
		if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", preferredPort)); err == nil {
			return ln, nil
		}
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

func newGatewayServer(ctrl *Controller) (*gatewayServer, error) {
	ctrl.mu.RLock()
	preferredPort := ctrl.cfg.Desktop.EffectiveGatewayPort()
	ctrl.mu.RUnlock()

	ln, err := listenPreferredGateway(preferredPort)
	if err != nil {
		return nil, err
	}

	proxyTransport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 0, // 严禁拦截 SSE / wait 长连接
	}

	blobTransport := proxyTransport.Clone()
	blobTransport.ResponseHeaderTimeout = 30 * time.Second

	gw := &gatewayServer{
		ctrl:           ctrl,
		listener:       ln,
		baseURL:        "http://" + ln.Addr().String(),
		host:           ln.Addr().String(),
		proxyTransport: proxyTransport,
		blobClient: &http.Client{
			Transport: blobTransport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				// 保留上游 302（如目录型 d-* 归档补尾斜杠），不透明跟随。
				return http.ErrUseLastResponse
			},
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /_desktop/setup", gw.handleSetupPage)
	mux.HandleFunc("GET /_desktop/auth/callback", gw.handleAuthCallback)
	mux.HandleFunc("GET /_desktop/status", gw.handleStatus)
	mux.HandleFunc("POST /_desktop/connect", gw.handleConnect)
	mux.HandleFunc("POST /_desktop/cache/clear", gw.handleCacheClear)
	mux.HandleFunc("POST /_desktop/prefs", gw.handlePrefs)
	// V2.1 桌面增强 API 命名空间（供前端设置页与自绘浮窗零 Wails SDK 通信使用）
	mux.HandleFunc("GET /_desktop/api/status", gw.handleStatus)
	mux.HandleFunc("GET /_desktop/api/events", gw.handleDesktopEvents)
	mux.HandleFunc("GET /_desktop/api/popup-event", gw.handlePopupEvent)
	mux.HandleFunc("POST /_desktop/api/connect", gw.handleConnect)
	mux.HandleFunc("POST /_desktop/api/probe", gw.handleRemoteProbe)
	mux.HandleFunc("POST /_desktop/api/auth/password-login", gw.handleRemotePasswordLogin)
	mux.HandleFunc("POST /_desktop/api/profiles/switch", gw.handleProfileSwitch)
	mux.HandleFunc("POST /_desktop/api/profiles/upsert", gw.handleProfileUpsert)
	mux.HandleFunc("POST /_desktop/api/profiles/delete", gw.handleProfileDelete)
	mux.HandleFunc("POST /_desktop/api/cache/clear", gw.handleCacheClear)
	mux.HandleFunc("POST /_desktop/api/prefs", gw.handlePrefs)
	mux.HandleFunc("POST /_desktop/api/test-popup", gw.handleTestPopup)
	mux.HandleFunc("POST /_desktop/api/open-popup", gw.handleOpenPopup)
	mux.HandleFunc("POST /_desktop/api/open-main", gw.handleOpenMain)
	mux.HandleFunc("POST /_desktop/api/open-url", gw.handleOpenURL)
	mux.HandleFunc("POST /_desktop/api/dismiss-popup", gw.handleDismissPopup)
	mux.HandleFunc("POST /_desktop/api/main/ready", gw.handleMainReady)
	mux.HandleFunc("POST /_desktop/api/main/window", gw.handleMainWindowAction)
	mux.HandleFunc("POST /_desktop/api/popup/ready", gw.handlePopupReady)
	mux.HandleFunc("POST /_desktop/api/popup/drag", gw.handlePopupDrag)
	mux.HandleFunc("POST /_desktop/api/memory/release", gw.handleReleaseMemory)
	mux.HandleFunc("POST /_desktop/api/dnd", gw.handleSetDND)
	mux.HandleFunc("POST /_desktop/api/popup-routing", gw.handleUpdatePopupRouting)
	mux.HandleFunc("POST /_desktop/api/heartbeat", gw.handleTriggerHeartbeat)
	mux.HandleFunc("POST /_desktop/api/update/check", gw.handleUpdateCheck)
	mux.HandleFunc("POST /_desktop/api/update/apply", gw.handleUpdateApply)
	mux.HandleFunc("POST /_desktop/api/autostart", gw.handleSetAutoStart)
	mux.HandleFunc("POST /_desktop/api/restart", gw.handleRestart)
	mux.HandleFunc("GET /_desktop/api/windows-notify", gw.handleWindowsNotifyStatus)
	mux.HandleFunc("PUT /_desktop/api/windows-notify/config", gw.handleWindowsNotifyConfig)
	mux.HandleFunc("POST /_desktop/api/windows-notify/request-access", gw.handleWindowsNotifyRequestAccess)
	mux.HandleFunc("POST /_desktop/api/windows-notify/register-package", gw.handleWindowsNotifyRegisterPackage)
	mux.HandleFunc("POST /_desktop/api/windows-notify/unregister-package", gw.handleWindowsNotifyUnregisterPackage)
	mux.HandleFunc("POST /_desktop/api/windows-notify/open-settings", gw.handleWindowsNotifyOpenSettings)
	mux.HandleFunc("POST /_desktop/api/windows-notify/activate", gw.handleWindowsNotifyActivate)
	mux.HandleFunc("POST /_desktop/api/windows-notify/test", gw.handleWindowsNotifyTest)
	mux.HandleFunc("GET /_desktop/api/onboarding/status", gw.handleOnboardingStatus)
	mux.HandleFunc("POST /_desktop/api/onboarding/mcp-write", gw.handleOnboardingMCPWrite)
	mux.HandleFunc("POST /_desktop/api/onboarding/mcp-test", gw.handleOnboardingMCPTest)
	mux.HandleFunc("POST /_desktop/api/onboarding/install-cli", gw.handleOnboardingInstallCLI)
	mux.HandleFunc("GET /api/blobs/{blobId}", gw.handleBlobProxy)
	mux.HandleFunc("GET /api/blobs/{blobId}/{subpath...}", gw.handleBlobProxy)
	mux.HandleFunc("GET /assets/{subpath...}", gw.handleAssetProxy)
	mux.HandleFunc("/", gw.handleUpstreamProxy)

	gw.httpServer = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		_ = gw.httpServer.Serve(ln)
	}()

	return gw, nil
}

func (g *gatewayServer) shutdown(ctx context.Context) error {
	if g == nil || g.httpServer == nil {
		return nil
	}
	err := g.httpServer.Shutdown(ctx)
	g.proxyTransport.CloseIdleConnections()
	return err
}

func (g *gatewayServer) handleSetupPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(renderSetupPage(g.ctrl.Snapshot())))
}

func (g *gatewayServer) handleAuthCallback(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if !strings.HasPrefix(token, core.PersonalTokenPrefix) {
		http.Error(w, "invalid personal access token", http.StatusBadRequest)
		return
	}
	targetServer := strings.TrimSpace(r.URL.Query().Get("server"))
	if targetServer == "" {
		snap := g.ctrl.Snapshot()
		targetServer = strings.TrimSpace(snap.RemoteURL)
	}
	if targetServer == "" {
		http.Error(w, "remote server is not configured", http.StatusBadRequest)
		return
	}
	profileName := strings.TrimSpace(r.URL.Query().Get("profile"))
	profileLabel := strings.TrimSpace(r.URL.Query().Get("label"))
	activateProfile := r.URL.Query().Get("activate") != "0"
	var connErr error
	if profileName != "" {
		_, connErr = g.ctrl.UpsertProfile(r.Context(), profileName, profileLabel, targetServer, token, activateProfile)
	} else {
		connErr = g.ctrl.SwitchToRemote(r.Context(), targetServer, token, true)
	}
	if connErr != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>Askify Desktop</title><body style="font-family:system-ui,sans-serif;max-width:520px;margin:64px auto;padding:24px;color:#131518"><h2>桌面端授权连接失败</h2><p>%s</p></body></html>`, html.EscapeString(connErr.Error()))
		return
	}
	// 通知正在运行的桌面主窗前端自动刷新鉴权与实例状态，无需手动重载页面。
	g.ctrl.PublishDesktopEvent(DesktopClientEvent{Type: "desktop.auth_updated"})
	if r.URL.Query().Get("redirect") == "1" {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	display := strings.TrimSpace(r.URL.Query().Get("display_name"))
	if display == "" {
		display = strings.TrimSpace(r.URL.Query().Get("username"))
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>Askify Desktop</title><body style="font-family:system-ui,sans-serif;max-width:520px;margin:64px auto;padding:24px;color:#131518;background:#f4f2ee"><h2>桌面端登录成功</h2><p>已为账号 <strong>%s</strong> 签发设备令牌并自动连接远端工作台。你现在可以关闭此浏览器标签页并回到 Askify 桌面端。</p></body></html>`, html.EscapeString(display))
}

func (g *gatewayServer) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeDesktopJSON(w, http.StatusOK, g.ctrl.Snapshot())
}

func (g *gatewayServer) handleConnect(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Mode   string `json:"mode"`
		Server string `json:"server"`
		Token  string `json:"token"`
		Save   *bool  `json:"save,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeDesktopJSON(w, http.StatusBadRequest, map[string]string{"error": "请求体 JSON 格式错误"})
		return
	}
	save := true
	if payload.Save != nil {
		save = *payload.Save
	}

	switch strings.ToLower(strings.TrimSpace(payload.Mode)) {
	case "remote":
		if err := g.ctrl.SwitchToRemote(r.Context(), payload.Server, payload.Token, save); err != nil {
			writeDesktopJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
	case "local":
		if err := g.ctrl.SwitchToLocal(r.Context(), save); err != nil {
			writeDesktopJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	default:
		writeDesktopJSON(w, http.StatusBadRequest, map[string]string{"error": "mode 必须为 remote 或 local"})
		return
	}
	writeDesktopJSON(w, http.StatusOK, g.ctrl.Snapshot())
}

func (g *gatewayServer) handleCacheClear(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	if err := g.ctrl.ClearCache(); err != nil {
		writeDesktopJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeDesktopJSON(w, http.StatusOK, g.ctrl.Snapshot())
}

func (g *gatewayServer) handlePrefs(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload PrefsPatch
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeDesktopJSON(w, http.StatusBadRequest, map[string]string{"error": "请求体 JSON 格式错误"})
		return
	}
	if err := g.ctrl.UpdatePrefs(payload); err != nil {
		if strings.Contains(err.Error(), "无效的") {
			writeDesktopJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeDesktopJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeDesktopJSON(w, http.StatusOK, g.ctrl.Snapshot())
}

func (g *gatewayServer) handlePopupEvent(w http.ResponseWriter, r *http.Request) {
	ev := g.ctrl.LatestPopup()
	if ev == nil {
		writeDesktopJSON(w, http.StatusNotFound, map[string]string{"error": "暂无桌面弹窗事件"})
		return
	}
	writeDesktopJSON(w, http.StatusOK, ev)
}

func (g *gatewayServer) handleTestPopup(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Kind string `json:"kind,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload)
	}
	ev := g.ctrl.TriggerTestPopup(payload.Kind)
	writeDesktopJSON(w, http.StatusOK, ev)
}

func (g *gatewayServer) handleOpenPopup(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		ItemID   string            `json:"item_id"`
		Title    string            `json:"title,omitempty"`
		Project  string            `json:"project,omitempty"`
		ItemKind core.ItemKind     `json:"item_kind,omitempty"`
		Priority core.ItemPriority `json:"priority,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload)
	}
	if strings.TrimSpace(payload.ItemID) == "" {
		writeDesktopJSON(w, http.StatusBadRequest, map[string]string{"error": "item_id is required"})
		return
	}
	ev := g.ctrl.OpenItemPopup(payload.ItemID, payload.Title, payload.Project, payload.ItemKind, payload.Priority)
	writeDesktopJSON(w, http.StatusOK, ev)
}

func (g *gatewayServer) handleOpenMain(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		ItemID string `json:"item_id,omitempty"`
		Target string `json:"target,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload)
	}
	if strings.EqualFold(strings.TrimSpace(payload.Target), "browser") {
		if targetURL := g.ctrl.BuildItemBrowserURL(payload.ItemID); targetURL != "" {
			if err := g.ctrl.RequestOpenURL(targetURL); err == nil {
				g.ctrl.RequestDismissPopup()
				writeDesktopJSON(w, http.StatusOK, map[string]any{"ok": true, "target": "browser", "url": targetURL})
				return
			}
		}
	}
	g.ctrl.RequestOpenMain(payload.ItemID)
	writeDesktopJSON(w, http.StatusOK, map[string]any{"ok": true, "target": "desktop"})
}

func (g *gatewayServer) handleOpenURL(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeDesktopJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid open-url payload"})
		return
	}
	if err := g.ctrl.RequestOpenURL(payload.URL); err != nil {
		if errors.Is(err, ErrInvalidExternalURL) {
			writeDesktopJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeDesktopJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeDesktopJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (g *gatewayServer) handleDismissPopup(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	g.ctrl.RequestDismissPopup()
	writeDesktopJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (g *gatewayServer) handleMainReady(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	g.ctrl.RequestMainReady()
	writeDesktopJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (g *gatewayServer) handleReleaseMemory(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Target string `json:"target,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload)
	}
	g.ctrl.RequestReleaseMemory(payload.Target)
	writeDesktopJSON(w, http.StatusOK, g.ctrl.Snapshot())
}

func (g *gatewayServer) handleSetDND(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Enabled         bool `json:"enabled"`
		DurationMinutes int  `json:"duration_minutes,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeDesktopJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid dnd payload"})
		return
	}
	dur := time.Duration(0)
	if payload.Enabled && payload.DurationMinutes > 0 {
		dur = time.Duration(payload.DurationMinutes) * time.Minute
	}
	if err := g.ctrl.SetDND(payload.Enabled, dur); err != nil {
		writeDesktopJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeDesktopJSON(w, http.StatusOK, g.ctrl.Snapshot())
}

func (g *gatewayServer) handleUpdatePopupRouting(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Mode             core.DesktopPopupRoutingMode `json:"mode,omitempty"`
		ActiveDeviceID   string                       `json:"active_device_id,omitempty"`
		ActiveDeviceName string                       `json:"active_device_name,omitempty"`
		ClaimSelf        bool                         `json:"claim_self,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeDesktopJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid popup routing payload"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()

	var err error
	if payload.ClaimSelf {
		_, err = g.ctrl.ClaimPopupOwnership(ctx)
	} else {
		_, err = g.ctrl.UpdateRemotePopupRouting(ctx, payload.Mode, payload.ActiveDeviceID, payload.ActiveDeviceName)
	}
	if err != nil {
		writeDesktopJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeDesktopJSON(w, http.StatusOK, g.ctrl.Snapshot())
}

func (g *gatewayServer) handleTriggerHeartbeat(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	_, _ = g.ctrl.SendHeartbeat(ctx)
	writeDesktopJSON(w, http.StatusOK, g.ctrl.Snapshot())
}

// handleDesktopEvents 向本地主窗前端推送纯桌面控制事件（如 desktop.focus_item / desktop.navigate_tab），
// 使点击通知或弹窗跳转条目免于整页 SetURL 硬重载白屏，同时保持前后端零 Wails JS 绑定。
func (g *gatewayServer) handleDesktopEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeDesktopJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := g.ctrl.SubscribeDesktopEvents()
	defer unsub()

	_, _ = io.WriteString(w, "event: ready\ndata: {}\n\n")
	flusher.Flush()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			raw, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: desktop\ndata: %s\n\n", raw); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (g *gatewayServer) handlePopupReady(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		ID     string `json:"id,omitempty"`
		Width  int    `json:"width,omitempty"`
		Height int    `json:"height,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload)
	}
	g.ctrl.RequestPopupReady(payload.ID, payload.Width, payload.Height)
	writeDesktopJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (g *gatewayServer) handlePopupDrag(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	g.ctrl.RequestDragPopup()
	writeDesktopJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (g *gatewayServer) handleMainWindowAction(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeDesktopJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid window action payload"})
		return
	}
	if err := g.ctrl.RequestMainWindowAction(payload.Action); err != nil {
		writeDesktopJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	snap := g.ctrl.Snapshot()
	writeDesktopJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"maximised": snap.MainWindowMaximised,
	})
}

func (g *gatewayServer) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	_, _ = g.ctrl.CheckForUpdate(r.Context())
	writeDesktopJSON(w, http.StatusOK, g.ctrl.Snapshot())
}

func (g *gatewayServer) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	if _, err := g.ctrl.StartApplyUpdate(); err != nil {
		writeDesktopJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeDesktopJSON(w, http.StatusAccepted, g.ctrl.Snapshot())
}

func (g *gatewayServer) handleSetAutoStart(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4*1024)).Decode(&payload); err != nil {
		writeDesktopJSON(w, http.StatusBadRequest, map[string]string{"error": "请求体 JSON 无效"})
		return
	}
	if _, err := g.ctrl.SetAutoStart(payload.Enabled); err != nil {
		status := http.StatusInternalServerError
		if !g.ctrl.AutoStartStatus().Supported {
			status = http.StatusNotImplemented
		}
		writeDesktopJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeDesktopJSON(w, http.StatusOK, g.ctrl.Snapshot())
}

func (g *gatewayServer) handleRestart(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	if err := g.ctrl.RestartSelf(); err != nil {
		writeDesktopJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeDesktopJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (g *gatewayServer) verifyDesktopMutation(w http.ResponseWriter, r *http.Request) bool {
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if !strings.HasPrefix(ct, "application/json") {
		writeDesktopJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Content-Type 必须为 application/json"})
		return false
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, g.host) {
			writeDesktopJSON(w, http.StatusForbidden, map[string]string{"error": "跨源请求被拒绝"})
			return false
		}
	} else if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
		u, err := url.Parse(ref)
		if err != nil || !strings.EqualFold(u.Host, g.host) {
			writeDesktopJSON(w, http.StatusForbidden, map[string]string{"error": "非法来源请求被拒绝"})
			return false
		}
	}
	return true
}

func (g *gatewayServer) handleBlobProxy(w http.ResponseWriter, r *http.Request) {
	targetURL, token, blobDriver, localKind, connected := g.ctrl.activeUpstream()
	if !connected {
		writeDesktopJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop gateway not connected"})
		return
	}

	blobID := r.PathValue("blobId")
	subPath := r.PathValue("subpath")

	// 本机内嵌 + 本地磁盘 BlobStore 无需二次磁盘拷贝；不合法 ID、显式下载请求（保留 Content-Disposition 与 ?format=）或无尾斜杠目录归档直接透传。
	if (localKind == LocalKindEmbedded && blobDriver == "local") || blob.ValidateBlobID(blobID) != nil || strings.TrimSpace(r.URL.Query().Get("download")) != "" {
		g.proxyTo(w, r, targetURL, token)
		return
	}
	if strings.HasPrefix(blobID, "d-") && subPath == "" && !strings.HasSuffix(r.URL.Path, "/") {
		g.proxyTo(w, r, targetURL, token)
		return
	}

	cacheSubPath := subPath
	if strings.HasPrefix(blobID, "d-") && subPath == "" && strings.HasSuffix(r.URL.Path, "/") {
		// 区分目录归档入口页（/api/blobs/d-xxx/）与无尾斜杠路径，确保离线可读且不污染 302 语义。
		cacheSubPath = "__archive_index__"
	}

	g.ctrl.mu.RLock()
	diskCache := g.ctrl.cache
	g.ctrl.mu.RUnlock()
	if diskCache == nil {
		g.proxyTo(w, r, targetURL, token)
		return
	}

	upstreamPath := r.URL.EscapedPath()
	fetchFn := func(ctx context.Context) (*cache.FetchResult, error) {
		upReq, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL+upstreamPath, nil)
		if err != nil {
			return nil, err
		}
		if token != "" {
			upReq.Header.Set("Authorization", "Bearer "+token)
		}
		// 刻意不透传 Range / If-* / Cookie，确保首次完整回源落盘，后续 Range/HEAD 由本地 DiskCache 响应。
		resp, err := g.blobClient.Do(upReq)
		if err != nil {
			return nil, err
		}
		return &cache.FetchResult{
			StatusCode:  resp.StatusCode,
			ContentType: resp.Header.Get("Content-Type"),
			Header:      resp.Header,
			Body:        resp.Body,
		}, nil
	}

	if err := diskCache.ServeOrFetch(w, r, blobID, cacheSubPath, fetchFn); err != nil {
		writeDesktopJSON(w, http.StatusBadGateway, map[string]string{
			"error": fmt.Sprintf("读取资产失败: %v", err),
		})
	}
}

// handleAssetProxy 将前端带内容哈希的 /assets/* 静态资源接入本地 DiskCache：
// 远端模式首次拉取后即落盘，后续重启桌面或打开弹窗完全零远端请求，并携带 immutable 强缓存头。
func (g *gatewayServer) handleAssetProxy(w http.ResponseWriter, r *http.Request) {
	targetURL, token, _, localKind, connected := g.ctrl.activeUpstream()
	if !connected {
		writeDesktopJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop gateway not connected"})
		return
	}
	// 本机内嵌服务直接由内存 embed.FS 提供，无需二次写磁盘。
	if localKind == LocalKindEmbedded {
		g.proxyTo(w, r, targetURL, token)
		return
	}

	subPath := r.PathValue("subpath")
	cleanSub, err := blob.CleanSubPath(subPath)
	if err != nil || cleanSub == "" {
		writeDesktopJSON(w, http.StatusBadRequest, map[string]string{"error": "非法静态资源路径"})
		return
	}

	g.ctrl.mu.RLock()
	diskCache := g.ctrl.cache
	g.ctrl.mu.RUnlock()
	if diskCache == nil {
		g.proxyTo(w, r, targetURL, token)
		return
	}

	upstreamPath := r.URL.EscapedPath()
	fetchFn := func(ctx context.Context) (*cache.FetchResult, error) {
		upReq, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL+upstreamPath, nil)
		if err != nil {
			return nil, err
		}
		if token != "" {
			upReq.Header.Set("Authorization", "Bearer "+token)
		}
		// 刻意不透传 Range / If-* / Cookie，确保首次完整回源落盘。
		resp, err := g.blobClient.Do(upReq)
		if err != nil {
			return nil, err
		}
		return &cache.FetchResult{
			StatusCode:  resp.StatusCode,
			ContentType: resp.Header.Get("Content-Type"),
			Header:      resp.Header,
			Body:        resp.Body,
		}, nil
	}

	if err := diskCache.ServeOrFetchAsset(w, r, cleanSub, fetchFn); err != nil {
		writeDesktopJSON(w, http.StatusBadGateway, map[string]string{
			"error": fmt.Sprintf("读取静态资源失败: %v", err),
		})
	}
}

func (g *gatewayServer) handleUpstreamProxy(w http.ResponseWriter, r *http.Request) {
	targetURL, token, _, _, connected := g.ctrl.activeUpstream()
	if !connected {
		if wantsHTMLNavigation(r) {
			http.Redirect(w, r, "/_desktop/setup", http.StatusFound)
			return
		}
		writeDesktopJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop gateway not connected"})
		return
	}
	// 兜底保护：若桌面壳 WebView 直接导航到 /api/auth/dingtalk/start 且未携带 desktop_callback，
	// 自动注入指向本机回环网关的 /_desktop/auth/callback?...&redirect=1，防止 OAuth 完成后 WebView 脱离桌面网关导致顶部实例切换与桌面壳能力丢失。
	if r.Method == http.MethodGet && r.URL.Path == "/api/auth/dingtalk/start" && strings.TrimSpace(r.URL.Query().Get("desktop_callback")) == "" {
		r = g.withDesktopDingTalkCallback(r, targetURL)
	}
	g.proxyTo(w, r, targetURL, token)
}

func (g *gatewayServer) withDesktopDingTalkCallback(r *http.Request, targetURL string) *http.Request {
	snap := g.ctrl.Snapshot()
	cbParams := url.Values{}
	cbParams.Set("server", targetURL)
	cbParams.Set("activate", "1")
	cbParams.Set("redirect", "1")
	if active := strings.TrimSpace(snap.ActiveProfile); active != "" {
		cbParams.Set("profile", active)
		for _, p := range snap.Profiles {
			if p.Name == active && strings.TrimSpace(p.Label) != "" {
				cbParams.Set("label", strings.TrimSpace(p.Label))
				break
			}
		}
	}
	desktopCB := strings.TrimRight(g.baseURL, "/") + "/_desktop/auth/callback?" + cbParams.Encode()
	cloned := r.Clone(r.Context())
	u := *r.URL
	q := u.Query()
	q.Set("desktop_callback", desktopCB)
	u.RawQuery = q.Encode()
	cloned.URL = &u
	return cloned
}

func (g *gatewayServer) proxyTo(w http.ResponseWriter, r *http.Request, targetURL, token string) {
	target, err := url.Parse(targetURL)
	if err != nil {
		writeDesktopJSON(w, http.StatusBadGateway, map[string]string{"error": "无效的上游地址"})
		return
	}

	proxy := &httputil.ReverseProxy{
		Transport:     g.proxyTransport,
		FlushInterval: -1, // 确保 /api/events SSE 零缓冲逐帧实时下发
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
			// 清理本地回环 Cookie，统一通过服务端 Bearer Token 鉴权，避免浏览器层免密泄露或干扰。
			pr.Out.Header.Del("Cookie")
			if token != "" {
				pr.Out.Header.Set("Authorization", "Bearer "+token)
			}
		},
		ErrorHandler: func(rw http.ResponseWriter, req *http.Request, proxyErr error) {
			if wantsHTMLNavigation(req) {
				rw.Header().Set("Content-Type", "text/html; charset=utf-8")
				rw.WriteHeader(http.StatusBadGateway)
				_, _ = fmt.Fprintf(rw, `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>连接中断 — askify</title><body style="font-family:system-ui,-apple-system,sans-serif;max-width:560px;margin:64px auto;padding:24px;color:#131518;background:#f4f2ee"><h2 style="margin:0 0 8px">暂时无法连接到控制面</h2><p style="color:#5c616a;font-size:14px;line-height:1.6">%s</p><p style="margin-top:20px"><a href="/_desktop/setup" style="display:inline-block;padding:8px 16px;border-radius:8px;background:#1b6c80;color:#fff;text-decoration:none;font-size:14px">打开连接与缓存设置</a> <a href="/" style="display:inline-block;margin-left:8px;padding:8px 16px;border-radius:8px;border:1px solid #d4d1c9;color:#131518;text-decoration:none;font-size:14px">重试</a></p></body></html>`,
					html.EscapeString(proxyErr.Error()))
				return
			}
			writeDesktopJSON(rw, http.StatusBadGateway, map[string]string{
				"error": fmt.Sprintf("上游服务不可达: %v", proxyErr),
			})
		},
	}

	proxy.ServeHTTP(w, r)
}

func wantsHTMLNavigation(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/mcp") {
		return false
	}
	accept := strings.ToLower(r.Header.Get("Accept"))
	return strings.Contains(accept, "text/html") || accept == "" || strings.Contains(accept, "*/*")
}

func writeDesktopJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
