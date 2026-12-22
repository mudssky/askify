package core

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultNoticeAutoMergeWindow 未显式指定 dedupe_key 时，同 (source, project, title) 自动折叠的时间窗口。
	DefaultNoticeAutoMergeWindow = 10 * time.Minute
	// DefaultNoticeAlertCooldown 同一折叠组在冷却窗口内重复到来时静默更新计数，不重复弹窗或响铃。
	DefaultNoticeAlertCooldown = 60 * time.Second
	// DefaultNoticeListLimit 通知列表查询的默认单页条数。
	DefaultNoticeListLimit = 50
	// MaxNoticeListLimit 通知列表查询的最大单页条数。
	MaxNoticeListLimit = 200

	// DefaultQuietHoursStart 默认免打扰开始时间（24 小时制 HH:MM）。
	DefaultQuietHoursStart = "23:00"
	// DefaultQuietHoursEnd 默认免打扰结束时间（24 小时制 HH:MM）。
	DefaultQuietHoursEnd = "08:00"
)

// QuietHoursConfig 控制跨设备同步的免打扰时段策略。
// 在免打扰时段内，普通通知与普通待审仍照常落库并进入站内通知中心，但不触发桌面弹窗、音效或外部主动推送；
// 勾选 AllowUrgent 时，error 级别通知与 urgent/转人工待审条目允许穿透免打扰。
type QuietHoursConfig struct {
	Enabled      bool   `json:"enabled"`
	Start        string `json:"start,omitempty"`
	End          string `json:"end,omitempty"`
	Timezone     string `json:"timezone,omitempty"`
	AllowUrgent  bool   `json:"allow_urgent"`
	SummaryOnEnd bool   `json:"summary_on_end"`
}

// DefaultQuietHoursConfig 返回开箱即用的免打扰默认配置（默认关闭，预设 23:00-08:00、允许紧急穿透与结束汇总）。
func DefaultQuietHoursConfig() QuietHoursConfig {
	return QuietHoursConfig{
		Enabled:      false,
		Start:        DefaultQuietHoursStart,
		End:          DefaultQuietHoursEnd,
		Timezone:     "",
		AllowUrgent:  true,
		SummaryOnEnd: true,
	}
}

// NormalizeQuietHoursConfig 填补起止时间默认值并清理空白字符。
func NormalizeQuietHoursConfig(cfg QuietHoursConfig) QuietHoursConfig {
	cfg.Start = strings.TrimSpace(cfg.Start)
	cfg.End = strings.TrimSpace(cfg.End)
	cfg.Timezone = strings.TrimSpace(cfg.Timezone)
	if cfg.Start == "" {
		cfg.Start = DefaultQuietHoursStart
	}
	if cfg.End == "" {
		cfg.End = DefaultQuietHoursEnd
	}
	return cfg
}

// ValidateQuietHoursConfig 校验免打扰时段起止时间格式与 IANA 时区合法性。
func ValidateQuietHoursConfig(cfg QuietHoursConfig) error {
	norm := NormalizeQuietHoursConfig(cfg)
	startMin, err := parseClockMinutes(norm.Start)
	if err != nil {
		return fmt.Errorf("%w: invalid quiet_hours.start %q: %w", ErrInvalidInput, cfg.Start, err)
	}
	endMin, err := parseClockMinutes(norm.End)
	if err != nil {
		return fmt.Errorf("%w: invalid quiet_hours.end %q: %w", ErrInvalidInput, cfg.End, err)
	}
	if norm.Enabled && startMin == endMin {
		return fmt.Errorf("%w: quiet_hours.start and quiet_hours.end cannot be identical", ErrInvalidInput)
	}
	if norm.Timezone != "" {
		if _, err := time.LoadLocation(norm.Timezone); err != nil {
			return fmt.Errorf("%w: invalid quiet_hours.timezone %q", ErrInvalidInput, norm.Timezone)
		}
	}
	return nil
}

