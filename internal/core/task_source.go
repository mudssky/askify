package core

import (
	"net/url"
	"strings"
)

const (
	DefaultTaskSourcePollSeconds      = 7200 // 默认 2 小时轮询一次，避免高频请求外部平台
	MinTaskSourcePollSeconds          = 60
	MaxTaskSourcePollSeconds          = 86400 // 上限 24 小时
	DefaultTaskSourceIncludeClosedDay = 30
)

// TaskSourceKind 标识外部只读任务源的平台类型。
type TaskSourceKind string

const (
	TaskSourceGitLab TaskSourceKind = "gitlab"
	TaskSourceGitea  TaskSourceKind = "gitea"
	TaskSourceGitHub TaskSourceKind = "github"
)

// IsValid 检查平台类型是否为受支持的枚举值。
func (k TaskSourceKind) IsValid() bool {
	switch k {
	case TaskSourceGitLab, TaskSourceGitea, TaskSourceGitHub:
		return true
	default:
		return false
	}
}

// TaskStatusLabelMap 定义每个标准看板列对应的标签别名列表（大小写不敏感）。
type TaskStatusLabelMap struct {
	Todo       []string `json:"todo,omitempty"`
	InProgress []string `json:"in_progress,omitempty"`
	Blocked    []string `json:"blocked,omitempty"`
	Completed  []string `json:"completed,omitempty"`
}

// TaskPriorityLabelMap 定义每个优先级（P0-P3）对应的标签别名列表（大小写不敏感）。
type TaskPriorityLabelMap struct {
	P0 []string `json:"p0,omitempty"`
	P1 []string `json:"p1,omitempty"`
	P2 []string `json:"p2,omitempty"`
	P3 []string `json:"p3,omitempty"`
}

// TaskBoardMappingConfig 声明配置驱动的标签→看板状态/优先级映射规则与可选自定义标签列。
type TaskBoardMappingConfig struct {
	StatusLabels   TaskStatusLabelMap   `json:"status_labels,omitempty"`
	PriorityLabels TaskPriorityLabelMap `json:"priority_labels,omitempty"`
	CustomColumns  []string             `json:"custom_columns,omitempty"`
}

// TaskSourceConfig 声明单个外部只读任务源（如自托管 GitLab / Gitea / GitHub）的连接与同步参数。
// Token 仅在服务端配置文件持久化，对外状态 API 严禁回传明文 Token。
type TaskSourceConfig struct {
	ID                  string                 `json:"id"`
	Name                string                 `json:"name"`
	Kind                TaskSourceKind         `json:"kind"`
	Enabled             *bool                  `json:"enabled,omitempty"`
	BaseURL             string                 `json:"base_url"`
	Token               string                 `json:"token,omitempty"`
	Scopes              []string               `json:"scopes,omitempty"` // 默认 ["assigned_to_me", "created_by_me"]
	ProjectIDs          []string               `json:"project_ids,omitempty"`
	GroupIDs            []string               `json:"group_ids,omitempty"`
	FilterLabels        []string               `json:"filter_labels,omitempty"`
	IncludeClosedDays   *int                   `json:"include_closed_days,omitempty"` // <=0 表示不拉取已关闭项，默认 30 天
	IncludeSystemNotes  bool                   `json:"include_system_notes,omitempty"`
	PollIntervalSeconds *int                   `json:"poll_interval_seconds,omitempty"` // nil=默认 7200s(2h)，0=仅手动同步
	Mapping             TaskBoardMappingConfig `json:"mapping,omitempty"`
}

// EffectiveEnabled 返回该数据源是否启用（未显式设置时默认 true）。
func (c TaskSourceConfig) EffectiveEnabled() bool {
	if c.Enabled == nil {
		return true
	}
	return *c.Enabled
}

