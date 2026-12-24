package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// ItemKind 描述待审/交互条目的内容形态。
type ItemKind string

const (
	KindVisual    ItemKind = "visual"
	KindPrototype ItemKind = "prototype"
	KindMarkdown  ItemKind = "markdown"
	KindAsk       ItemKind = "ask"
)

// IsValid 判断 ItemKind 是否为受支持的合法枚举值。
func (k ItemKind) IsValid() bool {
	switch k {
	case KindVisual, KindPrototype, KindMarkdown, KindAsk:
		return true
	default:
		return false
	}
}

// ItemStatus 描述条目在 HITL 状态机中的生命周期状态。
type ItemStatus string

const (
	StatusPending          ItemStatus = "pending"
	StatusApproved         ItemStatus = "approved"
	StatusChangesRequested ItemStatus = "changes_requested"
	StatusAnswered         ItemStatus = "answered"
	StatusDismissed        ItemStatus = "dismissed"
	StatusDiscuss          ItemStatus = "discuss"
	StatusTimeoutAuto      ItemStatus = "timeout_auto"
)

// IsTerminal 判断状态是否为终态（已离开 pending）。
func (s ItemStatus) IsTerminal() bool {
	switch s {
	case StatusApproved, StatusChangesRequested, StatusAnswered, StatusDismissed, StatusDiscuss, StatusTimeoutAuto:
		return true
	default:
		return false
	}
}

// IsValid 判断状态值是否合法。
func (s ItemStatus) IsValid() bool {
	return s == StatusPending || s.IsTerminal()
}

// RefType 描述候选资源的引用方式（默认支持上传后的 blob，同时兼容本地路径、外部 URL 与内联文本）。
type RefType string

const (
	RefBlob   RefType = "blob"
	RefPath   RefType = "path"
	RefURL    RefType = "url"
	RefInline RefType = "inline"
)

// IsValid 判断引用类型是否合法。
func (r RefType) IsValid() bool {
	switch r {
	case RefBlob, RefPath, RefURL, RefInline:
		return true
	default:
		return false
	}
}

// RoutingMode 描述服务端决策路由模式。
type RoutingMode string

const (
	ModeManual     RoutingMode = "manual"
	ModeAuto       RoutingMode = "auto"
	ModeSupervisor RoutingMode = "supervisor"
)

// IsValid 判断路由模式是否合法。
func (m RoutingMode) IsValid() bool {
	switch m {
	case ModeManual, ModeAuto, ModeSupervisor:
		return true
	default:
		return false
	}
}

// ItemPriority 描述待审条目在多 Agent 并发队列中的处理优先级。
type ItemPriority string

const (
	PriorityUrgent ItemPriority = "urgent"
	PriorityHigh   ItemPriority = "high"
	PriorityNormal ItemPriority = "normal"
	PriorityLow    ItemPriority = "low"
)

// IsValid 判断优先级值是否合法。
func (p ItemPriority) IsValid() bool {
	switch p {
	case PriorityUrgent, PriorityHigh, PriorityNormal, PriorityLow:
		return true
	default:
		return false
	}
}

// Weight 返回用于队列排序的数值权重（越大越靠前）。
func (p ItemPriority) Weight() int {
	switch p {
	case PriorityUrgent:
		return 3
	case PriorityHigh:
		return 2
	case PriorityNormal:
		return 1
	case PriorityLow:
		return 0
	default:
		return 1
	}
}

// QueueOrder 描述待处理队列的排序策略。
type QueueOrder string

const (
	// QueuePriorityFIFO 先按优先级降序，同优先级按先到先得（最早等待的 Agent 先被解锁）。
	QueuePriorityFIFO QueueOrder = "priority_fifo"
	// QueuePriorityLIFO 先按优先级降序，同优先级最新优先。
	QueuePriorityLIFO QueueOrder = "priority_lifo"
	// QueueFIFO 纯先到先得。
	QueueFIFO QueueOrder = "fifo"
	// QueueLIFO 纯最新优先。
	QueueLIFO QueueOrder = "lifo"
)

// IsValid 判断队列排序策略是否合法。
func (q QueueOrder) IsValid() bool {
	switch q {
	case QueuePriorityFIFO, QueuePriorityLIFO, QueueFIFO, QueueLIFO:
		return true
	default:
		return false
	}
}