// IsActiveAt 判断给定时刻是否处于免打扰时段内（支持跨午夜区间，如 23:00-08:00）。
func (q QuietHoursConfig) IsActiveAt(now time.Time) bool {
	if !q.Enabled {
		return false
	}
	norm := NormalizeQuietHoursConfig(q)
	startMin, err := parseClockMinutes(norm.Start)
	if err != nil {
		return false
	}
	endMin, err := parseClockMinutes(norm.End)
	if err != nil || startMin == endMin {
		return false
	}
	loc := time.Local
	if norm.Timezone != "" {
		if parsed, loadErr := time.LoadLocation(norm.Timezone); loadErr == nil {
			loc = parsed
		}
	}
	localNow := now.In(loc)
	curMin := localNow.Hour()*60 + localNow.Minute()
	if startMin < endMin {
		return curMin >= startMin && curMin < endMin
	}
	// 跨午夜：例如 23:00 -> 08:00，命中 [23:00, 24:00) 或 [00:00, 08:00)
	return curMin >= startMin || curMin < endMin
}

// ShouldSuppressNotice 判断一条单向通知在给定时刻是否应被免打扰静默（仅进站内收件箱、不弹窗不响铃）。
func (q QuietHoursConfig) ShouldSuppressNotice(level NoticeLevel, now time.Time) bool {
	if !q.IsActiveAt(now) {
		return false
	}
	if q.AllowUrgent && level == NoticeError {
		return false
	}
	return true
}

// ShouldSuppressItem 判断一条待审条目在给定时刻是否应被免打扰静默。
func (q QuietHoursConfig) ShouldSuppressItem(item *Item, now time.Time) bool {
	if !q.IsActiveAt(now) {
		return false
	}
	if q.AllowUrgent && item != nil && (item.Priority == PriorityUrgent || item.Escalated) {
		return false
	}
	return true
}

func parseClockMinutes(raw string) (int, error) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 || len(parts[0]) != 2 || len(parts[1]) != 2 {
		return 0, errors.New("expected HH:MM")
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 23 {
		return 0, errors.New("hour out of range 00-23")
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil || m < 0 || m > 59 {
		return 0, errors.New("minute out of range 00-59")
	}
	return h*60 + m, nil
}

// NoticeListFilter 定义查询通知收件箱时的筛选与分页参数。
type NoticeListFilter struct {
	OwnerUserID string      `json:"-"`
	Query       string      `json:"q,omitempty"`
	Level       NoticeLevel `json:"level,omitempty"`
	Source      string      `json:"source,omitempty"`
	Project     string      `json:"project,omitempty"`
	Unread      *bool       `json:"unread,omitempty"`
	Limit       int         `json:"limit,omitempty"`
	Offset      int         `json:"offset,omitempty"`
}

// NoticeListResult 是通知列表查询的统一分页响应结构。
type NoticeListResult struct {
	Notices     []*Notice `json:"notices"`
	Total       int       `json:"total"`
	UnreadCount int       `json:"unread_count"`
	Count       int       `json:"count"`
	Limit       int       `json:"limit"`
	Offset      int       `json:"offset"`
}

// BuildNoticeGroupKey 计算通知的折叠归组键：
// 显式指定 dedupe_key 时优先按 key 归组；未指定时按 (source, project, title) 归一化生成自动折叠键。
func BuildNoticeGroupKey(dedupeKey, source, project, title string) (cleanDedupeKey, groupKey string, explicit bool) {
	cleanDedupeKey = strings.TrimSpace(dedupeKey)
	if cleanDedupeKey != "" {
		return cleanDedupeKey, "key:" + cleanDedupeKey, true
	}
	return "", fmt.Sprintf(
		"auto:%s|%s|%s",
		strings.ToLower(strings.TrimSpace(source)),
		strings.ToLower(strings.TrimSpace(project)),
		strings.ToLower(strings.TrimSpace(title)),
	), false
}

func matchesNoticeFilter(n *Notice, f NoticeListFilter) bool {
	if n == nil {
		return false
	}
	if !OwnerMatches(n.OwnerUserID, f.OwnerUserID) {
		return false
	}
	if f.Level != "" && n.Level != f.Level {
		return false
	}
	if src := strings.TrimSpace(f.Source); src != "" && !strings.EqualFold(n.Source, src) {
		return false
	}
	if proj := strings.TrimSpace(f.Project); proj != "" && !strings.EqualFold(n.Project, proj) {
		return false
	}
	if f.Unread != nil {
		wantRead := !*f.Unread
		if n.Read != wantRead {
			return false
		}
	}
	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" {
		haystack := strings.ToLower(n.Title + "\n" + n.Body + "\n" + n.Project + "\n" + n.Source + "\n" + n.DedupeKey)
		if !strings.Contains(haystack, q) {
			return false
		}
	}
	return true
}
