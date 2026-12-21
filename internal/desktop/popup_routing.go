package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/mudssky/agent-bench/internal/core"
)

const (
	desktopHeartbeatInterval    = 25 * time.Second
	desktopActiveReportMinGap   = 5 * time.Second
	desktopHeartbeatHTTPTimeout = 5 * time.Second
)

// PopupDecisionInput 封装一次桌面端弹窗/提示音放行判定的全部纯数据输入。
type PopupDecisionInput struct {
	Force        bool
	Mode         core.DesktopMode
	SelfDeviceID string
	DNDActive    bool
	ScreenLocked bool
	Routing      *core.DesktopPopupRoutingSnapshot
}

// PopupDecision 表示桌面端是否应当弹出置顶浮窗及原因码。
type PopupDecision struct {
	Allow  bool   `json:"allow"`
	Reason string `json:"reason"` // force | local | allowed | dnd | locked | mute_all | other_device | legacy_fallback
}

// EvaluatePopupDecision 是与平台和 GUI 完全解耦的纯函数判定引擎：
//  1. 手动测试弹窗（Force）直接放行；
//  2. 本机开启勿扰（DND）或系统锁屏时无条件静默；
//  3. 本机单机模式（local）直接放行；
//  4. 远端多设备模式按服务端路由策略（follow_active / single_device / mute_all / all_devices）判定，
//     若尚未拉到路由快照（兼容旧版服务端）则温和回退为放行。
func EvaluatePopupDecision(in PopupDecisionInput) PopupDecision {
	if in.Force {
		return PopupDecision{Allow: true, Reason: "force"}
	}
	if in.DNDActive {
		return PopupDecision{Allow: false, Reason: "dnd"}
	}
	if in.ScreenLocked {
		return PopupDecision{Allow: false, Reason: "locked"}
	}
	if in.Mode == core.DesktopModeLocal {
		return PopupDecision{Allow: true, Reason: "local"}
	}
	if in.Routing == nil {
		return PopupDecision{Allow: true, Reason: "legacy_fallback"}
	}

	selfID := strings.TrimSpace(in.SelfDeviceID)
	switch in.Routing.Mode {
	case core.PopupRoutingMuteAll:
		return PopupDecision{Allow: false, Reason: "mute_all"}
	case core.PopupRoutingAllDevices:
		return PopupDecision{Allow: true, Reason: "allowed"}
	case core.PopupRoutingSingleDevice:
		activeID := strings.TrimSpace(in.Routing.ActiveDeviceID)
		if activeID == "" || activeID == selfID {
			return PopupDecision{Allow: true, Reason: "allowed"}
		}
		return PopupDecision{Allow: false, Reason: "other_device"}
	case core.PopupRoutingFollowActive:
		effID := strings.TrimSpace(in.Routing.EffectiveDeviceID)
		if effID == "" || effID == selfID {
			return PopupDecision{Allow: true, Reason: "allowed"}
		}
		return PopupDecision{Allow: false, Reason: "other_device"}
	default:
		return PopupDecision{Allow: true, Reason: "allowed"}
	}
}

// SetScreenLockChecker 注入操作系统锁屏状态检测函数（Wails 壳注入原生实现，测试可注入 mock）。
func (c *Controller) SetScreenLockChecker(fn func() bool) {
	c.mu.Lock()
	c.screenLockChecker = fn
	c.mu.Unlock()
}

// IsScreenLocked 查询当前操作系统是否处于锁屏状态。
func (c *Controller) IsScreenLocked() bool {
	c.mu.RLock()
	fn := c.screenLockChecker
	c.mu.RUnlock()
	if fn == nil {
		return false
	}
	return fn()
}

// DNDStatus 返回当前本机勿扰模式是否生效以及可选到期时间（RFC3339）。
func (c *Controller) DNDStatus(now time.Time) (bool, string) {
	c.mu.RLock()
	active := c.cfg.Desktop.EffectiveDNDActive(now)
	until := strings.TrimSpace(c.cfg.Desktop.DNDUntil)
	c.mu.RUnlock()
	if !active {
		return false, ""
	}
	return true, until
}