// QueueConfig 控制多 Agent 并发队列的排序、自动推进与默认提权规则。
type QueueConfig struct {
	Order             QueueOrder              `json:"order"`
	AutoAdvance       bool                    `json:"auto_advance"`
	BoostEscalated    bool                    `json:"boost_escalated"`
	BoostAsk          bool                    `json:"boost_ask"`
	ProjectPriorities map[string]ItemPriority `json:"project_priorities,omitempty"`
}

// DefaultQueueConfig 返回面向多 Agent 并发阻塞的默认队列配置。
func DefaultQueueConfig() QueueConfig {
	return QueueConfig{
		Order:             QueuePriorityFIFO,
		AutoAdvance:       true,
		BoostEscalated:    true,
		BoostAsk:          true,
		ProjectPriorities: map[string]ItemPriority{},
	}
}

// Clone 返回 QueueConfig 的深拷贝。
func (q QueueConfig) Clone() QueueConfig {
	cp := q
	cp.ProjectPriorities = make(map[string]ItemPriority, len(q.ProjectPriorities))
	for k, v := range q.ProjectPriorities {
		cp.ProjectPriorities[k] = v
	}
	return cp
}

// Candidate 表示单产物或 2..N 方案对比中的一个候选项。
type Candidate struct {
	ID      string  `json:"id"`
	Label   string  `json:"label"`
	RefType RefType `json:"ref_type"`
	Ref     string  `json:"ref"`
	AssetID string  `json:"asset_id,omitempty"`
	Note    string  `json:"note,omitempty"`
}

// AskOption 表示提问确认卡（kind == "ask"）中的一个可选项。
type AskOption struct {
	Key         string       `json:"key"`
	Label       string       `json:"label"`
	Desc        string       `json:"desc,omitempty"`
	Recommended bool         `json:"recommended,omitempty"`
	Preview     *MediaAsset  `json:"preview,omitempty"`
	Previews    []MediaAsset `json:"previews,omitempty"`
}

// AskSpec 描述提问确认卡的结构化连问、异构富媒体及异步超时自动放行约束。
type AskSpec struct {
	Options        []AskOption   `json:"options,omitempty"`
	MultiSelect    bool          `json:"multi_select,omitempty"`
	AllowFreeText  bool          `json:"allow_free_text,omitempty"`
	Questions      []AskQuestion `json:"questions,omitempty"`
	Attachments    []MediaAsset  `json:"attachments,omitempty"`
	Compare        *AskCompare   `json:"compare,omitempty"`
	TimeoutSeconds int           `json:"timeout_seconds,omitempty"`
	OnTimeout      string        `json:"on_timeout,omitempty"` // "" | "wait" | "auto_recommended" | "auto_first"
	AutoDecideAt   *time.Time    `json:"auto_decide_at,omitempty"`
	TimeoutPaused  bool          `json:"timeout_paused,omitempty"`
}

// QuestionAnswer 表示多题连问中单道题目的结构化答案、逐题 Note、附件及图片画框批注。
type QuestionAnswer struct {
	Selected    []string          `json:"selected,omitempty"`
	Note        string            `json:"note,omitempty"`
	Attachments []MediaAsset      `json:"attachments,omitempty"`
	Annotations []ImageAnnotation `json:"annotations,omitempty"`
}

// AskDraft 保存用户在桌面置顶弹窗中作答到一半、点击「展开主窗」时的未提交草稿。
type AskDraft struct {
	Answers      map[string]QuestionAnswer `json:"answers,omitempty"`
	Annotations  []ImageAnnotation         `json:"annotations,omitempty"`
	CurrentIndex int                       `json:"current_index,omitempty"`
	Comment      string                    `json:"comment,omitempty"`
	UpdatedAt    time.Time                 `json:"updated_at,omitempty"`
}

// Feedback 表示人、全自动规则、超时自动兜底或主 Agent 提交的结构化回执。
type Feedback struct {
	Decision    ItemStatus                `json:"decision"`
	AnsweredBy  string                    `json:"answered_by"`
	Winner      string                    `json:"winner,omitempty"`
	Answers     map[string]QuestionAnswer `json:"answers,omitempty"`
	Attachments []MediaAsset              `json:"attachments,omitempty"`
	Annotations []ImageAnnotation         `json:"annotations,omitempty"`
	Starred     []string                  `json:"starred,omitempty"`
	Eliminated  []string                  `json:"eliminated,omitempty"`
	Comment     string                    `json:"comment,omitempty"`
	Data        map[string]any            `json:"data,omitempty"`
	DecidedAt   time.Time                 `json:"decided_at"`
}

