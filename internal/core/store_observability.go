package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

func (s *Store) readStoredTelemetryConfig(fallback TelemetryConfig) TelemetryConfig {
	if s.repo == nil {
		return fallback
	}
	rawDefault, mErr := json.Marshal(fallback)
	if mErr != nil {
		return fallback
	}
	stored, err := s.repo.GetOrCreateShareMeta(telemetryConfigMetaKey, string(rawDefault))
	if err != nil || strings.TrimSpace(stored) == "" {
		return fallback
	}
	parsed := fallback
	if json.Unmarshal([]byte(stored), &parsed) != nil {
		return fallback
	}
	return parsed
}

func (s *Store) loadTelemetryConfig() {
	envDisabled := IsTelemetryDisabledByEnv(os.Getenv)
	cfg := s.readStoredTelemetryConfig(DefaultTelemetryConfig())
	s.mu.Lock()
	s.telemetryCfg = NormalizeTelemetryConfig(cfg, envDisabled)
	s.mu.Unlock()
}

func (s *Store) startTelemetryWorker() {
	if s.telemetryQueue == nil || s.telemetryDone == nil {
		return
	}
	// 启动时同步清理一次历史超期遥测，避免后台 goroutine 与刚启动的调用竞争
	_, _ = s.PruneTelemetry()
	go func() {
		defer close(s.telemetryDone)
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()

		for {
			select {
			case ev, ok := <-s.telemetryQueue:
				if !ok {
					return
				}
				if s.repo != nil {
					_ = s.repo.InsertTelemetryEvent(&ev)
				}
			case <-ticker.C:
				_, _ = s.PruneTelemetry()
			}
		}
	}()
}

func (s *Store) stopTelemetryWorker() {
	if s.telemetryQueue == nil || s.telemetryDone == nil {
		return
	}
	close(s.telemetryQueue)
	<-s.telemetryDone
}

// HashDeviceFP 使用实例级私有盐值对浏览器轻量指纹执行 SHA-256 不可逆哈希。
// 与 share_votes.device_fp_hash 保持同一算法，便于跨已登录 WebUI 与公开分享页排查同一浏览器设备。
func (s *Store) HashDeviceFP(raw string) string {
	fp := strings.TrimSpace(raw)
	if fp == "" {
		return ""
	}
	s.mu.RLock()
	salt := s.shareInstanceSalt
	s.mu.RUnlock()
	sum := sha256.Sum256([]byte("device:" + salt + ":" + fp))
	return hex.EncodeToString(sum[:])
}

// HashClientIP 使用实例级私有盐值对客户端 IP 执行不可逆短哈希（16 位十六进制），零明文 IP 落库。
func (s *Store) HashClientIP(raw string) string {
	ip := strings.TrimSpace(raw)
	if ip == "" {
		return ""
	}
	s.mu.RLock()
	salt := s.shareInstanceSalt
	s.mu.RUnlock()
	sum := sha256.Sum256([]byte("audit-ip:" + salt + ":" + ip))
	return hex.EncodeToString(sum[:8])
}

// GetTelemetryConfig 返回当前生效的实例级遥测配置。
func (s *Store) GetTelemetryConfig() TelemetryConfig {
	s.mu.RLock()
	cfg := s.telemetryCfg
	s.mu.RUnlock()
	return NormalizeTelemetryConfig(cfg, IsTelemetryDisabledByEnv(os.Getenv))
}

// UpdateTelemetryConfig 更新并持久化实例级遥测开关与保留天数。
func (s *Store) UpdateTelemetryConfig(enabled bool, retentionDays int) (TelemetryConfig, error) {
	envDisabled := IsTelemetryDisabledByEnv(os.Getenv)
	persisted := TelemetryConfig{
		Enabled:       enabled,
		RetentionDays: NormalizeTelemetryRetentionDays(retentionDays),
	}
	raw, err := json.Marshal(persisted)
	if err != nil {
		return TelemetryConfig{}, fmt.Errorf("marshal telemetry config: %w", err)
	}
	if s.repo != nil {
		if err := s.repo.SetShareMeta(telemetryConfigMetaKey, string(raw)); err != nil {
			return TelemetryConfig{}, err
		}
	}
	effective := NormalizeTelemetryConfig(persisted, envDisabled)
	s.mu.Lock()
	s.telemetryCfg = effective
	s.mu.Unlock()
	return effective, nil
}

// RecordTelemetryAsync 以非阻塞、静默降级方式入队一条遥测事件；若遥测关闭或队列满则直接丢弃。
func (s *Store) RecordTelemetryAsync(ev TelemetryEvent) {
	if s == nil {
		return
	}
	sanitized := SanitizeTelemetryEvent(ev, s.now().UTC())

	s.mu.RLock()
	if s.closed || !s.telemetryCfg.Enabled || s.telemetryCfg.EnvDisabled || s.telemetryQueue == nil {
		s.mu.RUnlock()
		return
	}
	select {
	case s.telemetryQueue <- sanitized:
	default:
	}
	s.mu.RUnlock()
}

// RecordTelemetrySync 同步写入单条脱敏遥测事件（当遥测关闭时静默跳过并返回 nil）。
func (s *Store) RecordTelemetrySync(ev TelemetryEvent) error {
	if s == nil || s.repo == nil {
		return nil
	}
	cfg := s.GetTelemetryConfig()
	if !cfg.Enabled || cfg.EnvDisabled {
		return nil
	}
	sanitized := SanitizeTelemetryEvent(ev, s.now().UTC())
	return s.repo.InsertTelemetryEvent(&sanitized)
}

// QueryTelemetryEvents 分页查询遥测事件明细。
func (s *Store) QueryTelemetryEvents(q TelemetryQuery) (*TelemetryListResult, error) {
	if s == nil || s.repo == nil {
		return &TelemetryListResult{Events: []*TelemetryEvent{}, Page: 1, PageSize: 50}, nil
	}
	return s.repo.QueryTelemetryEvents(q)
}

// SummarizeTelemetry 聚合查询时间窗口内的遥测统计摘要。
func (s *Store) SummarizeTelemetry(q TelemetryQuery) (*TelemetrySummary, error) {
	if s == nil || s.repo == nil {
		return newTelemetrySummaryAccumulator(q.From, q.To).Build(), nil
	}
	return s.repo.SummarizeTelemetry(q)
}

// PruneTelemetry 按当前配置的保留天数滚动清理过期遥测事件；若 RetentionDays == 0 则永久保留不清理。
func (s *Store) PruneTelemetry() (int64, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	cfg := s.GetTelemetryConfig()
	days := NormalizeTelemetryRetentionDays(cfg.RetentionDays)
	if days == 0 {
		return 0, nil
	}
	cutoff := s.now().UTC().AddDate(0, 0, -days)
	return s.repo.PruneTelemetryEventsBefore(cutoff)
}

// RecordAudit 同步追加写入一条不可篡改的敏感操作审计日志。
func (s *Store) RecordAudit(entry AuditLogEntry) error {
	if s == nil || s.repo == nil {
		return nil
	}
	sanitized := SanitizeAuditLogEntry(entry, s.now().UTC())
	return s.repo.InsertAuditLog(&sanitized)
}

// QueryAuditLogs 分页查询敏感操作审计日志。
func (s *Store) QueryAuditLogs(q AuditQuery) (*AuditListResult, error) {
	if s == nil || s.repo == nil {
		return &AuditListResult{Entries: []*AuditLogEntry{}, Page: 1, PageSize: 50}, nil
	}
	return s.repo.QueryAuditLogs(q)
}