// ShouldAlertNow 综合本机勿扰、系统锁屏与远端多设备路由策略判定是否放行桌面弹窗与原生通知。
func (c *Controller) ShouldAlertNow(force bool) PopupDecision {
	now := time.Now().UTC()
	locked := false
	if !force {
		locked = c.IsScreenLocked()
	}

	c.mu.RLock()
	mode := c.mode
	selfID := strings.TrimSpace(c.cfg.Desktop.DeviceID)
	dndActive := c.cfg.Desktop.EffectiveDNDActive(now)
	var routingCopy *core.DesktopPopupRoutingSnapshot
	if c.remoteRouting != nil {
		cp := *c.remoteRouting
		routingCopy = &cp
	}
	c.mu.RUnlock()

	return EvaluatePopupDecision(PopupDecisionInput{
		Force:        force,
		Mode:         mode,
		SelfDeviceID: selfID,
		DNDActive:    dndActive,
		ScreenLocked: locked,
		Routing:      routingCopy,
	})
}

// SetDND 开关本机勿扰模式（duration <= 0 表示持续勿扰直至手动关闭，>0 表示定时自动恢复），
// 持久化至本机 config.json 并异步上报远端心跳，不影响其他设备弹窗。
func (c *Controller) SetDND(enabled bool, duration time.Duration) error {
	now := time.Now().UTC()
	until := ""
	if enabled && duration > 0 {
		until = now.Add(duration).Format(time.RFC3339)
	}
	en := enabled

	c.mu.Lock()
	c.cfg.Desktop.DNDEnabled = &en
	c.cfg.Desktop.DNDUntil = until
	c.mu.Unlock()

	if err := c.persistDesktopFields(func(fileCfg *core.Config) {
		b := enabled
		fileCfg.Desktop.DNDEnabled = &b
		fileCfg.Desktop.DNDUntil = until
	}); err != nil {
		return err
	}

	c.emitStateChange()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), desktopHeartbeatHTTPTimeout)
		defer cancel()
		_, _ = c.SendHeartbeat(ctx)
	}()
	return nil
}

// MarkActive 在主窗获焦或用户操作时刷新本机最近活跃时间，并节流触发远端心跳以驱动 follow_active 自动跟随。
func (c *Controller) MarkActive() {
	now := time.Now().UTC()
	c.mu.Lock()
	c.lastActiveAt = now
	shouldSend := c.mode == core.DesktopModeRemote &&
		c.state == StateConnected &&
		now.Sub(c.lastActiveReportedAt) >= desktopActiveReportMinGap
	if shouldSend {
		c.lastActiveReportedAt = now
	}
	c.mu.Unlock()

	if shouldSend {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), desktopHeartbeatHTTPTimeout)
			defer cancel()
			_, _ = c.SendHeartbeat(ctx)
		}()
	}
}

func (c *Controller) ensureDeviceIdentityLocked() bool {
	changed := false
	if strings.TrimSpace(c.cfg.Desktop.DeviceID) == "" {
		c.cfg.Desktop.DeviceID = core.GenerateDeviceID()
		changed = true
	}
	if strings.TrimSpace(c.cfg.Desktop.DeviceName) == "" {
		c.cfg.Desktop.DeviceName = c.cfg.Desktop.EffectiveDeviceName()
		changed = true
	}
	if c.lastActiveAt.IsZero() {
		c.lastActiveAt = time.Now().UTC()
	}
	return changed
}

// SendHeartbeat 向远端中心服务端上报当前桌面端的在线、活跃、勿扰与锁屏状态，并同步最新路由快照。
func (c *Controller) SendHeartbeat(ctx context.Context) (*core.DesktopPopupRoutingSnapshot, error) {
	targetURL, token, _, _, connected := c.activeUpstream()
	c.mu.RLock()
	mode := c.mode
	deviceID := strings.TrimSpace(c.cfg.Desktop.DeviceID)
	deviceName := c.cfg.Desktop.EffectiveDeviceName()
	lastActive := c.lastActiveAt
	selfOS := c.selfOS
	selfArch := c.selfArch
	c.mu.RUnlock()

	if !connected || mode != core.DesktopModeRemote || targetURL == "" || deviceID == "" {
		return nil, nil
	}
	if selfOS == "" {
		selfOS = runtime.GOOS
	}
	if selfArch == "" {
		selfArch = runtime.GOARCH
	}
	if lastActive.IsZero() {
		lastActive = time.Now().UTC()
	}
	dndActive, dndUntil := c.DNDStatus(time.Now().UTC())
	locked := c.IsScreenLocked()

	bodyBytes, err := json.Marshal(map[string]any{
		"device_id":      deviceID,
		"name":           deviceName,
		"os":             selfOS,
		"arch":           selfArch,
		"last_active_at": lastActive.UTC().Format(time.RFC3339),
		"dnd_active":     dndActive,
		"dnd_until":      dndUntil,
		"locked":         locked,
	})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(targetURL, "/")+"/api/desktop/devices/heartbeat", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := &http.Client{Timeout: desktopHeartbeatHTTPTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		// 对接旧版服务端时静默跳过，不报错
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("desktop heartbeat returned HTTP %d", resp.StatusCode)
	}

	var snap core.DesktopPopupRoutingSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		return nil, err
	}
	c.applyRemoteRoutingSnapshot(&snap)
	return &snap, nil
}

