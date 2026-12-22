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

func (g *gatewayServer) handleWindowsNotifyOpenSettings(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	if err := g.ctrl.OpenWindowsNotifySettings(); err != nil {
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