// SessionTurn 表示从编码 Agent 会话日志中摘取的单轮对话上下文。
type SessionTurn struct {
	Role      string `json:"role"`
	Text      string `json:"text"`
	Timestamp string `json:"timestamp,omitempty"`
}

// SessionContext 保存推送 ask/review 时自动抓取的最近会话上下文快照，
// 方便审阅者在 WebUI 直接看清前几轮背景再拍板，无需切回终端。
type SessionContext struct {
	Agent      string        `json:"agent"`
	SessionID  string        `json:"session_id,omitempty"`
	CWD        string        `json:"cwd,omitempty"`
	SourcePath string        `json:"source_path,omitempty"`
	MatchedBy  string        `json:"matched_by,omitempty"`
	Turns      []SessionTurn `json:"turns,omitempty"`
}

// Item 是核心数据契约（持久化至 SQLite，支持跨机回看），统一承载单展示、多对比与 Ask 提问卡。
type Item struct {
	ID           string          `json:"id"`
	OwnerUserID  string          `json:"owner_user_id,omitempty"`
	Kind         ItemKind        `json:"kind"`
	Title        string          `json:"title"`
	Summary      string          `json:"summary,omitempty"`
	Project      string          `json:"project,omitempty"`
	Host         string          `json:"host,omitempty"`
	Source       string          `json:"source,omitempty"`
	SessionKey   string          `json:"session_key,omitempty"`
	Batch        string          `json:"batch,omitempty"`
	Status       ItemStatus      `json:"status"`
	Priority     ItemPriority    `json:"priority,omitempty"`
	RequireHuman bool            `json:"require_human,omitempty"`
	Escalated    bool            `json:"escalated,omitempty"`
	EscalateNote string          `json:"escalate_note,omitempty"`
	Candidates   []Candidate     `json:"candidates,omitempty"`
	Ask          *AskSpec        `json:"ask,omitempty"`
	Draft        *AskDraft       `json:"draft,omitempty"`
	Session      *SessionContext `json:"session,omitempty"`
	TaskRef      *TaskRef        `json:"task_ref,omitempty"`
	Feedback     *Feedback       `json:"feedback,omitempty"`
	ReviewURL    string          `json:"review_url,omitempty"`
	CollectedAt  *time.Time      `json:"collected_at,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at,omitempty"`
}

// Clone 返回 Item 的深拷贝，防止并发读盘/广播时发生共享切片竞态。
func (it *Item) Clone() *Item {
	if it == nil {
		return nil
	}
	cp := *it
	if it.Candidates != nil {
		cp.Candidates = make([]Candidate, len(it.Candidates))
		copy(cp.Candidates, it.Candidates)
	}
	if it.Ask != nil {
		cp.Ask = it.Ask.Clone()
	}
	if it.Draft != nil {
		cp.Draft = it.Draft.Clone()
	}
	if it.Session != nil {
		sessCopy := *it.Session
		if it.Session.Turns != nil {
			sessCopy.Turns = make([]SessionTurn, len(it.Session.Turns))
			copy(sessCopy.Turns, it.Session.Turns)
		}
		cp.Session = &sessCopy
	}
	if it.TaskRef != nil {
		cp.TaskRef = it.TaskRef.Clone()
	}
	if it.Feedback != nil {
		fbCopy := *it.Feedback
		if it.Feedback.Answers != nil {
			fbCopy.Answers = cloneQuestionAnswers(it.Feedback.Answers)
		}
		if it.Feedback.Attachments != nil {
			fbCopy.Attachments = cloneMediaSlice(it.Feedback.Attachments)
		}
		if it.Feedback.Annotations != nil {
			fbCopy.Annotations = cloneImageAnnotations(it.Feedback.Annotations)
		}
		if it.Feedback.Starred != nil {
			fbCopy.Starred = append([]string(nil), it.Feedback.Starred...)
		}
		if it.Feedback.Eliminated != nil {
			fbCopy.Eliminated = append([]string(nil), it.Feedback.Eliminated...)
		}
		if it.Feedback.Data != nil {
			fbCopy.Data = CloneFeedbackData(it.Feedback.Data)
		}
		cp.Feedback = &fbCopy
	}
	if it.CollectedAt != nil {
		tCopy := *it.CollectedAt
		cp.CollectedAt = &tCopy
	}
	return &cp
}

