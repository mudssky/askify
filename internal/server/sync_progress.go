package server

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mudssky/agent-bench/internal/core"
)

const (
	syncProgressActiveTTL   = 5 * time.Minute
	syncProgressFinishedTTL = 25 * time.Second
)

type syncProgressEntry struct {
	event     core.SyncProgressEvent
	updatedAt time.Time
}

// syncProgressHub 在内存中保存进行中与刚完成的同步进度，以及当前在线的边缘采集节点数量。
type syncProgressHub struct {
	mu           sync.RWMutex
	entries      map[string]syncProgressEntry
	edgeClients  map[uint64]string
	nextClientID uint64
}

func newSyncProgressHub() *syncProgressHub {
	return &syncProgressHub{
		entries:     map[string]syncProgressEntry{},
		edgeClients: map[uint64]string{},
	}
}

func (h *syncProgressHub) registerEdgeClient(host string) func() {
	h.mu.Lock()
	h.nextClientID++
	id := h.nextClientID
	name := strings.TrimSpace(host)
	if name == "" {
		name = "edge"
	}
	h.edgeClients[id] = name
	h.mu.Unlock()

	return func() {
		h.mu.Lock()
		delete(h.edgeClients, id)
		h.mu.Unlock()
	}
}

func (h *syncProgressHub) onlineEdgeHosts() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	seen := map[string]bool{}
	var out []string
	for _, host := range h.edgeClients {
		if !seen[host] {
			seen[host] = true
			out = append(out, host)
		}
	}
	sort.Strings(out)
	return out
}

func (h *syncProgressHub) record(ev core.SyncProgressEvent, now time.Time) core.SyncProgressEvent {
	ev.SourceID = strings.TrimSpace(ev.SourceID)
	if ev.SourceID == "" {
		ev.SourceID = "unknown"
	}
	ev.Phase = strings.ToLower(strings.TrimSpace(ev.Phase))
	if ev.Phase == "" {
		ev.Phase = "fetching"
	}
	ev.UpdatedAt = now.UTC().Format(time.RFC3339)

	h.mu.Lock()
	h.entries[ev.SourceID] = syncProgressEntry{
		event:     ev,
		updatedAt: now,
	}
	// 当真实边缘数据源开始同步时，清掉占位排队项（__edge_wakeup__）
	if ev.SourceID != "__edge_wakeup__" && ev.Phase != "queued" {
		delete(h.entries, "__edge_wakeup__")
	}
	h.pruneLocked(now)
	h.mu.Unlock()
	return ev
}

func (h *syncProgressHub) list(now time.Time) []core.SyncProgressEvent {
	h.mu.Lock()
	h.pruneLocked(now)
	out := make([]core.SyncProgressEvent, 0, len(h.entries))
	for _, e := range h.entries {
		out = append(out, e.event)
	}
	h.mu.Unlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].SourceID < out[j].SourceID
	})
	return out
}

func (h *syncProgressHub) pruneLocked(now time.Time) {
	for k, e := range h.entries {
		ttl := syncProgressActiveTTL
		if e.event.Phase == "done" || e.event.Phase == "error" {
			ttl = syncProgressFinishedTTL
		}
		if now.Sub(e.updatedAt) > ttl {
			delete(h.entries, k)
		}
	}
}

func (s *Server) recordAndPublishSyncProgress(ev core.SyncProgressEvent) core.SyncProgressEvent {
	now := time.Now().UTC()
	normalized := s.syncProgress.record(ev, now)
	if s.store != nil {
		cp := normalized
		s.store.Bus().Publish(core.Event{
			Type:         core.EventTaskSourceSyncProgress,
			SyncProgress: &cp,
			Timestamp:    now,
		})
	}
	return normalized
}

func (s *Server) notifyEdgeCollectorsQueued(sourceID string, full bool, since string, externalID string, relDir string) int {
	hosts := s.syncProgress.onlineEdgeHosts()
	s.publishTaskSourceSyncRequest(sourceID, full, since, externalID, relDir)
	if len(hosts) == 0 {
		return 0
	}
	modeHint := "拉取"
	if strings.TrimSpace(externalID) != "" {
		modeHint = fmt.Sprintf("刷新工单 %s", strings.TrimSpace(externalID))
	} else if full {
		modeHint = "全量校准"
	}
	targetHint := ""
	if trimmed := strings.TrimSpace(sourceID); trimmed != "" && strings.TrimSpace(externalID) == "" {
		targetHint = fmt.Sprintf("「%s」", trimmed)
	}
	s.recordAndPublishSyncProgress(core.SyncProgressEvent{
		SourceID:   "__edge_wakeup__",
		SourceName: "边缘采集节点",
		Host:       strings.Join(hosts, ", "),
		Phase:      "queued",
		Message:    fmt.Sprintf("已唤醒 %d 台边缘采集节点（%s），等待%s%s…", len(hosts), strings.Join(hosts, ", "), modeHint, targetHint),
	})
	return len(hosts)
}

func (s *Server) handlePostWorkspaceSyncProgress(w http.ResponseWriter, r *http.Request) {
	var ev core.SyncProgressEvent
	if err := decodeJSONBody(r, &ev); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(ev.SourceID) == "" {
		writeJSONError(w, http.StatusBadRequest, "source_id is required")
		return
	}
	saved := s.recordAndPublishSyncProgress(ev)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleGetWorkspaceSyncProgress(w http.ResponseWriter, r *http.Request) {
	items := s.syncProgress.list(time.Now().UTC())
	hosts := s.syncProgress.onlineEdgeHosts()
	writeJSON(w, http.StatusOK, map[string]any{
		"items":      items,
		"edge_hosts": hosts,
		"count":      len(items),
	})
}
