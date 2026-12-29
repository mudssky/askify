package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// Repository 抽象条目持久化与检索后端（V1.0 默认内置纯 Go SQLite，
// 后续如需接入 PostgreSQL，只需实现本接口即可零改动复用全部业务状态机）。
type Repository interface {
	// CommitChanges 在一个事务内持久化批量消费或分享状态变更。
	CommitChanges(changes StoreChanges) error
	// Driver 返回当前后端驱动标识（如 "sqlite" / "postgres"）。
	Driver() string
	// Location 返回人类可读的数据库落盘位置描述。
	Location() string
	// LoadAll 加载全部历史条目以初始化内存索引与序列号。
	LoadAll() ([]*Item, error)
	// UpsertItem 原子写入或更新单条记录及其全文检索索引。
	UpsertItem(item *Item) error
	// SearchItemIDs 按关键词执行全文/子串检索并返回命中的条目 ID 集合。
	SearchItemIDs(query string) (map[string]bool, error)
	// GetUserPreferences 按 user_id 读取跨端用户偏好（不存在时返回 Exists=false）。
	GetUserPreferences(userID string) (*UserPreferencesRecord, error)
	// UpsertUserPreferences 按 user_id 写入用户偏好（merge=true 时在顶层 JSON 对象做合并更新），
	// 递增 version 并返回落盘后的最新记录。
	UpsertUserPreferences(userID string, payload json.RawMessage, merge bool, now time.Time) (*UserPreferencesRecord, error)
	// LoadAllArtifacts 加载全部独立直推产物记录。
	LoadAllArtifacts() ([]*StandaloneArtifact, error)
	// UpsertArtifact 原子写入或更新单条独立直推产物记录。
	UpsertArtifact(artifact *StandaloneArtifact) error
	// DeleteArtifact 删除单条独立直推产物记录（不存在返回 ErrNotFound）。
	DeleteArtifact(id string) error
	// LoadAllArtifactFolders 加载全部持久化虚拟目录记录。
	LoadAllArtifactFolders() ([]*ArtifactFolder, error)
	// UpsertArtifactFolder 写入或更新单个虚拟目录记录。
	UpsertArtifactFolder(folder *ArtifactFolder) error
	// DeleteArtifactFolder 按规范路径删除单个虚拟目录记录。
	DeleteArtifactFolder(path string) error
	// LoadAllNotices 加载全部持久化单向通知记录。
	LoadAllNotices() ([]*Notice, error)
	// UpsertNotice 原子写入或更新单条通知记录（含折叠计数、已读与免打扰标记）。
	UpsertNotice(notice *Notice) error
	// DeleteNotice 按 ID 删除单条通知记录（不存在返回 ErrNotFound）。
	DeleteNotice(id string) error
	// DeleteNotices 批量清理通知记录（readOnly=true 时仅删除已读记录），返回删除条数。
	DeleteNotices(readOnly bool) (int, error)
	// GetOrCreateShareMeta 读取或初始化分享模块内部元数据键值（如实例级私有设备指纹盐值）。
	GetOrCreateShareMeta(key, defaultValue string) (string, error)
	// SetShareMeta 写入或更新实例级内部元数据键值（如遥测开关配置）。
	SetShareMeta(key, value string) error
	// InsertTelemetryEvent 写入单条脱敏后的 Agent CLI/MCP 遥测事件。
	InsertTelemetryEvent(event *TelemetryEvent) error
	// QueryTelemetryEvents 按时间窗口与多维条件分页检索遥测事件明细。
	QueryTelemetryEvents(q TelemetryQuery) (*TelemetryListResult, error)
	// SummarizeTelemetry 按时间窗口与权限作用域聚合遥测 KPI、趋势与多维分布。
	SummarizeTelemetry(q TelemetryQuery) (*TelemetrySummary, error)
	// PruneTelemetryEventsBefore 清理早于截止时间的历史遥测事件并返回删除行数。
	PruneTelemetryEventsBefore(cutoff time.Time) (int64, error)
	// InsertAuditLog 追加写入单条不可篡改的敏感操作审计日志。
	InsertAuditLog(entry *AuditLogEntry) error
	// QueryAuditLogs 按时间窗口、分类、操作者与关键词分页检索审计日志。
	QueryAuditLogs(q AuditQuery) (*AuditListResult, error)
	// LoadAllShareLinks 加载全部分享链接记录。
	LoadAllShareLinks() ([]*ShareLink, error)
	// UpsertShareLink 写入或更新单条分享链接记录。
	UpsertShareLink(link *ShareLink) error
	// LoadAllShareVotes 加载全部分享投票与拍板记录。
	LoadAllShareVotes() ([]*ShareVote, error)
	// UpsertShareVote 写入或更新单条投票/拍板记录。
	UpsertShareVote(vote *ShareVote) error
	// LoadAllDeviceAliases 加载全部匿名设备别名标注记录。
	LoadAllDeviceAliases() ([]*VoterDeviceAlias, error)
	// UpsertDeviceAlias 写入或更新单条设备别名标注。
	UpsertDeviceAlias(alias *VoterDeviceAlias) error
	// DeleteDeviceAlias 删除指定设备指纹的别名标注。
	DeleteDeviceAlias(deviceFPHash string) error
	// LoadAllShareVisits 加载全部分享链接真实访客访问记录（已过滤爬虫）。
	LoadAllShareVisits() ([]*ShareVisit, error)
	// InsertShareVisit 追加单条真实访客访问记录。
	InsertShareVisit(visit *ShareVisit) error
	// Close 释放底层数据库连接资源。
	Close() error
}