// CreateItemRequest 是创建新待审/提问条目时的输入负载。
type CreateItemRequest struct {
	OwnerUserID  string          `json:"-"`
	Kind         ItemKind        `json:"kind"`
	Title        string          `json:"title"`
	Summary      string          `json:"summary,omitempty"`
	Project      string          `json:"project,omitempty"`
	Host         string          `json:"host,omitempty"`
	Source       string          `json:"source,omitempty"`
	SessionKey   string          `json:"session_key,omitempty"`
	Batch        string          `json:"batch,omitempty"`
	Priority     ItemPriority    `json:"priority,omitempty"`
	RequireHuman bool            `json:"require_human,omitempty"`
	Candidates   []Candidate     `json:"candidates,omitempty"`
	Ask          *AskSpec        `json:"ask,omitempty"`
	Session      *SessionContext `json:"session,omitempty"`
	TaskRef      *TaskRef        `json:"task_ref,omitempty"`
}

// SoundAsset 描述某个提示音槽位绑定的音效来源（内置合成预设、上传到 BlobStore 的自定义音频或外部 URL）。
type SoundAsset struct {
	Source   string `json:"source"`             // "builtin" | "blob" | "url"
	Preset   string `json:"preset,omitempty"`   // "chime" | "wood" | "arcade" | "soft"
	BlobID   string `json:"blob_id,omitempty"`  // 上传至服务端/RustFS 的内容寻址 Blob ID
	URL      string `json:"url,omitempty"`      // 可选外部 http(s):// 音频地址
	Filename string `json:"filename,omitempty"` // 原始音频文件名（用于设置页展示）
}

// DesktopPopupRoutingMode 控制多台桌面端同时连接中心服务端时的置顶弹窗路由策略。
type DesktopPopupRoutingMode string

const (
	// PopupRoutingFollowActive 自动跟随最近活跃（且未勿扰、未锁屏）的桌面端。
	PopupRoutingFollowActive DesktopPopupRoutingMode = "follow_active"
	// PopupRoutingSingleDevice 仅由手动锁定的单台桌面端接收置顶弹窗。
	PopupRoutingSingleDevice DesktopPopupRoutingMode = "single_device"
	// PopupRoutingMuteAll 所有桌面端统一静音，不弹出置顶浮窗。
	PopupRoutingMuteAll DesktopPopupRoutingMode = "mute_all"
	// PopupRoutingAllDevices 兼容旧行为，所有非勿扰/未锁屏的在线桌面端均弹窗。
	PopupRoutingAllDevices DesktopPopupRoutingMode = "all_devices"
)

func (m DesktopPopupRoutingMode) IsValid() bool {
	switch m {
	case PopupRoutingFollowActive, PopupRoutingSingleDevice, PopupRoutingMuteAll, PopupRoutingAllDevices:
		return true
	default:
		return false
	}
}

// DesktopPopupRoutingConfig 持久化中心服务端的多桌面端弹窗路由策略。
type DesktopPopupRoutingConfig struct {
	Mode             DesktopPopupRoutingMode `json:"mode,omitempty"`
	ActiveDeviceID   string                  `json:"active_device_id,omitempty"`
	ActiveDeviceName string                  `json:"active_device_name,omitempty"`
	UpdatedAt        string                  `json:"updated_at,omitempty"`
}

// EffectiveMode 返回合法生效的多设备路由模式（默认 follow_active）。
func (c DesktopPopupRoutingConfig) EffectiveMode() DesktopPopupRoutingMode {
	if c.Mode.IsValid() {
		return c.Mode
	}
	return PopupRoutingFollowActive
}

// DesktopDeviceInfo 描述一台连接到中心服务端的桌面客户端实时在线与防打扰状态。
type DesktopDeviceInfo struct {
	DeviceID     string `json:"device_id"`
	Name         string `json:"name"`
	OS           string `json:"os,omitempty"`
	Arch         string `json:"arch,omitempty"`
	LastSeenAt   string `json:"last_seen_at,omitempty"`
	LastActiveAt string `json:"last_active_at,omitempty"`
	DNDActive    bool   `json:"dnd_active"`
	DNDUntil     string `json:"dnd_until,omitempty"`
	Locked       bool   `json:"locked"`
	Online       bool   `json:"online"`
}

// DesktopPopupRoutingSnapshot 描述多桌面端弹窗路由配置与实时在线设备快照。
type DesktopPopupRoutingSnapshot struct {
	Mode                DesktopPopupRoutingMode `json:"mode"`
	ActiveDeviceID      string                  `json:"active_device_id,omitempty"`
	ActiveDeviceName    string                  `json:"active_device_name,omitempty"`
	EffectiveDeviceID   string                  `json:"effective_device_id,omitempty"`
	EffectiveDeviceName string                  `json:"effective_device_name,omitempty"`
	Devices             []DesktopDeviceInfo     `json:"devices"`
	UpdatedAt           string                  `json:"updated_at,omitempty"`
}

