package server

import (
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mudssky/askify/internal/core"
)

const desktopDeviceOnlineTTL = 90 * time.Second

type desktopDeviceRecord struct {
	userID       string
	deviceID     string
	name         string
	os           string
	arch         string
	lastSeenAt   time.Time
	lastActiveAt time.Time
	dndActive    bool
	dndUntil     string
	locked       bool
}

// desktopDeviceRegistry 在中心控制面内存中维护连接到本服务的桌面端在线心跳与活跃状态。
// 不落盘冗余历史表；超时未心跳（90s）自动视作离线。
type desktopDeviceRegistry struct {
	mu      sync.RWMutex
	devices map[string]*desktopDeviceRecord
	ttl     time.Duration
}

func newDesktopDeviceRegistry() *desktopDeviceRegistry {
	return &desktopDeviceRegistry{
		devices: map[string]*desktopDeviceRecord{},
		ttl:     desktopDeviceOnlineTTL,
	}
}

type desktopHeartbeatRequest struct {
	DeviceID     string `json:"device_id"`
	Name         string `json:"name,omitempty"`
	OS           string `json:"os,omitempty"`
	Arch         string `json:"arch,omitempty"`
	LastActiveAt string `json:"last_active_at,omitempty"`
	DNDActive    bool   `json:"dnd_active"`
	DNDUntil     string `json:"dnd_until,omitempty"`
	Locked       bool   `json:"locked"`
}

type desktopPopupRoutingUpdateRequest struct {
	Mode             core.DesktopPopupRoutingMode `json:"mode"`
	ActiveDeviceID   string                       `json:"active_device_id,omitempty"`
	ActiveDeviceName string                       `json:"active_device_name,omitempty"`
}

func desktopDeviceKey(userID, deviceID string) string {
	u := strings.TrimSpace(userID)
	d := strings.TrimSpace(deviceID)
	if u == "" {
		return d
	}
	return u + "::" + d
}

func (r *desktopDeviceRegistry) heartbeat(req desktopHeartbeatRequest, now time.Time) bool {
	return r.heartbeatForUser("", req, now)
}

func (r *desktopDeviceRegistry) heartbeatForUser(userID string, req desktopHeartbeatRequest, now time.Time) bool {
	id := strings.TrimSpace(req.DeviceID)
	if id == "" {
		return false
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = id
	}
	activeAt := now
	if ts := strings.TrimSpace(req.LastActiveAt); ts != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, ts); err == nil {
			// 防止客户端系统时钟明显超前于服务端
			if parsed.After(now.Add(5 * time.Second)) {
				activeAt = now
			} else {
				activeAt = parsed.UTC()
			}
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	key := desktopDeviceKey(userID, id)
	prev, existed := r.devices[key]
	changed := !existed ||
		prev.name != name ||
		prev.dndActive != req.DNDActive ||
		prev.dndUntil != strings.TrimSpace(req.DNDUntil) ||
		prev.locked != req.Locked ||
		!prev.lastActiveAt.Equal(activeAt)

	r.devices[key] = &desktopDeviceRecord{
		userID:       strings.TrimSpace(userID),
		deviceID:     id,
		name:         name,
		os:           strings.TrimSpace(req.OS),
		arch:         strings.TrimSpace(req.Arch),
		lastSeenAt:   now,
		lastActiveAt: activeAt,
		dndActive:    req.DNDActive,
		dndUntil:     strings.TrimSpace(req.DNDUntil),
		locked:       req.Locked,
	}
	// 定期清理长时间离线的陈旧条目（>24h）
	staleCutoff := now.Add(-24 * time.Hour)
	for k, rec := range r.devices {
		if k != key && rec.lastSeenAt.Before(staleCutoff) {
			delete(r.devices, k)
		}
	}
	return changed
}

func (r *desktopDeviceRegistry) removeUser(userID string) {
	u := strings.TrimSpace(userID)
	if u == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, rec := range r.devices {
		if rec.userID == u {
			delete(r.devices, k)
		}
	}
}

func (r *desktopDeviceRegistry) deviceNameByIDForUser(userID, id string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if rec, ok := r.devices[desktopDeviceKey(userID, id)]; ok {
		return rec.name
	}
	return ""
}

// activeOnlineCount 返回当前在线、未锁屏且未开启勿扰的活跃桌面端数量（供通知智能单点路由判定）。
func (r *desktopDeviceRegistry) activeOnlineCount(now time.Time) int {
	return r.activeOnlineCountForUser("", now)
}

func (r *desktopDeviceRegistry) activeOnlineCountForUser(userID string, now time.Time) int {
	targetUser := strings.TrimSpace(userID)
	r.mu.RLock()
	defer r.mu.RUnlock()
	count := 0
	for _, rec := range r.devices {
		if targetUser != "" && rec.userID != targetUser {
			continue
		}
		if now.Sub(rec.lastSeenAt) <= r.ttl && !rec.dndActive && !rec.locked {
			count++
		}
	}
	return count
}

// snapshot 计算当前在线桌面端清单及最终生效的弹窗接收设备（effective_device_id）。
func (r *desktopDeviceRegistry) snapshot(cfg core.DesktopPopupRoutingConfig, now time.Time) core.DesktopPopupRoutingSnapshot {
	return r.snapshotForUser("", cfg, now)
}

