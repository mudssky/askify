package tasksource

import (
	"context"
	"time"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
)

// SyncProgressFunc 接收 Provider 同步过程中的分阶段进度通知（phase: fetching | comments）。
type SyncProgressFunc func(phase, message string, current, total int)

// SyncCursor 携带增量同步上下文，便于 Provider 使用服务端时间戳游标与已有哈希跳过未变更正文/评论。
type SyncCursor struct {
	UpdatedAfter   time.Time
	ExistingHashes map[string]string
	Now            time.Time
	OnProgress     SyncProgressFunc
}

// TestResult 表示外部任务源连通性与鉴权校验结果（绝不含明文 Token）。
type TestResult struct {
	OK           bool   `json:"ok"`
	Username     string `json:"username,omitempty"`
	Message      string `json:"message,omitempty"`
	PreviewCount int    `json:"preview_count,omitempty"`
}

// Provider 定义与具体平台解耦的只读外部任务源同步契约（GitLab / Gitea / GitHub 均实现本接口）。
// 设计上专注只读观测同步并产出标准 workspace.SyncPayload，保留未来扩展可选写能力的接口空间。
type Provider interface {
	Kind() core.TaskSourceKind
	TestConnection(ctx context.Context, cfg core.TaskSourceConfig) (TestResult, error)
	Sync(ctx context.Context, cfg core.TaskSourceConfig, cursor SyncCursor) (workspace.SyncPayload, error)
}
