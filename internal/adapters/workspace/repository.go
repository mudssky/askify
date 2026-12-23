package workspace

import "time"

// Repository 抽象工作区观测台与内置原生项目的持久化契约（支持 SQLite 与 PostgreSQL 双引擎）。
// Registry 与上层 HTTP/MCP 层仅依赖本接口，彻底杜绝业务层中的数据库驱动分支。
type Repository interface {
	Driver() string
	Location() string
	Close() error

	ResolveWorkspaceID(preferredID, repoKey string, explicitID bool) (string, bool, error)
	LoadFileState(workspaceID string) (map[string]FileStateEntry, error)
	GetHashes(workspaceID string) (*WorkspaceHashes, error)
	GetHashesWithRepoKey(workspaceID, repoKey string, explicitID bool) (*WorkspaceHashes, error)
	ApplySync(payload SyncPayload, now time.Time) (SyncResult, error)
	DeleteWorkspace(workspaceID string) (bool, error)
	PruneArchivedTasks(workspaceID, olderThanDate string) (int, int, error)
	PruneLocalWorkspaces(activeLocalIDs map[string]bool) ([]string, error)
	ListWorkspaces() ([]WorkspaceSummary, error)
	CountWorkspaces() int
	Overview(workspaceID string, days int, now time.Time) (*Overview, error)
	Roadmaps(workspaceID string) ([]Roadmap, error)
	ListTasks(workspaceID string, filter TaskFilter) (*TaskListResult, error)
	ListEvents(workspaceID string, filter EventFilter, now time.Time) ([]TelemetryEvent, int, error)
	ReadDocument(workspaceID, kind, relPath string) (*DocResponse, error)
	ClaimLegacyBuiltinWorkspaces(adminUserID string) error

	CreateBuiltinWorkspace(req CreateBuiltinWorkspaceRequest, now time.Time) (*WorkspaceSummary, error)
	UpdateBuiltinWorkspace(workspaceID string, req UpdateBuiltinWorkspaceRequest, now time.Time) (*WorkspaceSummary, error)
	DeleteBuiltinWorkspace(workspaceID string) error
	CreateBuiltinRoadmap(workspaceID string, req CreateBuiltinRoadmapRequest, now time.Time) (*Roadmap, error)
	GetBuiltinRoadmap(workspaceID, roadmapID string) (*Roadmap, error)
	UpdateBuiltinRoadmap(workspaceID, roadmapID string, req UpdateBuiltinRoadmapRequest, now time.Time) (*Roadmap, error)
	DeleteBuiltinRoadmap(workspaceID, roadmapID string, now time.Time) error
	CreateBuiltinMilestone(workspaceID, roadmapID string, req CreateBuiltinMilestoneRequest, now time.Time) (*Roadmap, error)
	UpdateBuiltinMilestone(workspaceID, roadmapID, milestoneID string, req UpdateBuiltinMilestoneRequest, now time.Time) (*Roadmap, error)
	DeleteBuiltinMilestone(workspaceID, roadmapID, milestoneID string, now time.Time) (*Roadmap, error)
	CreateBuiltinTask(workspaceID string, req CreateBuiltinTaskRequest, now time.Time) (*BuiltinTaskDetail, error)
	GetTaskByID(taskID string) (*BuiltinTaskDetail, error)
	UpdateBuiltinTask(taskID string, req UpdateBuiltinTaskRequest, now time.Time) (*BuiltinTaskDetail, error)
	DeleteBuiltinTask(taskID string, now time.Time) (string, error)
	ListBuiltinTaskDocs(taskID string) ([]BuiltinTaskDoc, error)
	GetBuiltinTaskDoc(taskID, docName string) (*BuiltinTaskDoc, error)
	PutBuiltinTaskDoc(taskID, docName, title, content string, now time.Time) (*BuiltinTaskDoc, error)
	DeleteBuiltinTaskDoc(taskID, docName string, now time.Time) (string, error)
}

var _ Repository = (*Store)(nil)
