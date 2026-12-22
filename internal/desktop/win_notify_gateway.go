package desktop

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/core"
)

type winNotifyErrResp struct {
	Error string `json:"error"`
}

func (g *gatewayServer) handleWindowsNotifyStatus(w http.ResponseWriter, _ *http.Request) {
	writeDesktopJSON(w, http.StatusOK, g.ctrl.WindowsNotifyStatus())
}

func (g *gatewayServer) handleWindowsNotifyConfig(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload core.WindowsNotifyBridgeConfig
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeDesktopJSON(w, http.StatusBadRequest, winNotifyErrResp{Error: "invalid windows-notify config payload"})
		return
	}
	st, err := g.ctrl.UpdateWindowsNotifyConfig(r.Context(), payload)
	if err != nil {
		writeDesktopJSON(w, http.StatusInternalServerError, winNotifyErrResp{Error: err.Error()})
		return
	}
	writeDesktopJSON(w, http.StatusOK, st)
}

func (g *gatewayServer) handleWindowsNotifyRequestAccess(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	st, err := g.ctrl.RequestWindowsNotifyAccess(r.Context())
	if err != nil {
		writeDesktopJSON(w, http.StatusOK, struct {
			WindowsNotifyBridgeStatus
			Error string `json:"error,omitempty"`
		}{
			WindowsNotifyBridgeStatus: st,
			Error:                     err.Error(),
		})
		return
	}
	writeDesktopJSON(w, http.StatusOK, st)
}

func (g *gatewayServer) handleWindowsNotifyRegisterPackage(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	pkgFullName, st, err := g.ctrl.RegisterWindowsNotifyPackage(r.Context())
	if err != nil {
		low := strings.ToLower(err.Error())
		needDevMode := strings.Contains(low, "0x80073cff") ||
			strings.Contains(low, "developer mode") ||
			strings.Contains(low, "sideload") ||
			strings.Contains(low, "开发人员模式")
		writeDesktopJSON(w, http.StatusOK, struct {
			OK                bool                      `json:"ok"`
			NeedDeveloperMode bool                      `json:"need_developer_mode,omitempty"`
			Error             string                    `json:"error"`
			Status            WindowsNotifyBridgeStatus `json:"status"`
		}{
			OK:                false,
			NeedDeveloperMode: needDevMode,
			Error:             err.Error(),
			Status:            st,
		})
		return
	}
	writeDesktopJSON(w, http.StatusOK, struct {
		OK              bool                      `json:"ok"`
		RestartRequired bool                      `json:"restart_required"`
		PackageFullName string                    `json:"package_full_name,omitempty"`
		Status          WindowsNotifyBridgeStatus `json:"status"`
	}{
		OK:              true,
		RestartRequired: !st.Packaged || (pkgFullName != "" && !strings.EqualFold(st.PackageFullName, pkgFullName)),
		PackageFullName: pkgFullName,
		Status:          st,
	})
}

func (g *gatewayServer) handleWindowsNotifyUnregisterPackage(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	st, err := g.ctrl.UnregisterWindowsNotifyPackage(r.Context())
	if err != nil {
		writeDesktopJSON(w, http.StatusInternalServerError, winNotifyErrResp{Error: err.Error()})
		return
	}
	writeDesktopJSON(w, http.StatusOK, struct {
		OK              bool                      `json:"ok"`
		RestartRequired bool                      `json:"restart_required"`
		Status          WindowsNotifyBridgeStatus `json:"status"`
	}{
		OK:              true,
		RestartRequired: st.Packaged,
		Status:          st,
	})
}

func (g *gatewayServer) handleWindowsNotifyOpenSettings(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Target string `json:"target,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload)
	}
	if err := g.ctrl.OpenWindowsNotifySettings(strings.TrimSpace(payload.Target)); err != nil {
		writeDesktopJSON(w, http.StatusBadRequest, winNotifyErrResp{Error: err.Error()})
		return
	}
	writeDesktopJSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
	}{OK: true})
}

func (g *gatewayServer) handleWindowsNotifyActivate(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		AppID   string `json:"app_id,omitempty"`
		AppName string `json:"app_name,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload)
	}
	if strings.TrimSpace(payload.AppID) == "" && strings.TrimSpace(payload.AppName) == "" {
		writeDesktopJSON(w, http.StatusBadRequest, winNotifyErrResp{Error: "missing app_id or app_name"})
		return
	}
	if err := g.ctrl.ActivateWindowsNotifyApp(payload.AppID, payload.AppName); err != nil {
		writeDesktopJSON(w, http.StatusBadRequest, winNotifyErrResp{Error: err.Error()})
		return
	}
	writeDesktopJSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
	}{OK: true})
}

func (g *gatewayServer) handleWindowsNotifyTest(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		AppID   string `json:"app_id,omitempty"`
		AppName string `json:"app_name,omitempty"`
		Title   string `json:"title,omitempty"`
		Body    string `json:"body,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload)
	}
	appName := strings.TrimSpace(payload.AppName)
	if appName == "" {
		appName = "Slack"
	}
	title := strings.TrimSpace(payload.Title)
	if title == "" {
		title = "测试通知接管"
	}
	rec, st := g.ctrl.SimulateWindowsNotification(r.Context(), core.WindowsCapturedNotification{
		ID:        uint32(time.Now().UnixMilli() % 1000000),
		AppID:     strings.TrimSpace(payload.AppID),
		AppName:   appName,
		Title:     title,
		Body:      strings.TrimSpace(payload.Body),
		CreatedAt: time.Now().UTC(),
	})
	writeDesktopJSON(w, http.StatusOK, struct {
		Record WindowsNotifyRecentRecord `json:"record"`
		Status WindowsNotifyBridgeStatus `json:"status"`
	}{
		Record: rec,
		Status: st,
	})
}