// ClaimPopupOwnership 将服务端多设备弹窗策略切换为 single_device 并锁定本机接管弹窗；
// 若本机此前处于勿扰模式，自动退出勿扰避免「接管却不弹」的困惑。
func (c *Controller) ClaimPopupOwnership(ctx context.Context) (*core.DesktopPopupRoutingSnapshot, error) {
	if active, _ := c.DNDStatus(time.Now().UTC()); active {
		_ = c.SetDND(false, 0)
	}
	c.mu.Lock()
	c.lastActiveAt = time.Now().UTC()
	deviceID := strings.TrimSpace(c.cfg.Desktop.DeviceID)
	deviceName := c.cfg.Desktop.EffectiveDeviceName()
	c.mu.Unlock()

	return c.UpdateRemotePopupRouting(ctx, core.PopupRoutingSingleDevice, deviceID, deviceName)
}

// UpdateRemotePopupRouting 向中心服务端更新多桌面端弹窗路由策略并同步本地快照。
func (c *Controller) UpdateRemotePopupRouting(
	ctx context.Context,
	routingMode core.DesktopPopupRoutingMode,
	activeDeviceID string,
	activeDeviceName string,
) (*core.DesktopPopupRoutingSnapshot, error) {
	if !routingMode.IsValid() {
		return nil, fmt.Errorf("无效的弹窗路由模式: %s", routingMode)
	}
	targetURL, token, _, _, connected := c.activeUpstream()
	if !connected || targetURL == "" {
		return nil, errors.New("尚未连接到服务端")
	}

	bodyBytes, err := json.Marshal(map[string]any{
		"mode":               routingMode,
		"active_device_id":   strings.TrimSpace(activeDeviceID),
		"active_device_name": strings.TrimSpace(activeDeviceName),
	})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, strings.TrimRight(targetURL, "/")+"/api/desktop/popup-routing", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := &http.Client{Timeout: desktopHeartbeatHTTPTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("更新多设备弹窗路由失败（HTTP %d）", resp.StatusCode)
	}

	var snap core.DesktopPopupRoutingSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		return nil, err
	}
	c.applyRemoteRoutingSnapshot(&snap)
	return &snap, nil
}

func (c *Controller) handleWatcherDesktopRouting(snap *core.DesktopPopupRoutingSnapshot) {
	if snap == nil {
		return
	}
	c.applyRemoteRoutingSnapshot(snap)
}

func (c *Controller) applyRemoteRoutingSnapshot(snap *core.DesktopPopupRoutingSnapshot) {
	if snap == nil {
		return
	}
	cp := *snap
	cp.Devices = append([]core.DesktopDeviceInfo(nil), snap.Devices...)
	c.mu.Lock()
	c.remoteRouting = &cp
	c.mu.Unlock()
	c.emitStateChange()
}

func (c *Controller) startHeartbeatLoop() {
	c.mu.Lock()
	if c.heartbeatStop != nil {
		c.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	c.heartbeatStop = stopCh
	c.mu.Unlock()

	go func() {
		// 首次延迟 1 秒上报，确保远端连接已建立
		initTimer := time.NewTimer(time.Second)
		defer initTimer.Stop()
		select {
		case <-stopCh:
			return
		case <-initTimer.C:
			ctx, cancel := context.WithTimeout(context.Background(), desktopHeartbeatHTTPTimeout)
			_, _ = c.SendHeartbeat(ctx)
			cancel()
		}

		ticker := time.NewTicker(desktopHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), desktopHeartbeatHTTPTimeout)
				_, _ = c.SendHeartbeat(ctx)
				cancel()
			}
		}
	}()
}

func (c *Controller) stopHeartbeatLoop() {
	c.mu.Lock()
	ch := c.heartbeatStop
	c.heartbeatStop = nil
	c.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}
