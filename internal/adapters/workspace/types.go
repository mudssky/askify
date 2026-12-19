package workspace

// FrameworkKind 标识工作区所使用的任务/Spec 框架类型。
type FrameworkKind string

const (
	FrameworkFernFlow FrameworkKind = "fernflow"
	FrameworkTrellis  FrameworkKind = "trellis"
	FrameworkHybrid   FrameworkKind = "hybrid"
)

// WorkspaceSummary 描述单个已发现工作区的轻量摘要（用于列表与切换器）。
type WorkspaceSummary struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	RelPath       string        `json:"rel_path,omitempty"`
	Kind          FrameworkKind `json:"kind"`
	DataDirName   string        `json:"data_dir_name"`
	HasTasks      bool          `json:"has_tasks"`
	HasSpecs      bool          `json:"has_specs"`
	HasTelemetry  bool          `json:"has_telemetry"`
	ActiveTasks   int           `json:"active_tasks"`
	ArchivedTasks int           `json:"archived_tasks"`
	SpecCount     int           `json:"spec_count"`
	EventCount    int           `json:"event_count"`
}

// TaskNode 描述一条 FernFlow / Trellis 任务及其子任务树节点。
type TaskNode struct {
	DirName      string      `json:"dir_name"`
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	Title        string      `json:"title"`
	Description  string      `json:"description,omitempty"`
	Status       string      `json:"status"`
	Priority     string      `json:"priority,omitempty"`
	Scope        string      `json:"scope,omitempty"`
	Assignee     string      `json:"assignee,omitempty"`
	Parent       string      `json:"parent,omitempty"`
	Repos        []string    `json:"repos,omitempty"`
	Branch       string      `json:"branch,omitempty"`
	CreatedAt    string      `json:"created_at,omitempty"`
	CompletedAt  string      `json:"completed_at,omitempty"`
	Docs         []string    `json:"docs,omitempty"` // 存在的 Markdown 文档（如 prd.md / design.md / implement.md）
	Archived     bool        `json:"archived,omitempty"`
	Children     []*TaskNode `json:"children,omitempty"`
}

// TaskStats 汇总工作区任务按状态与优先级的分布。
type TaskStats struct {
	Total      int            `json:"total"`
	Active     int            `json:"active"`
	Archived   int            `json:"archived"`
	ByStatus   map[string]int `json:"by_status"`
	ByPriority map[string]int `json:"by_priority"`
}

// SpecDoc 描述单篇 Spec 文档的静态元信息与健康指标。
type SpecDoc struct {
	RelPath      string   `json:"rel_path"`
	Title        string   `json:"title"`
	Status       string   `json:"status"`
	Scope        string   `json:"scope,omitempty"`
	Repos        []string `json:"repos,omitempty"`
	LastVerified string   `json:"last_verified,omitempty"`
	SizeBytes    int64    `json:"size_bytes"`
	LineCount    int      `json:"line_count"`
	Oversized    bool     `json:"oversized,omitempty"`
	TemplateStub bool     `json:"template_stub,omitempty"`
	Unverified   bool     `json:"unverified,omitempty"`
	Stale        bool     `json:"stale,omitempty"`
	Issues       []string `json:"issues,omitempty"`
	HitCount     int      `json:"hit_count,omitempty"`
	StaleHits    int      `json:"stale_hits,omitempty"`
}

// SpecSummary 汇总 Spec 体检总量与风险分布。
type SpecSummary struct {
	Total           int   `json:"total"`
	Active          int   `json:"active"`
	Deprecated      int   `json:"deprecated"`
	Superseded      int   `json:"superseded"`
	Archived        int   `json:"archived"`
	TotalBytes      int64 `json:"total_bytes"`
	TotalLines      int   `json:"total_lines"`
	OversizedCount  int   `json:"oversized_count"`
	StubCount       int   `json:"stub_count"`
	UnverifiedCount int   `json:"unverified_count"`
	StaleCount      int   `json:"stale_count"`
	ZombieCount     int   `json:"zombie_count"`
	FragileCount    int   `json:"fragile_count"`
}

