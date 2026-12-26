package workspace

// FrameworkKind 标识工作区所使用的任务/Spec 框架类型。
type FrameworkKind string

const (
	FrameworkFernFlow FrameworkKind = "fernflow"
	FrameworkTrellis  FrameworkKind = "trellis"
	FrameworkHybrid   FrameworkKind = "hybrid"
	FrameworkBuiltin  FrameworkKind = "builtin"
	FrameworkGitLab   FrameworkKind = "gitlab"
	FrameworkGitea    FrameworkKind = "gitea"
	FrameworkGitHub   FrameworkKind = "github"

	// AllWorkspacesID 表示跨全部已同步工作区（含内置项目、本地仓库与外部任务源）的全局聚合视角虚拟 ID。
	AllWorkspacesID = "__all__"

	// BuiltinWorkspacesID 表示仅聚合 askify 内置原生可写项目（kind=builtin）的虚拟 ID。
	BuiltinWorkspacesID = "__builtin__"

	// LocalWorkspacesID 表示仅聚合本地与跨机同步的 FernFlow/Trellis 仓库（不含内置与外部 Issue 源）的虚拟 ID。
	LocalWorkspacesID = "__local__"

	// ExternalWorkspacesID 表示仅聚合外部 Issue 任务源（GitLab / Gitea / GitHub）并按 external_id 自动去重的虚拟 ID。
	ExternalWorkspacesID = "__external__"

	// UnassignedFilterValue 表示筛选「未指派负责人」任务的特殊哨兵值。
	UnassignedFilterValue = "__unassigned__"
)

// WorkspaceSummary 描述单个已同步工作区的轻量摘要（用于列表与切换器）。
type WorkspaceSummary struct {
	ID            string        `json:"id"`
	OwnerUserID   string        `json:"owner_user_id,omitempty"`
	Name          string        `json:"name"`
	Description   string        `json:"description,omitempty"`
	RelPath       string        `json:"rel_path,omitempty"`
	RepoKey       string        `json:"repo_key,omitempty"`
	Kind          FrameworkKind `json:"kind"`
	DataDirName   string        `json:"data_dir_name"`
	SourceHost    string        `json:"source_host,omitempty"`
	SourceMode    string        `json:"source_mode,omitempty"` // "builtin" | "local" | "remote" | "external" | "aggregate"
	LastSyncedAt  string        `json:"last_synced_at,omitempty"`
	CreatedAt     string        `json:"created_at,omitempty"`
	UpdatedAt     string        `json:"updated_at,omitempty"`
	HasTasks      bool          `json:"has_tasks"`
	HasSpecs      bool          `json:"has_specs"`
	HasRoadmaps   bool          `json:"has_roadmaps"`
	HasTelemetry  bool          `json:"has_telemetry"`
	ActiveTasks   int           `json:"active_tasks"`
	ArchivedTasks int           `json:"archived_tasks"`
	SpecCount     int           `json:"spec_count"`
	RoadmapCount  int           `json:"roadmap_count"`
	EventCount    int           `json:"event_count"`
}