// ShareDefaultsConfig 描述全局公开分享链接的默认策略（按互动投票/拍板 vs 全形态只读分别配置默认有效期与访问次数上限）。
type ShareDefaultsConfig struct {
	UsePasscode           bool   `json:"use_passcode"`
	InteractiveTTLSeconds int    `json:"interactive_ttl_seconds"`
	InteractiveMaxVisits  int    `json:"interactive_max_visits"`
	ReadonlyTTLSeconds    int    `json:"readonly_ttl_seconds"`
	ReadonlyMaxVisits     int    `json:"readonly_max_visits"`
	OneTimeLock           bool   `json:"one_time_lock"`
	DelegateDecision      bool   `json:"delegate_decision"`
	ShowResultsBeforeVote bool   `json:"show_results_before_vote"`
	IncludeDecision       bool   `json:"include_decision"`
	SignoffLabel          string `json:"signoff_label,omitempty"`
}

// DefaultShareDefaultsConfig 返回开箱即用的「局域网宽松」默认分享策略：
// 互动投票/拍板默认 7 天不限次（拍板自带一次锁定）；只读分享默认 1 年无访问次数上限。
func DefaultShareDefaultsConfig() *ShareDefaultsConfig {
	return &ShareDefaultsConfig{
		UsePasscode:           false,
		InteractiveTTLSeconds: 7 * 24 * 3600,
		InteractiveMaxVisits:  0,
		ReadonlyTTLSeconds:    365 * 24 * 3600,
		ReadonlyMaxVisits:     0,
		OneTimeLock:           true,
		DelegateDecision:      false,
		ShowResultsBeforeVote: false,
		IncludeDecision:       true,
		SignoffLabel:          "",
	}
}

// NormalizeShareDefaultsConfig 规范化分享默认策略；传入 nil 时返回默认配置副本，负值归零（0 表示永久 / 不限）。
func NormalizeShareDefaultsConfig(cfg *ShareDefaultsConfig) *ShareDefaultsConfig {
	if cfg == nil {
		return DefaultShareDefaultsConfig()
	}
	cp := *cfg
	if cp.InteractiveTTLSeconds < 0 {
		cp.InteractiveTTLSeconds = 0
	}
	if cp.InteractiveMaxVisits < 0 {
		cp.InteractiveMaxVisits = 0
	}
	if cp.ReadonlyTTLSeconds < 0 {
		cp.ReadonlyTTLSeconds = 0
	}
	if cp.ReadonlyMaxVisits < 0 {
		cp.ReadonlyMaxVisits = 0
	}
	cp.SignoffLabel = strings.TrimSpace(cp.SignoffLabel)
	return &cp
}

// MCPToolGroupsConfig 控制 /mcp 端点默认向 Agent 暴露的工具分组（默认全部开启，可按组收敛减少上下文占用）。
type MCPToolGroupsConfig struct {
	Core      bool `json:"core"`
	Artifacts bool `json:"artifacts"`
	Tasks     bool `json:"tasks"`
}

// DefaultMCPToolGroupsConfig 返回默认全开的 MCP 工具分组策略。
func DefaultMCPToolGroupsConfig() *MCPToolGroupsConfig {
	return &MCPToolGroupsConfig{
		Core:      true,
		Artifacts: true,
		Tasks:     true,
	}
}

// NormalizeMCPToolGroupsConfig 规范化 MCP 工具分组配置（空指针回退至默认全开）。
func NormalizeMCPToolGroupsConfig(cfg *MCPToolGroupsConfig) *MCPToolGroupsConfig {
	if cfg == nil {
		return DefaultMCPToolGroupsConfig()
	}
	cp := *cfg
	return &cp
}

// ParseMCPToolGroupsQuery 解析客户端覆盖查询参数（如 ?groups=core,artifacts 或 ?groups=all）。
// 返回 (nil, false) 表示未指定有效覆盖，沿用服务端持久化默认分组。
func ParseMCPToolGroupsQuery(raw string) (*MCPToolGroupsConfig, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, false
	}
	out := &MCPToolGroupsConfig{}
	matched := false
	for part := range strings.SplitSeq(trimmed, ",") {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "all", "*":
			return DefaultMCPToolGroupsConfig(), true
		case "core":
			out.Core = true
			matched = true
		case "artifacts", "artifact":
			out.Artifacts = true
			matched = true
		case "tasks", "task", "workspaces":
			out.Tasks = true
			matched = true
		}
	}
	if !matched {
		return nil, false
	}
	return out, true
}