// EffectiveScopes 返回生效的 Issue 拉取范围列表（默认合并「指派给我 + 我创建的」）。
// 当包含 "all"（拉取所选项目/群组内全部 Issue）时直接归一为 ["all"]，避免重复请求。
func (c TaskSourceConfig) EffectiveScopes() []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range c.Scopes {
		s := strings.ToLower(strings.TrimSpace(raw))
		if s == "all" {
			return []string{"all"}
		}
		switch s {
		case "assigned_to_me", "created_by_me":
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	if len(out) == 0 {
		return []string{"assigned_to_me", "created_by_me"}
	}
	return out
}

// EffectiveIncludeClosedDays 返回同步近 N 天内已关闭 Issue 的天数（默认 30 天，显式设为 0 表示仅拉取打开状态）。
func (c TaskSourceConfig) EffectiveIncludeClosedDays() int {
	if c.IncludeClosedDays == nil {
		return DefaultTaskSourceIncludeClosedDay
	}
	if *c.IncludeClosedDays < 0 {
		return 0
	}
	if *c.IncludeClosedDays > 365 {
		return 365
	}
	return *c.IncludeClosedDays
}

// EffectivePollIntervalSeconds 返回后台轮询间隔秒数（未设置默认 7200 秒即 2 小时；显式 0 表示仅手动同步；非零范围 [60, 86400]）。
func (c TaskSourceConfig) EffectivePollIntervalSeconds() int {
	if c.PollIntervalSeconds == nil {
		return DefaultTaskSourcePollSeconds
	}
	v := *c.PollIntervalSeconds
	if v <= 0 {
		return 0
	}
	if v < MinTaskSourcePollSeconds {
		return MinTaskSourcePollSeconds
	}
	if v > MaxTaskSourcePollSeconds {
		return MaxTaskSourcePollSeconds
	}
	return v
}

// NormalizedBaseURL 规范化并校验 BaseURL（仅允许 http/https，移除末尾斜杠）。
func (c TaskSourceConfig) NormalizedBaseURL() string {
	raw := strings.TrimSpace(c.BaseURL)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return ""
	}
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/")
}

// WorkspaceID 返回该外部任务源在中心 SQLite 工作区投影中的稳定虚拟工作区 ID。
func (c TaskSourceConfig) WorkspaceID() string {
	id := strings.TrimSpace(c.ID)
	if id == "" {
		return ""
	}
	return "src-" + id
}

// Clone 深拷贝外部任务源配置，避免切片与指针别名串改。
func (c TaskSourceConfig) Clone() TaskSourceConfig {
	cp := c
	if c.Enabled != nil {
		b := *c.Enabled
		cp.Enabled = &b
	}
	if c.IncludeClosedDays != nil {
		d := *c.IncludeClosedDays
		cp.IncludeClosedDays = &d
	}
	if c.PollIntervalSeconds != nil {
		p := *c.PollIntervalSeconds
		cp.PollIntervalSeconds = &p
	}
	cp.Scopes = append([]string(nil), c.Scopes...)
	cp.ProjectIDs = append([]string(nil), c.ProjectIDs...)
	cp.GroupIDs = append([]string(nil), c.GroupIDs...)
	cp.FilterLabels = append([]string(nil), c.FilterLabels...)
	cp.Mapping = c.Mapping.Clone()
	return cp
}

// Clone 深拷贝看板标签映射配置。
func (m TaskBoardMappingConfig) Clone() TaskBoardMappingConfig {
	return TaskBoardMappingConfig{
		StatusLabels: TaskStatusLabelMap{
			Todo:       append([]string(nil), m.StatusLabels.Todo...),
			InProgress: append([]string(nil), m.StatusLabels.InProgress...),
			Blocked:    append([]string(nil), m.StatusLabels.Blocked...),
			Completed:  append([]string(nil), m.StatusLabels.Completed...),
		},
		PriorityLabels: TaskPriorityLabelMap{
			P0: append([]string(nil), m.PriorityLabels.P0...),
			P1: append([]string(nil), m.PriorityLabels.P1...),
			P2: append([]string(nil), m.PriorityLabels.P2...),
			P3: append([]string(nil), m.PriorityLabels.P3...),
		},
		CustomColumns: append([]string(nil), m.CustomColumns...),
	}
}