// TaskNode 描述一条本地或外部任务源的任务（含活跃与归档）及其子任务树节点。
type TaskNode struct {
	WorkspaceID         string              `json:"workspace_id,omitempty"`
	WorkspaceName       string              `json:"workspace_name,omitempty"`
	SourceKind          string              `json:"source_kind,omitempty"`
	ExternalID          string              `json:"external_id,omitempty"`
	ExternalURL         string              `json:"external_url,omitempty"`
	DirName             string              `json:"dir_name"`
	RelDir              string              `json:"rel_dir"`                 // 相对 tasks/ 根路径（如 12-19-foo 或 archive/2026-12/12-13-bar）
	ArchiveMonth        string              `json:"archive_month,omitempty"` // 归档月份（如 2026-12）
	ID                  string              `json:"id"`
	Name                string              `json:"name"`
	Title               string              `json:"title"`
	Description         string              `json:"description,omitempty"`
	Status              string              `json:"status"`
	Priority            string              `json:"priority,omitempty"`
	Scope               string              `json:"scope,omitempty"`
	Author              string              `json:"author,omitempty"`
	Assignee            string              `json:"assignee,omitempty"`
	Roadmap             string              `json:"roadmap,omitempty"`
	Milestone           string              `json:"milestone,omitempty"`
	Checkpoint          string              `json:"checkpoint,omitempty"`
	EffectiveCheckpoint string              `json:"effective_checkpoint,omitempty"` // "required" | "none"
	Labels              []string            `json:"labels,omitempty"`
	Parent              string              `json:"parent,omitempty"`
	DependsOn           []string            `json:"depends_on,omitempty"`
	Repos               []string            `json:"repos,omitempty"`
	Branch              string              `json:"branch,omitempty"`
	ExternalRef         *RoadmapExternalRef `json:"external_ref,omitempty"`
	CreatedAt           string              `json:"created_at,omitempty"`
	UpdatedAt           string              `json:"updated_at,omitempty"`
	CompletedAt         string              `json:"completed_at,omitempty"`
	Docs                []string            `json:"docs,omitempty"` // 存在的 Markdown 文档相对路径（含 prd.md / design.md / issue.md / comments.md）
	SourceHost          string              `json:"source_host,omitempty"`
	Archived            bool                `json:"archived,omitempty"`
	Children            []*TaskNode         `json:"children,omitempty"`
}

// ArchiveMonthStat 汇总某个归档月份下的任务数。
type ArchiveMonthStat struct {
	Month string `json:"month"`
	Count int    `json:"count"`
}

// TaskStats 汇总工作区任务按状态、优先级、来源与归档月份的分布。
type TaskStats struct {
	Total         int                `json:"total"`
	Active        int                `json:"active"`
	Archived      int                `json:"archived"`
	ByStatus      map[string]int     `json:"by_status"`
	ByPriority    map[string]int     `json:"by_priority"`
	BySource      map[string]int     `json:"by_source,omitempty"`
	ArchiveMonths []ArchiveMonthStat `json:"archive_months"`
}

// TaskFilter 过滤工作区任务（支持活跃/归档切换、按月、时间范围、多维多选过滤、排序与正文检索）。
type TaskFilter struct {
	Archived   *bool
	Month      string
	Status     string // 兼容旧单值查询参数；非空时会合并进 Statuses
	Statuses   []string
	Sources    []string
	Priorities []string
	Labels     []string
	Assignees  []string
	Repos      []string
	Milestones []string
	TimeField  string // updated_at（默认）| created_at | completed_at
	Since      string // YYYY-MM-DD 或 RFC3339
	Until      string // YYYY-MM-DD 或 RFC3339
	Sort       string // default | updated_desc | created_desc | priority
	Query      string
	Limit      int
	Offset     int
}

// TaskListResult 返回分页/筛选后的任务列表与服务端真实总数。
type TaskListResult struct {
	Tasks  []*TaskNode        `json:"tasks"`
	Months []ArchiveMonthStat `json:"months"`
	Total  int                `json:"total"`
	Count  int                `json:"count"`
}

// SpecDoc 描述单篇 Spec 文档的静态元信息与健康指标。
type SpecDoc struct {
	WorkspaceID    string   `json:"workspace_id,omitempty"`
	WorkspaceName  string   `json:"workspace_name,omitempty"`
	RelPath        string   `json:"rel_path"`
	Title          string   `json:"title"`
	Status         string   `json:"status"`
	Scope          string   `json:"scope,omitempty"`
	Repos          []string `json:"repos,omitempty"`
	LastVerified   string   `json:"last_verified,omitempty"`
	HasFrontmatter bool     `json:"has_frontmatter"`
	LegacyFormat   bool     `json:"legacy_format,omitempty"` // 老 Trellis 无 YAML Frontmatter 规范
	SizeBytes      int64    `json:"size_bytes"`
	LineCount      int      `json:"line_count"`
	Oversized      bool     `json:"oversized,omitempty"`
	TemplateStub   bool     `json:"template_stub,omitempty"`
	Unverified     bool     `json:"unverified,omitempty"`
	Stale          bool     `json:"stale,omitempty"`
	Issues         []string `json:"issues,omitempty"`
	HitCount       int      `json:"hit_count,omitempty"`
	StaleHits      int      `json:"stale_hits,omitempty"`
}