// ModeConfig 描述全局默认、按项目覆盖的决策路由策略、队列调度偏好、提示音、多桌面端弹窗路由、免打扰时段与分享默认策略配置。
type ModeConfig struct {
	DefaultMode            RoutingMode               `json:"default_mode"`
	ProjectModes           map[string]RoutingMode    `json:"project_modes,omitempty"`
	AutoReply              string                    `json:"auto_reply"`
	AutoPickRecommended    bool                      `json:"auto_pick_recommended"`
	AutoSnapshotLocalFiles bool                      `json:"auto_snapshot_local_files,omitempty"`
	Queue                  QueueConfig               `json:"queue"`
	Sounds                 map[string]SoundAsset     `json:"sounds,omitempty"`
	PopupRouting           DesktopPopupRoutingConfig `json:"popup_routing,omitzero"`
	QuietHours             QuietHoursConfig          `json:"quiet_hours"`
	ShareDefaults          *ShareDefaultsConfig      `json:"share_defaults,omitempty"`
	MCPToolGroups          *MCPToolGroupsConfig      `json:"mcp_tool_groups,omitempty"`
}

// DefaultModeConfig 返回开箱即用的安全默认策略（默认人工模式 + 优先级 FIFO 队列 + 自动跟随最近活跃桌面端）。
func DefaultModeConfig() ModeConfig {
	return ModeConfig{
		DefaultMode:         ModeManual,
		ProjectModes:        map[string]RoutingMode{},
		AutoReply:           "继续，按计划全自主开发",
		AutoPickRecommended: true,
		Queue:               DefaultQueueConfig(),
		Sounds:              map[string]SoundAsset{},
		PopupRouting: DesktopPopupRoutingConfig{
			Mode: PopupRoutingFollowActive,
		},
		QuietHours:    DefaultQuietHoursConfig(),
		ShareDefaults: DefaultShareDefaultsConfig(),
		MCPToolGroups: DefaultMCPToolGroupsConfig(),
	}
}

// EffectiveMCPToolGroups 返回当前生效的 MCP 工具分组配置。
func (m ModeConfig) EffectiveMCPToolGroups() MCPToolGroupsConfig {
	return *NormalizeMCPToolGroupsConfig(m.MCPToolGroups)
}

// Clone 返回 ModeConfig 的深拷贝。
func (m ModeConfig) Clone() ModeConfig {
	cp := m
	cp.ProjectModes = make(map[string]RoutingMode, len(m.ProjectModes))
	for k, v := range m.ProjectModes {
		cp.ProjectModes[k] = v
	}
	cp.Queue = m.Queue.Clone()
	cp.Sounds = make(map[string]SoundAsset, len(m.Sounds))
	for k, v := range m.Sounds {
		cp.Sounds[k] = v
	}
	if m.ShareDefaults != nil {
		sd := *m.ShareDefaults
		cp.ShareDefaults = &sd
	}
	if m.MCPToolGroups != nil {
		mg := *m.MCPToolGroups
		cp.MCPToolGroups = &mg
	}
	return cp
}

// EffectiveMode 返回某项目最终生效的决策路由模式。
func (m ModeConfig) EffectiveMode(project string) RoutingMode {
	if project != "" && m.ProjectModes != nil {
		if pm, ok := m.ProjectModes[project]; ok && pm.IsValid() {
			return pm
		}
	}
	if m.DefaultMode.IsValid() {
		return m.DefaultMode
	}
	return ModeManual
}

// DefaultUserID 是单人模式下用户偏好的默认归属标识；
// V3 引入多用户体系后由认证上下文自动注入登录用户 ID，零表结构迁移。
const DefaultUserID = "default"

// EventType 定义 SSE 推送的事件类型。
type EventType string

const (
	EventItemCreated             EventType = "item.created"
	EventItemUpdated             EventType = "item.updated"
	EventArtifactCreated         EventType = "artifact.created"
	EventArtifactUpdated         EventType = "artifact.updated"
	EventArtifactDeleted         EventType = "artifact.deleted"
	EventModeChanged             EventType = "mode.changed"
	EventPreferencesUpdated      EventType = "preferences.updated"
	EventWorkspaceUpdated        EventType = "workspace.updated"
	EventNoticeCreated           EventType = "notice.created"
	EventNoticeUpdated           EventType = "notice.updated"
	EventNoticeRead              EventType = "notice.read"
	EventNoticeDeleted           EventType = "notice.deleted"
	EventDesktopRoutingChanged   EventType = "desktop_routing.changed"
	EventTaskSourceSyncRequested EventType = "task_source.sync_requested"
	EventTaskSourceSyncProgress  EventType = "task_source.sync_progress"
	EventShareUpdated            EventType = "share.updated"
)