// buildSearchText 聚合条目内所有供检索的文本字段（标题、摘要、项目、主机、候选标签、批注及会话上下文）。
func buildSearchText(item *Item) string {
	if item == nil {
		return ""
	}
	var parts []string
	add := func(s string) {
		if t := strings.TrimSpace(s); t != "" {
			parts = append(parts, t)
		}
	}
	add(item.ID)
	add(item.Title)
	add(item.Summary)
	add(item.Project)
	add(item.Host)
	add(item.Source)
	add(item.Batch)
	add(item.EscalateNote)
	for _, c := range item.Candidates {
		add(c.Label)
		add(c.Note)
		if c.RefType != RefInline {
			add(c.Ref)
		}
	}
	if item.Ask != nil {
		for _, o := range item.Ask.Options {
			add(o.Key)
			add(o.Label)
			add(o.Desc)
		}
		for _, q := range item.Ask.Questions {
			add(q.ID)
			add(q.Header)
			add(q.Question)
			for _, o := range q.Options {
				add(o.Key)
				add(o.Label)
				add(o.Desc)
			}
		}
	}
	if item.Feedback != nil {
		add(string(item.Feedback.Decision))
		add(item.Feedback.AnsweredBy)
		add(item.Feedback.Winner)
		add(item.Feedback.Comment)
		for _, ans := range item.Feedback.Answers {
			add(ans.Note)
			for _, s := range ans.Selected {
				add(s)
			}
			for _, att := range ans.Attachments {
				add(att.Label)
			}
		}
		for _, att := range item.Feedback.Attachments {
			add(att.Label)
		}
	}
	if item.Session != nil {
		add(item.Session.Agent)
		add(item.Session.CWD)
		for _, turn := range item.Session.Turns {
			add(turn.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// StoreChanges 表示必须同时生效的条目及分享变更，空字段不执行写入。
type StoreChanges struct {
	Items []*Item
	Link  *ShareLink
	Vote  *ShareVote
	Visit *ShareVisit
}

// 事务内只暴露写入能力；不能再通过连接池发起嵌套写入（SQLite 仅单连接）。
type changeWriter interface {
	UpsertItem(*Item) error
	UpsertShareLink(*ShareLink) error
	UpsertShareVote(*ShareVote) error
	InsertShareVisit(*ShareVisit) error
}

func commitChanges(db *sql.DB, changes StoreChanges, bind func(*sql.Tx) changeWriter) error {
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	w := bind(tx)
	if changes.Vote != nil {
		if err := w.UpsertShareVote(changes.Vote); err != nil {
			return err
		}
	}
	if changes.Link != nil {
		if err := w.UpsertShareLink(changes.Link); err != nil {
			return err
		}
	}
	if changes.Visit != nil {
		if err := w.InsertShareVisit(changes.Visit); err != nil {
			return err
		}
	}
	for _, item := range changes.Items {
		if err := w.UpsertItem(item); err != nil {
			return err
		}
	}
	return tx.Commit()
}