func (r *desktopDeviceRegistry) snapshotForUser(userID string, cfg core.DesktopPopupRoutingConfig, now time.Time) core.DesktopPopupRoutingSnapshot {
	mode := cfg.EffectiveMode()
	targetUser := strings.TrimSpace(userID)

	r.mu.RLock()
	devices := make([]core.DesktopDeviceInfo, 0, len(r.devices))
	var bestRec *desktopDeviceRecord
	activeName := strings.TrimSpace(cfg.ActiveDeviceName)

	for _, rec := range r.devices {
		if targetUser != "" && rec.userID != targetUser {
			continue
		}
		online := now.Sub(rec.lastSeenAt) <= r.ttl
		if !online {
			continue
		}
		if rec.deviceID == cfg.ActiveDeviceID && rec.name != "" {
			activeName = rec.name
		}
		devices = append(devices, core.DesktopDeviceInfo{
			DeviceID:     rec.deviceID,
			Name:         rec.name,
			OS:           rec.os,
			Arch:         rec.arch,
			LastSeenAt:   rec.lastSeenAt.UTC().Format(time.RFC3339),
			LastActiveAt: rec.lastActiveAt.UTC().Format(time.RFC3339),
			DNDActive:    rec.dndActive,
			DNDUntil:     rec.dndUntil,
			Locked:       rec.locked,
			Online:       true,
		})

		// follow_active 仅从在线、未勿扰且未锁屏的设备中挑选最近活跃者
		if !rec.dndActive && !rec.locked {
			if bestRec == nil || rec.lastActiveAt.After(bestRec.lastActiveAt) ||
				(rec.lastActiveAt.Equal(bestRec.lastActiveAt) && rec.lastSeenAt.After(bestRec.lastSeenAt)) {
				bestRec = rec
			}
		}
	}
	r.mu.RUnlock()

	sort.Slice(devices, func(i, j int) bool {
		if devices[i].LastActiveAt != devices[j].LastActiveAt {
			return devices[i].LastActiveAt > devices[j].LastActiveAt
		}
		return devices[i].Name < devices[j].Name
	})

	effID := ""
	effName := ""
	switch mode {
	case core.PopupRoutingSingleDevice:
		effID = strings.TrimSpace(cfg.ActiveDeviceID)
		effName = activeName
	case core.PopupRoutingFollowActive:
		if bestRec != nil {
			effID = bestRec.deviceID
			effName = bestRec.name
		}
	case core.PopupRoutingMuteAll, core.PopupRoutingAllDevices:
		effID = ""
		effName = ""
	}

	return core.DesktopPopupRoutingSnapshot{
		Mode:                mode,
		ActiveDeviceID:      strings.TrimSpace(cfg.ActiveDeviceID),
		ActiveDeviceName:    activeName,
		EffectiveDeviceID:   effID,
		EffectiveDeviceName: effName,
		Devices:             devices,
		UpdatedAt:           cfg.UpdatedAt,
	}
}

func (s *Server) desktopRoutingSnapshotForUser(userID string) core.DesktopPopupRoutingSnapshot {
	cfg := s.store.GetDesktopPopupRoutingForUser(userID)
	return s.desktopDevices.snapshotForUser(userID, cfg, time.Now().UTC())
}

func (s *Server) publishDesktopRouting(ownerUserID string, snap core.DesktopPopupRoutingSnapshot) {
	if s.store == nil {
		return
	}
	cp := snap
	cp.Devices = append([]core.DesktopDeviceInfo(nil), snap.Devices...)
	s.store.Bus().Publish(core.Event{
		Type:           core.EventDesktopRoutingChanged,
		OwnerUserID:    strings.TrimSpace(ownerUserID),
		DesktopRouting: &cp,
		Timestamp:      time.Now().UTC(),
	})
}

func (s *Server) handleDesktopDeviceHeartbeat(w http.ResponseWriter, r *http.Request) {
	var req desktopHeartbeatRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.DeviceID) == "" {
		writeJSONError(w, http.StatusBadRequest, "device_id is required")
		return
	}

	ownerID := s.ownerScopeFromRequest(r)
	now := time.Now().UTC()
	cfg := s.store.GetDesktopPopupRoutingForUser(ownerID)
	prevSnap := s.desktopDevices.snapshotForUser(ownerID, cfg, now)
	changed := s.desktopDevices.heartbeatForUser(ownerID, req, now)
	nextSnap := s.desktopDevices.snapshotForUser(ownerID, cfg, now)

	// 设备上下线、勿扰/锁屏状态变化或活跃接收设备切换时，广播 SSE 通知该用户的桌面端即时同步
	if changed || prevSnap.EffectiveDeviceID != nextSnap.EffectiveDeviceID {
		s.publishDesktopRouting(ownerID, nextSnap)
	}
	writeJSON(w, http.StatusOK, nextSnap)
}

func (s *Server) handleListDesktopDevices(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.desktopRoutingSnapshotForUser(s.ownerScopeFromRequest(r)))
}

func (s *Server) handleUpdateDesktopPopupRouting(w http.ResponseWriter, r *http.Request) {
	var req desktopPopupRoutingUpdateRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !req.Mode.IsValid() {
		writeJSONError(w, http.StatusBadRequest, "invalid popup routing mode")
		return
	}
	ownerID := s.ownerScopeFromRequest(r)
	activeID := strings.TrimSpace(req.ActiveDeviceID)
	activeName := strings.TrimSpace(req.ActiveDeviceName)
	if activeID != "" && activeName == "" {
		activeName = s.desktopDevices.deviceNameByIDForUser(ownerID, activeID)
	}

	updatedCfg, err := s.store.SetDesktopPopupRoutingForUser(ownerID, core.DesktopPopupRoutingConfig{
		Mode:             req.Mode,
		ActiveDeviceID:   activeID,
		ActiveDeviceName: activeName,
	})
	if err != nil {
		writeStoreError(w, err)
		return
	}
	snap := s.desktopDevices.snapshotForUser(ownerID, updatedCfg, time.Now().UTC())
	s.publishDesktopRouting(ownerID, snap)
	writeJSON(w, http.StatusOK, snap)
}
