package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"

	"github.com/mudssky/askify/internal/core"
)

type desktopErrorResp struct {
	Error string `json:"error"`
}

func writeDesktopError(w http.ResponseWriter, status int, msg string) {
	writeDesktopJSON(w, status, desktopErrorResp{Error: msg})
}

// ProfileSummary 向桌面前端与托盘暴露的脱敏命名实例档案（绝不回传明文 Token）。
type ProfileSummary struct {
	Name     string `json:"name"`
	Label    string `json:"label,omitempty"`
	Server   string `json:"server"`
	HasToken bool   `json:"has_token"`
	Active   bool   `json:"active"`
}

func (c *Controller) profileSummariesLocked() (string, []ProfileSummary) {
	keys := c.cfg.SortedProfileKeys()
	if len(keys) == 0 {
		return "", nil
	}
	active := strings.TrimSpace(c.cfg.ActiveProfile)
	out := make([]ProfileSummary, 0, len(keys))
	for _, k := range keys {
		p := c.cfg.Profiles[k]
		out = append(out, ProfileSummary{
			Name:     k,
			Label:    strings.TrimSpace(p.Label),
			Server:   strings.TrimSpace(p.Server),
			HasToken: strings.TrimSpace(p.Token) != "",
			Active:   c.mode == core.DesktopModeRemote && strings.EqualFold(active, k),
		})
	}
	return active, out
}

// SwitchProfile 按键名或显示别名热切换到已保存的命名服务端实例，并持久化 active_profile。
func (c *Controller) SwitchProfile(ctx context.Context, nameOrLabel string) error {
	c.mu.RLock()
	key, prof, ok := c.cfg.ResolveProfile(nameOrLabel)
	var notFoundErr error
	if !ok {
		notFoundErr = c.cfg.UnknownProfileError(nameOrLabel)
	}
	c.mu.RUnlock()
	if !ok {
		return notFoundErr
	}

	if err := c.connectRemote(ctx, prof.Server, prof.Token, false); err != nil {
		return err
	}

	c.mu.Lock()
	c.cfg.ActiveProfile = key
	c.cfg.Server = prof.Server
	c.cfg.Token = prof.Token
	c.configuredMode = core.DesktopModeRemote
	c.cfg.Desktop.Mode = core.DesktopModeRemote
	c.mu.Unlock()

	if err := c.persistDesktopFields(func(fileCfg *core.Config) {
		fileCfg.ActiveProfile = key
		fileCfg.Server = prof.Server
		fileCfg.Token = prof.Token
		fileCfg.Desktop.Mode = core.DesktopModeRemote
	}); err != nil {
		return err
	}
	c.emitStateChange()
	return nil
}

// UpsertProfile 新增或更新命名服务端实例档案并写入 config.json；
// 当 activate 为 true 时立即探测并热切换到该实例。
func (c *Controller) UpsertProfile(
	ctx context.Context,
	name, label, rawServer, rawToken string,
	activate bool,
) (string, error) {
	c.mu.RLock()
	workingCfg := c.cfg
	workingCfg.Profiles = maps.Clone(c.cfg.Profiles)
	c.mu.RUnlock()

	key, err := workingCfg.UpsertProfile(name, label, rawServer, rawToken, activate)
	if err != nil {
		return "", err
	}
	prof := workingCfg.Profiles[key]

	if activate {
		if err := c.connectRemote(ctx, prof.Server, prof.Token, false); err != nil {
			return "", err
		}
	}

	c.mu.Lock()
	c.cfg.Profiles = workingCfg.Profiles
	c.cfg.ActiveProfile = workingCfg.ActiveProfile
	if activate {
		c.cfg.Server = prof.Server
		c.cfg.Token = prof.Token
		c.configuredMode = core.DesktopModeRemote
		c.cfg.Desktop.Mode = core.DesktopModeRemote
	}
	savedProfiles := maps.Clone(c.cfg.Profiles)
	savedActive := c.cfg.ActiveProfile
	c.mu.Unlock()

	if err := c.persistDesktopFields(func(fileCfg *core.Config) {
		fileCfg.Profiles = savedProfiles
		fileCfg.ActiveProfile = savedActive
		if activate {
			fileCfg.Server = prof.Server
			fileCfg.Token = prof.Token
			fileCfg.Desktop.Mode = core.DesktopModeRemote
		}
	}); err != nil {
		return "", err
	}
	c.emitStateChange()
	return key, nil
}

// DeleteProfile 删除指定命名实例档案并持久化到 config.json。
func (c *Controller) DeleteProfile(nameOrLabel string) (string, error) {
	c.mu.Lock()
	key, err := c.cfg.DeleteProfile(nameOrLabel)
	if err != nil {
		c.mu.Unlock()
		return "", err
	}
	savedProfiles := maps.Clone(c.cfg.Profiles)
	savedActive := c.cfg.ActiveProfile
	c.mu.Unlock()

	if err := c.persistDesktopFields(func(fileCfg *core.Config) {
		fileCfg.Profiles = savedProfiles
		fileCfg.ActiveProfile = savedActive
	}); err != nil {
		return "", err
	}
	c.emitStateChange()
	return key, nil
}

func (g *gatewayServer) handleProfileSwitch(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeDesktopError(w, http.StatusBadRequest, "请求体 JSON 格式错误")
		return
	}
	if strings.TrimSpace(payload.Name) == "" {
		writeDesktopError(w, http.StatusBadRequest, "请指定要切换的实例档案名称")
		return
	}
	if err := g.ctrl.SwitchProfile(r.Context(), payload.Name); err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, core.ErrProfileNotFound) {
			status = http.StatusNotFound
		}
		writeDesktopError(w, status, err.Error())
		return
	}
	writeDesktopJSON(w, http.StatusOK, g.ctrl.Snapshot())
}

func (g *gatewayServer) handleProfileUpsert(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Name     string `json:"name"`
		Label    string `json:"label"`
		Server   string `json:"server"`
		Token    string `json:"token"`
		Activate *bool  `json:"activate,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeDesktopError(w, http.StatusBadRequest, "请求体 JSON 格式错误")
		return
	}
	activate := false
	if payload.Activate != nil {
		activate = *payload.Activate
	}
	if _, err := g.ctrl.UpsertProfile(
		r.Context(),
		payload.Name,
		payload.Label,
		payload.Server,
		payload.Token,
		activate,
	); err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, core.ErrInvalidInput) {
			status = http.StatusBadRequest
		}
		writeDesktopError(w, status, fmt.Sprintf("保存实例档案失败: %v", err))
		return
	}
	writeDesktopJSON(w, http.StatusOK, g.ctrl.Snapshot())
}

func (g *gatewayServer) handleProfileDelete(w http.ResponseWriter, r *http.Request) {
	if !g.verifyDesktopMutation(w, r) {
		return
	}
	var payload struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload); err != nil {
		writeDesktopError(w, http.StatusBadRequest, "请求体 JSON 格式错误")
		return
	}
	if _, err := g.ctrl.DeleteProfile(payload.Name); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, core.ErrProfileNotFound) {
			status = http.StatusNotFound
		}
		writeDesktopError(w, status, err.Error())
		return
	}
	writeDesktopJSON(w, http.StatusOK, g.ctrl.Snapshot())
}
