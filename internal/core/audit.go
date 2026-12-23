package core

import (
	"strings"
	"time"
)

// AuditCategory 表示敏感操作审计日志的一级分类。
type AuditCategory string

const (
	AuditCategoryAuth        AuditCategory = "auth"
	AuditCategoryShare       AuditCategory = "share"
	AuditCategorySecurity    AuditCategory = "security"
	AuditCategoryDestructive AuditCategory = "destructive"
	AuditCategorySystem      AuditCategory = "system"
)

// IsValid 判断审计分类是否合法。
func (c AuditCategory) IsValid() bool {
	switch c {
	case AuditCategoryAuth, AuditCategoryShare, AuditCategorySecurity, AuditCategoryDestructive, AuditCategorySystem:
		return true
	default:
		return false
	}
}

// AuditResult 表示敏感操作的执行结果。
type AuditResult string

const (
	AuditResultSuccess AuditResult = "success"
	AuditResultDenied  AuditResult = "denied"
	AuditResultFailed  AuditResult = "failed"
)

// IsValid 判断审计结果枚举是否合法。
func (r AuditResult) IsValid() bool {
	switch r {
	case AuditResultSuccess, AuditResultDenied, AuditResultFailed:
		return true
	default:
		return false
	}
}

// AuditLogEntry 表示一条只追加、不可篡改的敏感操作审计轨迹。
type AuditLogEntry struct {
	ID            string         `json:"id"`
	CreatedAt     time.Time      `json:"created_at"`
	Category      AuditCategory  `json:"category"`
	Action        string         `json:"action"`
	Result        AuditResult    `json:"result"`
	ActorUserID   string         `json:"actor_user_id,omitempty"`
	ActorUsername string         `json:"actor_username,omitempty"`
	ActorRole     string         `json:"actor_role,omitempty"`
	AuthSource    string         `json:"auth_source,omitempty"`
	TokenID       string         `json:"token_id,omitempty"`
	DeviceID      string         `json:"device_id,omitempty"`
	DeviceName    string         `json:"device_name,omitempty"`
	DeviceFPHash  string         `json:"device_fp_hash,omitempty"`
	ClientIPHash  string         `json:"client_ip_hash,omitempty"`
	UserAgent     string         `json:"user_agent,omitempty"`
	TargetType    string         `json:"target_type,omitempty"`
	TargetID      string         `json:"target_id,omitempty"`
	Summary       string         `json:"summary,omitempty"`
	Meta          map[string]any `json:"meta,omitempty"`
}

// AuditQuery 定义审计日志的分页检索与导出筛选条件。
type AuditQuery struct {
	From        time.Time
	To          time.Time
	Category    string
	Action      string
	Result      string
	ActorUserID string
	ActorQuery  string
	TargetType  string
	Query       string
	Page        int
	PageSize    int
}

// NormalizePagination 统一分页边界。
func (q AuditQuery) NormalizePagination() (page, pageSize, offset int) {
	page = max(q.Page, 1)
	pageSize = q.PageSize
	if pageSize <= 0 {
		pageSize = 50
	}
	pageSize = min(pageSize, 500)
	offset = (page - 1) * pageSize
	return page, pageSize, offset
}

// AuditListResult 返回分页后的审计日志与分类计数。
type AuditListResult struct {
	Entries        []*AuditLogEntry `json:"entries"`
	Total          int              `json:"total"`
	Page           int              `json:"page"`
	PageSize       int              `json:"page_size"`
	CategoryCounts map[string]int   `json:"category_counts,omitempty"`
}

// SanitizeAuditLogEntry 对审计日志执行字段规范化与敏感凭据防泄漏清洗。
func SanitizeAuditLogEntry(in AuditLogEntry, now time.Time) AuditLogEntry {
	out := in
	if strings.TrimSpace(out.ID) == "" {
		out.ID = newPrefixedID("aud")
	} else {
		out.ID = clampText(strings.TrimSpace(out.ID), 64)
	}
	if out.CreatedAt.IsZero() {
		out.CreatedAt = now.UTC()
	} else {
		out.CreatedAt = out.CreatedAt.UTC()
	}
	if !out.Category.IsValid() {
		out.Category = AuditCategorySystem
	}
	out.Action = sanitizeSlug(out.Action, 64, "unknown")
	if !out.Result.IsValid() {
		out.Result = AuditResultSuccess
	}
	out.ActorUserID = clampText(strings.TrimSpace(out.ActorUserID), 64)
	out.ActorUsername = clampText(strings.TrimSpace(out.ActorUsername), 64)
	out.ActorRole = sanitizeSlug(out.ActorRole, 24, "")
	out.AuthSource = sanitizeSlug(out.AuthSource, 24, "")
	out.TokenID = clampText(strings.TrimSpace(out.TokenID), 32)
	out.DeviceID = clampText(strings.TrimSpace(out.DeviceID), 64)
	out.DeviceName = clampText(strings.TrimSpace(out.DeviceName), 64)
	out.DeviceFPHash = clampText(strings.TrimSpace(out.DeviceFPHash), 64)
	out.ClientIPHash = clampText(strings.TrimSpace(out.ClientIPHash), 64)
	out.UserAgent = clampText(strings.TrimSpace(out.UserAgent), 160)
	out.TargetType = sanitizeSlug(out.TargetType, 48, "")
	out.TargetID = clampText(strings.TrimSpace(out.TargetID), 96)
	out.Summary = clampText(strings.TrimSpace(out.Summary), 240)
	out.Meta = sanitizeAuditMeta(out.Meta)
	return out
}

func sanitizeAuditMeta(raw map[string]any) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		key := strings.TrimSpace(k)
		if key == "" || v == nil {
			continue
		}
		if isSensitiveAuditKey(key) {
			out[key] = "[REDACTED]"
			continue
		}
		switch val := v.(type) {
		case string:
			out[key] = clampText(strings.TrimSpace(val), 240)
		case bool, int, int64, float64:
			out[key] = val
		case []string:
			cp := make([]string, 0, min(len(val), 20))
			for _, s := range val {
				if len(cp) >= 20 {
					break
				}
				cp = append(cp, clampText(strings.TrimSpace(s), 96))
			}
			out[key] = cp
		case map[string]any:
			if nested := sanitizeAuditMeta(val); len(nested) > 0 {
				out[key] = nested
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func isSensitiveAuditKey(k string) bool {
	lower := strings.ToLower(strings.TrimSpace(k))
	if lower == "token_id" || lower == "token_prefix" || lower == "token_name" || lower == "has_passcode" {
		return false
	}
	for _, bad := range []string{"password", "secret", "passcode", "token", "cookie", "authorization", "private_key", "api_key", "access_key"} {
		if strings.Contains(lower, bad) {
			return true
		}
	}
	return false
}