// SpecSummary 汇总 Spec 体检总量与风险分布。
type SpecSummary struct {
	Total           int   `json:"total"`
	Active          int   `json:"active"`
	Deprecated      int   `json:"deprecated"`
	Superseded      int   `json:"superseded"`
	Archived        int   `json:"archived"`
	LegacyCount     int   `json:"legacy_count"`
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
	OversizedDocs []SpecDoc   `json:"oversized_docs"`
	TemplateStubs []SpecDoc   `json:"template_stubs"`
	ZombieSpecs   []SpecDoc   `json:"zombie_specs"`
	HotSpecs      []SpecDoc   `json:"hot_specs"`
	FragileSpecs  []SpecDoc   `json:"fragile_specs"`
	HasTelemetry  bool        `json:"has_telemetry"`
}

// TelemetryEvent 表示一条来自 .runtime/events-YYYY-MM.jsonl 的脱敏调用事件。
type TelemetryEvent struct {
	WorkspaceID   string         `json:"workspace_id,omitempty"`
	WorkspaceName string         `json:"workspace_name,omitempty"`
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
	Key    string  `json:"key"`
	Count  int     `json:"count"`
	Errors int     `json:"errors"`
	AvgMs  float64 `json:"avg_ms"`
}

// NamedCount 表示通用维度计数（宿主 / 错误码 / 任务 / 零命中目录）。
type NamedCount struct {
	Name   string `json:"name"`
	Count  int    `json:"count"`
	Errors int    `json:"errors,omitempty"`
}

// TelemetryFeedbackItem 表示一条来自 FernFlow `task feedback add` 的 Agent 使用体验反馈，
// 状态字段由 `task feedback resolve` 事件折叠得出（默认 "open"）。
type TelemetryFeedbackItem struct {
	EventID        string `json:"event_id"`
	Timestamp      string `json:"ts"`
	WorkspaceID    string `json:"workspace_id,omitempty"`
	WorkspaceName  string `json:"workspace_name,omitempty"`
	TaskID         string `json:"task_id,omitempty"`
	Host           string `json:"host,omitempty"`
	Category       string `json:"category"`
	Severity       string `json:"severity"`
	Status         string `json:"status"`
	ResolvedAt     string `json:"resolved_at,omitempty"`
	ResolutionNote string `json:"resolution_note,omitempty"`
	Summary        string `json:"summary"`
	Cmd            string `json:"cmd,omitempty"`
	Suggestion     string `json:"suggestion,omitempty"`
}

// TelemetryReport 汇总工作区在给定时间窗内的全量调用观测报表。
type TelemetryReport struct {
	Days              int                     `json:"days"`
	TotalEvents       int                     `json:"total_events"`
	SuccessEvents     int                     `json:"success_events"`
	ErrorEvents       int                     `json:"error_events"`
	SuccessRate       float64                 `json:"success_rate"`
	AvgDurationMs     float64                 `json:"avg_duration_ms"`
	P95DurationMs     float64                 `json:"p95_duration_ms"`
	TruncatedCount    int                     `json:"truncated_count"`
	ZeroHitCount      int                     `json:"zero_hit_count"`
	FeedbackCount     int                     `json:"feedback_count"`
	FeedbackOpenCount int                     `json:"feedback_open_count"`
	DailyTrend        []DailyPoint            `json:"daily_trend"`
	ByAction          []ActionStat            `json:"by_action"`
	ByHost            []NamedCount            `json:"by_host"`
	ByTask            []NamedCount            `json:"by_task"`
	ByError           []NamedCount            `json:"by_error"`
	ZeroHitDirs       []NamedCount            `json:"zero_hit_dirs"`
	Feedbacks         []TelemetryFeedbackItem `json:"feedbacks"`
}

