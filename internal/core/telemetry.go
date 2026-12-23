package core

import (
	"fmt"
	"os"
	"strings"
	"time"
)

const (
	DefaultTelemetryRetentionDays = 90
	MinTelemetryRetentionDays     = 7
	MaxTelemetryRetentionDays     = 365
	telemetryConfigMetaKey        = "telemetry_config"
)

// TelemetryConfig 控制实例级本地遥测开关与滚动保留周期。
// 零外发：仅写入当前实例核心数据库（SQLite / PostgreSQL）。
// RetentionDays == 0 表示永久保留（不自动清理）；正数限制在 [7, 365] 天之间。
type TelemetryConfig struct {
	Enabled       bool `json:"enabled"`
	RetentionDays int  `json:"retention_days"`
	EnvDisabled   bool `json:"env_disabled,omitempty"`
}

// DefaultTelemetryConfig 返回开箱默认的本地遥测配置（启用、90 天滚动保留）。
func DefaultTelemetryConfig() TelemetryConfig {
	return TelemetryConfig{
		Enabled:       true,
		RetentionDays: DefaultTelemetryRetentionDays,
	}
}

// NormalizeTelemetryRetentionDays 规范化遥测保留天数：
//   - 0 表示永久保留（不自动清理）；
//   - 负数回退到默认值（90 天）；
//   - 正数收敛到 [MinTelemetryRetentionDays, MaxTelemetryRetentionDays]（7~365 天）。
func NormalizeTelemetryRetentionDays(days int) int {
	if days == 0 {
		return 0
	}
	if days < 0 {
		return DefaultTelemetryRetentionDays
	}
	if days < MinTelemetryRetentionDays {
		return MinTelemetryRetentionDays
	}
	if days > MaxTelemetryRetentionDays {
		return MaxTelemetryRetentionDays
	}
	return days
}

// NormalizeTelemetryConfig 规范化保留周期范围并应用环境变量覆盖。
func NormalizeTelemetryConfig(cfg TelemetryConfig, envDisabled bool) TelemetryConfig {
	cfg.RetentionDays = NormalizeTelemetryRetentionDays(cfg.RetentionDays)
	cfg.EnvDisabled = envDisabled
	if envDisabled {
		cfg.Enabled = false
	}
	return cfg
}

// IsTelemetryDisabledByEnv 判断当前进程是否通过 ASKIFY_TELEMETRY=0|false|off|no 关闭遥测。
func IsTelemetryDisabledByEnv(getenv func(string) string) bool {
	if getenv == nil {
		getenv = os.Getenv
	}
	v := strings.ToLower(strings.TrimSpace(getenv(EnvKey("TELEMETRY"))))
	switch v {
	case "0", "false", "off", "no", "disabled":
		return true
	default:
		return false
	}
}

// TelemetryEvent 表示单次 Agent CLI / MCP / HTTP / Desktop 调用的严格脱敏遥测事件。
// 红线：严禁包含提问正文、选项文本、文件路径、凭据或任意用户自由文本。
type TelemetryEvent struct {
	ID            string         `json:"id"`
	CreatedAt     time.Time      `json:"created_at"`
	Entry         string         `json:"entry"`
	Agent         string         `json:"agent"`
	Command       string         `json:"command"`
	OK            bool           `json:"ok"`
	ExitCode      int            `json:"exit_code"`
	ErrorCode     string         `json:"error_code,omitempty"`
	DurationMS    int64          `json:"duration_ms"`
	HumanWaitMS   int64          `json:"human_wait_ms,omitempty"`
	AutoReleased  bool           `json:"auto_released,omitempty"`
	AssetKind     string         `json:"asset_kind,omitempty"`
	UserID        string         `json:"user_id,omitempty"`
	Username      string         `json:"username,omitempty"`
	AuthSource    string         `json:"auth_source,omitempty"`
	TokenID       string         `json:"token_id,omitempty"`
	DeviceID      string         `json:"device_id,omitempty"`
	DeviceName    string         `json:"device_name,omitempty"`
	DeviceFPHash  string         `json:"device_fp_hash,omitempty"`
	Host          string         `json:"host,omitempty"`
	OS            string         `json:"os,omitempty"`
	Arch          string         `json:"arch,omitempty"`
	ClientVersion string         `json:"client_version,omitempty"`
	Meta          map[string]any `json:"meta,omitempty"`
}

// TelemetryQuery 定义遥测事件列表与聚合统计的统一筛选条件。
type TelemetryQuery struct {
	From      time.Time
	To        time.Time
	Entry     string
	Agent     string
	Command   string
	ErrorCode string
	UserID    string
	DeviceID  string
	FailOnly  bool
	Page      int
	PageSize  int
}

// NormalizePagination 统一分页边界，防止超大查询拖慢实例。
func (q TelemetryQuery) NormalizePagination() (page, pageSize, offset int) {
	page = max(q.Page, 1)
	pageSize = q.PageSize
	if pageSize <= 0 {
		pageSize = 50
	}
	pageSize = min(pageSize, 200)
	offset = (page - 1) * pageSize
	return page, pageSize, offset
}