// SpecReport 包含 Spec 清单、体检摘要与结合运行期日志推导的僵尸/热门/易碎榜。
type SpecReport struct {
	Summary       SpecSummary `json:"summary"`
	Docs          []SpecDoc   `json:"docs"`
	OversizedDocs []SpecDoc   `json:"oversized_docs,omitempty"`
	TemplateStubs []SpecDoc   `json:"template_stubs,omitempty"`
	ZombieSpecs   []SpecDoc   `json:"zombie_specs,omitempty"`
	HotSpecs      []SpecDoc   `json:"hot_specs,omitempty"`
	FragileSpecs  []SpecDoc   `json:"fragile_specs,omitempty"`
	HasTelemetry  bool        `json:"has_telemetry"`
}

// TelemetryEvent 表示一条来自 .runtime/events-YYYY-MM.jsonl 的脱敏调用事件。
type TelemetryEvent struct {
	SchemaVersion int            `json:"schema_version"`
	EventID       string         `json:"event_id"`
	Timestamp     string         `json:"ts"`
	Action        string         `json:"action"`
	Subaction     string         `json:"subaction,omitempty"`
	DurationMs    float64        `json:"duration_ms"`
	OK            bool           `json:"ok"`
	ExitCode      int            `json:"exit_code"`
	ErrorType     string         `json:"error_type,omitempty"`
	ErrorCode     string         `json:"error_code,omitempty"`
	Host          string         `json:"host,omitempty"`
	CwdRel        string         `json:"cwd_rel,omitempty"`
	Scope         string         `json:"scope,omitempty"`
	Repos         []string       `json:"repos,omitempty"`
	TaskID        string         `json:"task_id,omitempty"`
	ArgsSummary   []string       `json:"args_summary,omitempty"`
	Payload       map[string]any `json:"payload,omitempty"`
}

// DailyPoint 表示按自然日聚合的调用量与错误量。
type DailyPoint struct {
	Date   string `json:"date"`
	Total  int    `json:"total"`
	Errors int    `json:"errors"`
}

// ActionStat 表示按命令动作聚合的统计指标。
type ActionStat struct {
	Key        string  `json:"key"`
	Count      int     `json:"count"`
	Errors     int     `json:"errors"`
	AvgMs      float64 `json:"avg_ms"`
}

// NamedCount 表示通用维度计数（宿主 / 错误码 / 任务 / 零命中目录）。
type NamedCount struct {
	Name   string `json:"name"`
	Count  int    `json:"count"`
	Errors int    `json:"errors,omitempty"`
}

// TelemetryReport 汇总工作区在给定时间窗内的全量调用观测报表。
type TelemetryReport struct {
	Days           int            `json:"days"`
	TotalEvents    int            `json:"total_events"`
	SuccessEvents  int            `json:"success_events"`
	ErrorEvents    int            `json:"error_events"`
	SuccessRate    float64        `json:"success_rate"`
	AvgDurationMs  float64        `json:"avg_duration_ms"`
	P95DurationMs  float64        `json:"p95_duration_ms"`
	TruncatedCount int            `json:"truncated_count"`
	ZeroHitCount   int            `json:"zero_hit_count"`
	DailyTrend     []DailyPoint   `json:"daily_trend"`
	ByAction       []ActionStat   `json:"by_action"`
	ByHost         []NamedCount   `json:"by_host"`
	ByTask         []NamedCount   `json:"by_task"`
	ByError        []NamedCount   `json:"by_error"`
	ZeroHitDirs    []NamedCount   `json:"zero_hit_dirs,omitempty"`
}

// Overview 是单个工作区观测页的完整只读快照。
type Overview struct {
	Workspace WorkspaceSummary `json:"workspace"`
	TaskStats TaskStats        `json:"task_stats"`
	TaskTree  []*TaskNode      `json:"task_tree"`
	Tasks     []*TaskNode      `json:"tasks"`
	Specs     SpecReport       `json:"specs"`
	Telemetry TelemetryReport  `json:"telemetry"`
}

// EventFilter 过滤原始脱敏事件下钻列表。
type EventFilter struct {
	Days     int
	Action   string
	OnlyFail bool
	Query    string
	Limit    int
}

// DocResponse 返回受白名单保护的只读任务/Spec 文档内容。
type DocResponse struct {
	WorkspaceID string `json:"workspace_id"`
	Kind        string `json:"kind"` // "task" 或 "spec"
	RelPath     string `json:"rel_path"`
	Title       string `json:"title"`
	Content     string `json:"content"`
	SizeBytes   int64  `json:"size_bytes"`
}
