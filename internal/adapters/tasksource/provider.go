package tasksource

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
)

// SyncProgressFunc 接收 Provider 同步过程中的分阶段进度通知（phase: fetching | comments）。
type SyncProgressFunc func(phase, message string, current, total int)

// SyncCursor 携带增量同步上下文，便于 Provider 使用服务端时间戳游标与已有哈希跳过未变更正文/评论。
type SyncCursor struct {
	UpdatedAfter     time.Time
	TargetExternalID string // 可选：仅拉取并强制刷新指定的单条 Issue（如 owner/repo#42 或 group/sub/proj#641）
	TargetRelDir     string // 可选：目标工单的本地投影 rel_dir（当远端返回 404/410 已删除时用于精准清理）
	ExistingHashes   map[string]string
	Now              time.Time
	OnProgress       SyncProgressFunc
}

// parseTargetExternalID 解析形如 "owner/repo#42" 或 "group/sub/proj#641" 的外部工单编号。
func parseTargetExternalID(raw string) (repoPath string, issueNum int64, err error) {
	trimmed := strings.TrimSpace(raw)
	idx := strings.LastIndex(trimmed, "#")
	if idx <= 0 || idx >= len(trimmed)-1 {
		return "", 0, fmt.Errorf("无效的外部工单编号 %q（期望格式：owner/repo#编号）", trimmed)
	}
	repoPath = strings.Trim(strings.TrimSpace(trimmed[:idx]), "/")
	numStr := strings.TrimSpace(trimmed[idx+1:])
	if repoPath == "" {
		return "", 0, fmt.Errorf("外部工单编号缺少项目路径：%q", trimmed)
	}
	num, parseErr := strconv.ParseInt(numStr, 10, 64)
	if parseErr != nil || num <= 0 {
		return "", 0, fmt.Errorf("外部工单编号非法：%q", trimmed)
	}
	return repoPath, num, nil
}

// parseOwnerRepoPath 将两段式仓库路径 "owner/repo" 拆分为 owner 与 repo。
func parseOwnerRepoPath(repoPath string) (owner, repo string, err error) {
	parts := strings.Split(strings.Trim(strings.TrimSpace(repoPath), "/"), "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", fmt.Errorf("仓库路径格式无效 %q（期望 owner/repo）", repoPath)
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), nil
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