// NoticeLevel 定义单向非阻塞通知的视觉与紧急程度级别。
type NoticeLevel string

const (
	NoticeInfo    NoticeLevel = "info"
	NoticeSuccess NoticeLevel = "success"
	NoticeWarn    NoticeLevel = "warn"
	NoticeError   NoticeLevel = "error"
)

func (l NoticeLevel) IsValid() bool {
	switch l {
	case NoticeInfo, NoticeSuccess, NoticeWarn, NoticeError:
		return true
	default:
		return false
	}
}

// Notice 表示不进入审阅 pending 队列的单向轻量通知（持久化于 SQLite，支持折叠计数、已读状态与免打扰推迟标记）。
type Notice struct {
	ID              string      `json:"id"`
	OwnerUserID     string      `json:"owner_user_id,omitempty"`
	Title           string      `json:"title"`
	Body            string      `json:"body,omitempty"`
	Level           NoticeLevel `json:"level"`
	Project         string      `json:"project,omitempty"`
	Host            string      `json:"host,omitempty"`
	Source          string      `json:"source,omitempty"`
	URL             string      `json:"url,omitempty"`
	DedupeKey       string      `json:"dedupe_key,omitempty"`
	GroupKey        string      `json:"group_key,omitempty"`
	OccurrenceCount int         `json:"occurrence_count"`
	Read            bool        `json:"read"`
	ReadAt          *time.Time  `json:"read_at,omitempty"`
	Deferred        bool        `json:"deferred,omitempty"`
	CreatedAt       time.Time   `json:"created_at"`
	LastSeenAt      time.Time   `json:"last_seen_at"`
	LastAlertAt     *time.Time  `json:"last_alert_at,omitempty"`
}

// Clone 返回 Notice 的深拷贝。
func (n *Notice) Clone() *Notice {
	if n == nil {
		return nil
	}
	cp := *n
	if n.ReadAt != nil {
		t := *n.ReadAt
		cp.ReadAt = &t
	}
	if n.LastAlertAt != nil {
		t := *n.LastAlertAt
		cp.LastAlertAt = &t
	}
	return &cp
}

// CreateNoticeRequest 是创建单向非阻塞通知时的输入负载。
type CreateNoticeRequest struct {
	OwnerUserID string      `json:"-"`
	Title       string      `json:"title"`
	Body        string      `json:"body,omitempty"`
	Level       NoticeLevel `json:"level,omitempty"`
	Project     string      `json:"project,omitempty"`
	Host        string      `json:"host,omitempty"`
	Source      string      `json:"source,omitempty"`
	URL         string      `json:"url,omitempty"`
	DedupeKey   string      `json:"dedupe_key,omitempty"`
}

// WorkspaceUpdate 描述一次工作区增量同步的脱敏变更摘要（不携带文档正文或本地绝对路径）。
type WorkspaceUpdate struct {
	WorkspaceIDs   []string `json:"workspace_ids"`
	SourceMode     string   `json:"source_mode,omitempty"`
	SourceHost     string   `json:"source_host,omitempty"`
	TasksUpserted  int      `json:"tasks_upserted,omitempty"`
	TasksDeleted   int      `json:"tasks_deleted,omitempty"`
	SpecsUpserted  int      `json:"specs_upserted,omitempty"`
	SpecsDeleted   int      `json:"specs_deleted,omitempty"`
	DocsUpserted   int      `json:"docs_upserted,omitempty"`
	DocsDeleted    int      `json:"docs_deleted,omitempty"`
	EventsInserted int      `json:"events_inserted,omitempty"`
}

// TaskSourceSyncRequest 是中心服务端广播给边缘采集器的按需唤醒同步指令（不含任何凭据）。
type TaskSourceSyncRequest struct {
	SourceID   string `json:"source_id,omitempty"`
	Full       bool   `json:"full,omitempty"`
	Since      string `json:"since,omitempty"`
	ExternalID string `json:"external_id,omitempty"` // 可选：仅强制刷新单条外部工单（如 owner/repo#42）
	RelDir     string `json:"rel_dir,omitempty"`     // 可选：目标工单在本地投影库中的 rel_dir（用于 404 已删精准清理）
}