// RoadmapExternalRef 映射 FernFlow roadmap-v1 / task-v1 的外部追踪对象只读引用。
type RoadmapExternalRef struct {
	Provider     string `json:"provider,omitempty"`
	Kind         string `json:"kind,omitempty"`
	Ref          string `json:"ref,omitempty"`
	URL          string `json:"url,omitempty"`
	CloseOnMerge *bool  `json:"close_on_merge,omitempty"`
}

// RoadmapMilestone 描述路线图中的单个里程碑（支持 FernFlow 本地定义与外部平台 Milestone 自动投影）。
// 预留 DueDate / Description 字段用于阶段二按需扩展外部平台 Milestone 元数据拉取。
type RoadmapMilestone struct {
	ID                  string              `json:"id"`
	Title               string              `json:"title"`
	TargetVersion       string              `json:"target_version,omitempty"`
	DueDate             string              `json:"due_date,omitempty"`
	Description         string              `json:"description,omitempty"`
	Acceptance          string              `json:"acceptance,omitempty"`
	Checkpoint          string              `json:"checkpoint,omitempty"`
	EffectiveCheckpoint string              `json:"effective_checkpoint,omitempty"` // "required" | "none"
	ExternalRef         *RoadmapExternalRef `json:"external_ref,omitempty"`
	TaskRefs            []string            `json:"tasks,omitempty"`
	DocSection          string              `json:"doc_section,omitempty"`
	Status              string              `json:"status,omitempty"`
	IsBaseline          bool                `json:"is_baseline,omitempty"`
	SortOrder           int                 `json:"sort_order,omitempty"`
	CreatedAt           string              `json:"created_at,omitempty"`
	UpdatedAt           string              `json:"updated_at,omitempty"`
	TotalTasks          int                 `json:"total_tasks"`
	CompletedTasks      int                 `json:"completed_tasks"`
	InProgressTasks     int                 `json:"in_progress_tasks"`
	ArchivedTasks       int                 `json:"archived_tasks"`
	MissingTasks        []string            `json:"missing_tasks,omitempty"`
	ResolvedTasks       []*TaskNode         `json:"resolved_tasks,omitempty"`
}

// Roadmap 描述一条统一路线图（来自内置原生、本地 FernFlow roadmap-v1 或外部 Issue 源按 Milestone 自动投影）。
type Roadmap struct {
	WorkspaceID      string              `json:"workspace_id,omitempty"`
	WorkspaceName    string              `json:"workspace_name,omitempty"`
	SourceKind       string              `json:"source_kind,omitempty"` // builtin | fernflow | gitlab | gitea | github
	Projected        bool                `json:"projected,omitempty"`   // true 表示外部平台 Milestone 自动投影
	Schema           int                 `json:"schema,omitempty"`
	ID               string              `json:"id"`
	Slug             string              `json:"slug,omitempty"`
	Title            string              `json:"title"`
	Description      string              `json:"description,omitempty"`
	Status           string              `json:"status,omitempty"`
	Scope            string              `json:"scope,omitempty"`
	Naming           string              `json:"naming,omitempty"`
	CheckpointPolicy string              `json:"checkpoint_policy,omitempty"`
	CreatedAt        string              `json:"created_at,omitempty"`
	UpdatedAt        string              `json:"updated_at,omitempty"`
	ExternalRef      *RoadmapExternalRef `json:"external_ref,omitempty"`
	DocPath          string              `json:"doc_path,omitempty"`
	DocSummary       string              `json:"doc_summary,omitempty"`
	Milestones       []RoadmapMilestone  `json:"milestones"`
	MilestoneCount   int                 `json:"milestone_count"`
	TotalTasks       int                 `json:"total_tasks"`
	CompletedTasks   int                 `json:"completed_tasks"`
	ArchivedTasks    int                 `json:"archived_tasks"`
}