// TelemetryListResult 返回分页后的遥测事件明细。
type TelemetryListResult struct {
	Events   []*TelemetryEvent `json:"events"`
	Total    int               `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
}

// TelemetryDailyPoint 表示按天聚合的调用成功/失败趋势点。
type TelemetryDailyPoint struct {
	Date    string `json:"date"`
	Total   int    `json:"total"`
	Success int    `json:"success"`
	Failed  int    `json:"failed"`
}

// TelemetryBucket 表示通用分组计数桶（错误码 / Agent / 入口 / 子命令 / 资产类型）。
type TelemetryBucket struct {
	Key    string `json:"key"`
	Count  int    `json:"count"`
	Failed int    `json:"failed"`
	AvgMS  int64  `json:"avg_ms,omitempty"`
}

// TelemetryDeviceBucket 表示按设备聚合的调用概况。
type TelemetryDeviceBucket struct {
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name,omitempty"`
	Host       string    `json:"host,omitempty"`
	OS         string    `json:"os,omitempty"`
	Arch       string    `json:"arch,omitempty"`
	Count      int       `json:"count"`
	Failed     int       `json:"failed"`
	LastSeenAt time.Time `json:"last_seen_at"`
}

// TelemetryUserBucket 表示按账户聚合的调用概况（管理员视角）。
type TelemetryUserBucket struct {
	UserID     string    `json:"user_id"`
	Username   string    `json:"username,omitempty"`
	Count      int       `json:"count"`
	Failed     int       `json:"failed"`
	LastSeenAt time.Time `json:"last_seen_at"`
}

// TelemetrySummary 返回时间窗口内的遥测汇总 KPI 与多维分布。
type TelemetrySummary struct {
	From              time.Time               `json:"from"`
	To                time.Time               `json:"to"`
	TotalCalls        int                     `json:"total_calls"`
	SuccessCalls      int                     `json:"success_calls"`
	FailedCalls       int                     `json:"failed_calls"`
	SuccessRate       float64                 `json:"success_rate"`
	AvgDurationMS     int64                   `json:"avg_duration_ms"`
	AvgHumanWaitMS    int64                   `json:"avg_human_wait_ms"`
	HumanWaitSamples  int                     `json:"human_wait_samples"`
	AutoReleasedCount int                     `json:"auto_released_count"`
	AutoReleaseRate   float64                 `json:"auto_release_rate"`
	UniqueUsers       int                     `json:"unique_users"`
	UniqueDevices     int                     `json:"unique_devices"`
	Daily             []TelemetryDailyPoint   `json:"daily"`
	TopErrors         []TelemetryBucket       `json:"top_errors"`
	ByAgent           []TelemetryBucket       `json:"by_agent"`
	ByEntry           []TelemetryBucket       `json:"by_entry"`
	ByCommand         []TelemetryBucket       `json:"by_command"`
	ByAssetKind       []TelemetryBucket       `json:"by_asset_kind"`
	ByDevice          []TelemetryDeviceBucket `json:"by_device"`
	ByUser            []TelemetryUserBucket   `json:"by_user"`
}

const (
	telemetryEntryCLI     = "cli"
	telemetryEntryMCP     = "mcp"
	telemetryEntryHTTP    = "http"
	telemetryEntryDesktop = "desktop"
)

var allowedTelemetryEntries = map[string]bool{
	telemetryEntryCLI:     true,
	telemetryEntryMCP:     true,
	telemetryEntryHTTP:    true,
	telemetryEntryDesktop: true,
}

var allowedTelemetryAssetKinds = map[string]bool{
	"":                           true,
	"none":                       true,
	string(ArtifactKindImage):    true,
	string(ArtifactKindHTML):     true,
	string(ArtifactKindMarkdown): true,
	ArtifactKindVideo:            true,
	ArtifactKindModel:            true,
	"model3d":                    true,
	"bundle":                     true,
	"mixed":                      true,
}

// allowedTelemetryMetaKeys 严格限定遥测 meta 允许写入的字段白名单，杜绝误采集正文与路径。
var allowedTelemetryMetaKeys = map[string]bool{
	"flags":          true,
	"option_count":   true,
	"question_count": true,
	"file_count":     true,
	"http_status":    true,
	"source_mode":    true,
	"batch":          true,
	"multi_step":     true,
	"has_session":    true,
	"tool_group":     true,
	"retry_count":    true,
	"wait_mode":      true,
	"decision":       true,
	"kind":           true,
}