// SyncProgressEvent 描述单次本地/直连/边缘任务源同步的实时分阶段进度（经 SSE 实时推给前端进度条）。
type SyncProgressEvent struct {
	RunID         string `json:"run_id,omitempty"`
	SourceID      string `json:"source_id"`
	SourceName    string `json:"source_name,omitempty"`
	WorkspaceID   string `json:"workspace_id,omitempty"`
	Host          string `json:"host,omitempty"`
	Phase         string `json:"phase"` // queued | fetching | comments | pushing | done | error
	Message       string `json:"message,omitempty"`
	Current       int    `json:"current,omitempty"`
	Total         int    `json:"total,omitempty"`
	TasksUpserted int    `json:"tasks_upserted,omitempty"`
	DocsUpserted  int    `json:"docs_upserted,omitempty"`
	Error         string `json:"error,omitempty"`
	UpdatedAt     string `json:"updated_at,omitempty"`
}

// UserPreferencesRecord 表示按 user_id 持久化在服务端的跨端个人偏好记录
// （外观排版、提示音默认音量与开关、提交快捷键等；不包含本机静音等设备级覆盖）。
type UserPreferencesRecord struct {
	UserID      string          `json:"user_id"`
	Exists      bool            `json:"exists"`
	Version     int64           `json:"version"`
	Preferences json.RawMessage `json:"preferences,omitempty"`
	UpdatedAt   time.Time       `json:"updated_at,omitempty"`
}

// Clone 返回 UserPreferencesRecord 的深拷贝。
func (r *UserPreferencesRecord) Clone() *UserPreferencesRecord {
	if r == nil {
		return nil
	}
	cp := *r
	if r.Preferences != nil {
		cp.Preferences = append(json.RawMessage(nil), r.Preferences...)
	}
	return &cp
}

// Event 是 SSE 广播帧携带的载荷结构。
type Event struct {
	Type              EventType                    `json:"type"`
	OwnerUserID       string                       `json:"-"`
	Item              *Item                        `json:"item,omitempty"`
	Artifact          *StandaloneArtifact          `json:"artifact,omitempty"`
	ArtifactID        string                       `json:"artifact_id,omitempty"`
	Mode              *ModeConfig                  `json:"mode,omitempty"`
	Preferences       *UserPreferencesRecord       `json:"preferences,omitempty"`
	Workspace         *WorkspaceUpdate             `json:"workspace,omitempty"`
	Notice            *Notice                      `json:"notice,omitempty"`
	NoticeID          string                       `json:"notice_id,omitempty"`
	NoticeUnreadCount *int                         `json:"notice_unread_count,omitempty"`
	SuppressAlert     bool                         `json:"suppress_alert,omitempty"`
	DesktopRouting    *DesktopPopupRoutingSnapshot `json:"desktop_routing,omitempty"`
	SyncRequest       *TaskSourceSyncRequest       `json:"sync_request,omitempty"`
	SyncProgress      *SyncProgressEvent           `json:"sync_progress,omitempty"`
	ShareItemID       string                       `json:"share_item_id,omitempty"`
	Timestamp         time.Time                    `json:"timestamp"`
}

// ListFilter 定义查询条目列表时的过滤与全文检索条件。
type ListFilter struct {
	OwnerUserID     string
	Status          string
	Project         string
	Host            string
	Kind            string
	SessionKey      string
	Batch           string
	UncollectedOnly bool
	Query           string
}

// ErrNotFound 表示请求的条目不存在。
var ErrNotFound = errors.New("item not found")

// ErrInvalidInput 表示输入字段未通过契约或安全校验。
var ErrInvalidInput = errors.New("invalid input")

// ValidateURLRef 校验外部 URL 引用，仅允许 http:// 与 https:// 协议，拒绝 javascript:/file: 等危险 scheme。
func ValidateURLRef(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("%w: url ref is empty", ErrInvalidInput)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("%w: malformed url %q: %w", ErrInvalidInput, raw, err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: disallowed url scheme %q (only http/https allowed)", ErrInvalidInput, parsed.Scheme)
	}
	if parsed.Host == "" {
		return fmt.Errorf("%w: url %q missing host", ErrInvalidInput, raw)
	}
	return nil
}

// InferRefType 根据字符串前缀自动识别候选引用类型（http(s):// 视为 url，否则为 path）。
func InferRefType(ref string) RefType {
	lower := strings.ToLower(strings.TrimSpace(ref))
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return RefURL
	}
	return RefPath
}