// Overview 是单个工作区观测页的完整只读快照。
type Overview struct {
	Workspace WorkspaceSummary `json:"workspace"`
	TaskStats TaskStats        `json:"task_stats"`
	TaskTree  []*TaskNode      `json:"task_tree"`
	Tasks     []*TaskNode      `json:"tasks"`
	Roadmaps  []Roadmap        `json:"roadmaps"`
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
	Offset   int
}

// DocResponse 返回已同步至后端 SQLite 的只读任务/Spec 文档内容。
type DocResponse struct {
	WorkspaceID string `json:"workspace_id"`
	Kind        string `json:"kind"` // "task" 或 "spec"
	RelPath     string `json:"rel_path"`
	Title       string `json:"title"`
	Content     string `json:"content"`
	SizeBytes   int64  `json:"size_bytes"`
}

// SyncedDoc 表示单篇待同步进 SQLite 的 Markdown 文档（含内容哈希）。
type SyncedDoc struct {
	Kind        string `json:"kind"` // "task" | "spec"
	RelPath     string `json:"rel_path"`
	TaskRelDir  string `json:"task_rel_dir,omitempty"`
	Title       string `json:"title"`
	Content     string `json:"content"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentHash string `json:"content_hash"`
	MtimeNs     int64  `json:"mtime_ns,omitempty"`
}

// SyncTaskRecord 表示待同步的单个任务记录（含元数据哈希）。
type SyncTaskRecord struct {
	Task        TaskNode `json:"task"`
	ContentHash string   `json:"content_hash"`
	MtimeNs     int64    `json:"mtime_ns,omitempty"`
}

// SyncSpecRecord 表示待同步的单个 Spec 记录（含内容哈希）。
type SyncSpecRecord struct {
	Spec        SpecDoc `json:"spec"`
	ContentHash string  `json:"content_hash"`
	MtimeNs     int64   `json:"mtime_ns,omitempty"`
}

// SyncRoadmapRecord 表示待同步的单个 FernFlow Roadmap 记录（含内容哈希）。
type SyncRoadmapRecord struct {
	Roadmap     Roadmap `json:"roadmap"`
	ContentHash string  `json:"content_hash"`
	MtimeNs     int64   `json:"mtime_ns,omitempty"`
}

// FileStateEntry 记录单文件同步指纹，用于快速增量跳过未变更文件。
type FileStateEntry struct {
	FileKind    string `json:"file_kind"` // task_json | task_doc | spec_doc | roadmap_json | roadmap_doc | event_file
	RelPath     string `json:"rel_path"`
	SizeBytes   int64  `json:"size_bytes"`
	MtimeNs     int64  `json:"mtime_ns"`
	ContentHash string `json:"content_hash"`
}

// SyncWorkspaceMeta 描述待同步工作区的基础身份。
type SyncWorkspaceMeta struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	RelPath     string        `json:"rel_path,omitempty"`
	RepoKey     string        `json:"repo_key,omitempty"`
	ExplicitID  bool          `json:"explicit_id,omitempty"`
	Kind        FrameworkKind `json:"kind"`
	DataDirName string        `json:"data_dir_name"`
	SourceHost  string        `json:"source_host,omitempty"`
	SourceMode  string        `json:"source_mode,omitempty"` // "local" | "remote"
}

// SyncPayload 是本地扫描或跨机 CLI 推送给中心服务端的增量同步批次。
type SyncPayload struct {
	Workspace          SyncWorkspaceMeta   `json:"workspace"`
	UpsertTasks        []SyncTaskRecord    `json:"upsert_tasks,omitempty"`
	UpsertSpecs        []SyncSpecRecord    `json:"upsert_specs,omitempty"`
	UpsertRoadmaps     []SyncRoadmapRecord `json:"upsert_roadmaps,omitempty"`
	UpsertDocs         []SyncedDoc         `json:"upsert_docs,omitempty"`
	UpsertEvents       []TelemetryEvent    `json:"upsert_events,omitempty"`
	UpsertFileStates   []FileStateEntry    `json:"upsert_file_states,omitempty"`
	DeletedTaskDirs    []string            `json:"deleted_task_dirs,omitempty"`
	DeletedExternalIDs []string            `json:"deleted_external_ids,omitempty"` // 远端 404/410 确认已删除的外部工单编号，跨同平台同宿主多规则一并清理
	DeletedSpecPaths   []string            `json:"deleted_spec_paths,omitempty"`
	DeletedRoadmapIDs  []string            `json:"deleted_roadmap_ids,omitempty"`
	DeletedTaskDocs    []string            `json:"deleted_task_docs,omitempty"`
	DeletedSpecDocs    []string            `json:"deleted_spec_docs,omitempty"`
	DeletedRoadmapDocs []string            `json:"deleted_roadmap_docs,omitempty"`
	DeletedEventFiles  []string            `json:"deleted_event_files,omitempty"`
}

// HasChanges 判断增量同步批次是否携带任何新增、更新或删除操作。
func (p SyncPayload) HasChanges() bool {
	return len(p.UpsertTasks) > 0 ||
		len(p.UpsertSpecs) > 0 ||
		len(p.UpsertRoadmaps) > 0 ||
		len(p.UpsertDocs) > 0 ||
		len(p.UpsertEvents) > 0 ||
		len(p.DeletedTaskDirs) > 0 ||
		len(p.DeletedExternalIDs) > 0 ||
		len(p.DeletedSpecPaths) > 0 ||
		len(p.DeletedRoadmapIDs) > 0 ||
		len(p.DeletedTaskDocs) > 0 ||
		len(p.DeletedSpecDocs) > 0 ||
		len(p.DeletedRoadmapDocs) > 0 ||
		len(p.DeletedEventFiles) > 0
}

// SyncResult 汇总一次增量同步的执行统计。
type SyncResult struct {
	WorkspacesSynced    int      `json:"workspaces_synced"`
	WorkspacesCreated   int      `json:"workspaces_created,omitempty"`
	WorkspacesDeleted   int      `json:"workspaces_deleted,omitempty"`
	ChangedWorkspaceIDs []string `json:"changed_workspace_ids,omitempty"`
	TasksUpserted       int      `json:"tasks_upserted"`
	TasksDeleted        int      `json:"tasks_deleted"`
	SpecsUpserted       int      `json:"specs_upserted"`
	SpecsDeleted        int      `json:"specs_deleted"`
	RoadmapsUpserted    int      `json:"roadmaps_upserted,omitempty"`
	RoadmapsDeleted     int      `json:"roadmaps_deleted,omitempty"`
	DocsUpserted        int      `json:"docs_upserted"`
	DocsDeleted         int      `json:"docs_deleted"`
	EventsInserted      int      `json:"events_inserted"`
	ElapsedMs           int64    `json:"elapsed_ms"`
}

// HasChanges 判断本次同步是否在中心投影库产生了实质变更（用于决定是否广播 SSE 刷新事件）。
func (r SyncResult) HasChanges() bool {
	return r.WorkspacesCreated > 0 ||
		r.WorkspacesDeleted > 0 ||
		r.TasksUpserted > 0 ||
		r.TasksDeleted > 0 ||
		r.SpecsUpserted > 0 ||
		r.SpecsDeleted > 0 ||
		r.RoadmapsUpserted > 0 ||
		r.RoadmapsDeleted > 0 ||
		r.DocsUpserted > 0 ||
		r.DocsDeleted > 0 ||
		r.EventsInserted > 0
}

// WorkspaceHashes 返回服务端已保存的指纹映射，供跨机 CLI 计算增量差集。
type WorkspaceHashes struct {
	WorkspaceID string            `json:"workspace_id"`
	Exists      bool              `json:"exists"`
	Hashes      map[string]string `json:"hashes"` // "<file_kind>:<rel_path>" -> content_hash
	EventCount  int               `json:"event_count"`
}
