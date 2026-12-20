package tasksource

import (
	"net/url"
	"strings"

	"github.com/mudssky/agent-bench/internal/core"
)

// DefaultBoardMapping 返回开箱即用的跨源看板状态与优先级标签映射规则。
// 用户在配置中覆盖任意维度时，对应列即以用户配置为准，未配置列自动回退此处默认值。
func DefaultBoardMapping() core.TaskBoardMappingConfig {
	return core.TaskBoardMappingConfig{
		StatusLabels: core.TaskStatusLabelMap{
			Todo:       []string{"todo", "to-do", "backlog", "planned", "planning", "ready", "待办", "规划中"},
			InProgress: []string{"doing", "in progress", "in-progress", "in_progress", "wip", "active", "进行中", "开发中"},
			Blocked:    []string{"blocked", "waiting", "on-hold", "review", "in review", "in-review", "pending-review", "阻塞", "待审", "待审阅"},
			Completed:  []string{"done", "completed", "resolved", "closed", "已完成"},
		},
		PriorityLabels: core.TaskPriorityLabelMap{
			P0: []string{"p0", "urgent", "critical", "blocker", "sev0", "severity::1", "紧急"},
			P1: []string{"p1", "high", "important", "sev1", "severity::2", "高"},
			P2: []string{"p2", "medium", "normal", "sev2", "severity::3", "中"},
			P3: []string{"p3", "low", "minor", "trivial", "sev3", "severity::4", "低"},
		},
	}
}

// EffectiveBoardMapping 将用户自定义映射与默认值按列合并：
// 某列/某优先级只要用户提供了非空别名列表，就完全采用该列表；未提供时回退默认值。
func EffectiveBoardMapping(custom core.TaskBoardMappingConfig) core.TaskBoardMappingConfig {
	def := DefaultBoardMapping()
	pick := func(override, fallback []string) []string {
		cleaned := cleanAliasSlice(override)
		if len(cleaned) > 0 {
			return cleaned
		}
		return fallback
	}
	return core.TaskBoardMappingConfig{
		StatusLabels: core.TaskStatusLabelMap{
			Todo:       pick(custom.StatusLabels.Todo, def.StatusLabels.Todo),
			InProgress: pick(custom.StatusLabels.InProgress, def.StatusLabels.InProgress),
			Blocked:    pick(custom.StatusLabels.Blocked, def.StatusLabels.Blocked),
			Completed:  pick(custom.StatusLabels.Completed, def.StatusLabels.Completed),
		},
		PriorityLabels: core.TaskPriorityLabelMap{
			P0: pick(custom.PriorityLabels.P0, def.PriorityLabels.P0),
			P1: pick(custom.PriorityLabels.P1, def.PriorityLabels.P1),
			P2: pick(custom.PriorityLabels.P2, def.PriorityLabels.P2),
			P3: pick(custom.PriorityLabels.P3, def.PriorityLabels.P3),
		},
		CustomColumns: cleanAliasSlice(custom.CustomColumns),
	}
}

// ResolveStatus 根据外部 Issue 生命周期状态（opened/closed）与标签列表，按配置映射归一化为看板状态与归档标记。
// 冲突判定优先级：closed 态直接归档为 completed；开放态按 blocked > in_progress > completed > todo 判定，未命中默认 planning。
func ResolveStatus(externalState string, labels []string, mapping core.TaskBoardMappingConfig) (status string, archived bool) {
	st := strings.ToLower(strings.TrimSpace(externalState))
	switch st {
	case "closed", "done", "completed", "merged":
		return "completed", true
	}

	eff := EffectiveBoardMapping(mapping)
	normalizedLabels := normalizeLabelCandidates(labels)
	if matchesAnyAlias(normalizedLabels, eff.StatusLabels.Blocked) {
		return "blocked", false
	}
	if matchesAnyAlias(normalizedLabels, eff.StatusLabels.InProgress) {
		return "in_progress", false
	}
	if matchesAnyAlias(normalizedLabels, eff.StatusLabels.Completed) {
		return "completed", false
	}
	if matchesAnyAlias(normalizedLabels, eff.StatusLabels.Todo) {
		return "planning", false
	}
	return "planning", false
}

// ResolvePriority 根据标签列表按 P0 > P1 > P2 > P3 顺序推导最高匹配优先级；未命中返回空串。
func ResolvePriority(labels []string, mapping core.TaskBoardMappingConfig) string {
	eff := EffectiveBoardMapping(mapping)
	normalizedLabels := normalizeLabelCandidates(labels)
	if matchesAnyAlias(normalizedLabels, eff.PriorityLabels.P0) {
		return "P0"
	}
	if matchesAnyAlias(normalizedLabels, eff.PriorityLabels.P1) {
		return "P1"
	}
	if matchesAnyAlias(normalizedLabels, eff.PriorityLabels.P2) {
		return "P2"
	}
	if matchesAnyAlias(normalizedLabels, eff.PriorityLabels.P3) {
		return "P3"
	}
	return ""
}

// SanitizeExternalURL 校验外部跳转链接，仅放行合法的 http/https 地址，拦截 javascript:/data: 等不安全协议。
func SanitizeExternalURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return ""
	}
	return u.String()
}

func cleanAliasSlice(vals []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range vals {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		k := strings.ToLower(s)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, s)
	}
	return out
}

// normalizeLabelCandidates 将每个标签展开为「完整小写 + 兼容 GitLab Scoped Label（foo::bar -> bar）与冒号前缀（status:doing -> doing）」候选集合。
func normalizeLabelCandidates(labels []string) map[string]bool {
	set := map[string]bool{}
	for _, raw := range labels {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == "" {
			continue
		}
		set[norm] = true
		if idx := strings.LastIndex(norm, "::"); idx >= 0 && idx+2 < len(norm) {
			suffix := strings.TrimSpace(norm[idx+2:])
			if suffix != "" {
				set[suffix] = true
			}
		} else if idx := strings.LastIndex(norm, ":"); idx >= 0 && idx+1 < len(norm) {
			suffix := strings.TrimSpace(norm[idx+1:])
			if suffix != "" {
				set[suffix] = true
			}
		}
	}
	return set
}

func matchesAnyAlias(candidates map[string]bool, aliases []string) bool {
	if len(candidates) == 0 || len(aliases) == 0 {
		return false
	}
	for _, alias := range aliases {
		norm := strings.ToLower(strings.TrimSpace(alias))
		if norm != "" && candidates[norm] {
			return true
		}
	}
	return false
}