// SanitizeTelemetryEvent 对入库前的遥测事件执行白名单清洗、长度截断与零正文校验。
func SanitizeTelemetryEvent(in TelemetryEvent, now time.Time) TelemetryEvent {
	out := in
	if strings.TrimSpace(out.ID) == "" {
		out.ID = newPrefixedID("tel")
	} else {
		out.ID = clampText(strings.TrimSpace(out.ID), 64)
	}
	if out.CreatedAt.IsZero() {
		out.CreatedAt = now.UTC()
	} else {
		out.CreatedAt = out.CreatedAt.UTC()
	}

	entry := strings.ToLower(strings.TrimSpace(out.Entry))
	if !allowedTelemetryEntries[entry] {
		entry = telemetryEntryCLI
	}
	out.Entry = entry

	out.Agent = sanitizeSlug(out.Agent, 32, "unknown")
	out.Command = sanitizeCommandName(out.Command)
	if out.Command == "" {
		out.Command = "unknown"
	}

	if out.OK {
		out.ErrorCode = ""
		if out.ExitCode < 0 {
			out.ExitCode = 0
		}
	} else {
		out.ErrorCode = sanitizeSlug(out.ErrorCode, 48, "unknown_error")
		if out.ExitCode == 0 {
			out.ExitCode = 1
		}
	}

	if out.DurationMS < 0 {
		out.DurationMS = 0
	}
	if out.HumanWaitMS < 0 {
		out.HumanWaitMS = 0
	}

	assetKind := strings.ToLower(strings.TrimSpace(out.AssetKind))
	if !allowedTelemetryAssetKinds[assetKind] {
		assetKind = ""
	}
	out.AssetKind = assetKind

	out.UserID = clampText(strings.TrimSpace(out.UserID), 64)
	out.Username = clampText(strings.TrimSpace(out.Username), 64)
	out.AuthSource = sanitizeSlug(out.AuthSource, 24, "")
	out.TokenID = clampText(strings.TrimSpace(out.TokenID), 32)
	out.DeviceID = clampText(strings.TrimSpace(out.DeviceID), 64)
	out.DeviceName = clampText(strings.TrimSpace(out.DeviceName), 64)
	out.DeviceFPHash = clampText(strings.TrimSpace(out.DeviceFPHash), 64)
	out.Host = clampText(strings.TrimSpace(out.Host), 64)
	out.OS = sanitizeSlug(out.OS, 24, "")
	out.Arch = sanitizeSlug(out.Arch, 24, "")
	out.ClientVersion = clampText(strings.TrimSpace(out.ClientVersion), 48)
	out.Meta = sanitizeTelemetryMeta(out.Meta)
	return out
}

func sanitizeTelemetryMeta(raw map[string]any) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		key := strings.ToLower(strings.TrimSpace(k))
		if !allowedTelemetryMetaKeys[key] || v == nil {
			continue
		}
		if key == "flags" {
			flags := sanitizeFlagList(v)
			if len(flags) > 0 {
				out[key] = flags
			}
			continue
		}
		switch val := v.(type) {
		case bool:
			out[key] = val
		case int:
			out[key] = val
		case int64:
			out[key] = val
		case float64:
			out[key] = val
		case string:
			// 仅保留短枚举标识，剔除看起来像路径或超长文本的值
			s := strings.TrimSpace(val)
			if s == "" || len(s) > 48 || looksLikePathOrSecret(s) {
				continue
			}
			out[key] = s
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func sanitizeFlagList(v any) []string {
	var rawList []string
	switch list := v.(type) {
	case []string:
		rawList = list
	case []any:
		for _, item := range list {
			if s, ok := item.(string); ok {
				rawList = append(rawList, s)
			}
		}
	default:
		return nil
	}
	seen := make(map[string]bool, len(rawList))
	out := make([]string, 0, len(rawList))
	for _, f := range rawList {
		name := strings.TrimSpace(f)
		// 只保留 flag 名称（去除可能带上的 =value）
		if cut, _, ok := strings.Cut(name, "="); ok {
			name = cut
		}
		name = strings.TrimLeft(name, "-")
		name = sanitizeSlug(name, 32, "")
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, "--"+name)
		if len(out) >= 24 {
			break
		}
	}
	return out
}

func sanitizeCommandName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	var b strings.Builder
	prevSpace := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == ':':
			b.WriteRune(r)
			prevSpace = false
		case r == ' ':
			if b.Len() > 0 && !prevSpace {
				b.WriteRune(' ')
				prevSpace = true
			}
		}
		if b.Len() >= 64 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

func sanitizeSlug(raw string, maxLen int, fallback string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return fallback
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			b.WriteRune(r)
		} else if r == ' ' || r == '/' || r == ':' {
			b.WriteRune('_')
		}
		if b.Len() >= maxLen {
			break
		}
	}
	res := strings.Trim(b.String(), "_-.")
	if res == "" {
		return fallback
	}
	return res
}

func looksLikePathOrSecret(s string) bool {
	if strings.Contains(s, "/") || strings.Contains(s, "\\") || strings.Contains(s, "://") {
		return true
	}
	lower := strings.ToLower(s)
	return strings.HasPrefix(lower, "ask_") || strings.HasPrefix(lower, "bearer ") || strings.HasPrefix(lower, "sk-")
}

func clampText(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen])
}

func newPrefixedID(prefix string) string {
	h, err := randomHex(8)
	if err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UTC().UnixNano())
	}
	return prefix + "-" + h
}
