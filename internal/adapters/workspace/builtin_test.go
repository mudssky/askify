package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestBuiltinRegistry(t *testing.T, fixedNow time.Time) *Registry {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "workspaces.db")
	reg, err := NewRegistryWithDB(dbPath, nil)
	if err != nil {
		t.Fatalf("NewRegistryWithDB: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close() })
	reg.now = func() time.Time { return fixedNow }
	return reg
}

func TestBuiltinLifecycleCRUDCheckpointsAndPartitionIsolation(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	reg := newTestBuiltinRegistry(t, now)

	var events []SyncResult
	reg.SetOnChanged(func(res SyncResult, _, _ string) {
		events = append(events, res)
	})

	// 1. 显式创建工作区前置校验：不存在的工作区直接建任务会报错，传 AutoCreateWorkspace 可自动建
	_, err := reg.CreateBuiltinTask("missing-ws", CreateBuiltinTaskRequest{Title: "should fail"})
	if !errors.Is(err, ErrWorkspaceNotFound) {
		t.Fatalf("expected ErrWorkspaceNotFound for missing workspace, got: %v", err)
	}

	ws, err := reg.CreateBuiltinWorkspace(CreateBuiltinWorkspaceRequest{
		ID:          "demo-app",
		Name:        "Demo App",
		Description: "原生内置项目",
	})
	if err != nil {
		t.Fatalf("CreateBuiltinWorkspace: %v", err)
	}
	if ws.Kind != FrameworkBuiltin || ws.SourceMode != "builtin" {
		t.Fatalf("unexpected workspace kind/sourceMode: %+v", ws)
	}

	// 同 ID 重复创建应报 ErrAlreadyExists
	if _, err := reg.CreateBuiltinWorkspace(CreateBuiltinWorkspaceRequest{ID: "demo-app"}); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists on duplicate workspace, got: %v", err)
	}

	// 2. 创建 Roadmap 与 Milestone，测试三层检查点推导
	rm, err := reg.CreateBuiltinRoadmap("demo-app", CreateBuiltinRoadmapRequest{
		ID:               "v1-plan",
		Title:            "v1 路线图",
		CheckpointPolicy: "task",
		DocMarkdown:      "# v1 路线图说明\n",
	})
	if err != nil {
		t.Fatalf("CreateBuiltinRoadmap: %v", err)
	}
	if rm.CheckpointPolicy != "task" || rm.SourceKind != string(FrameworkBuiltin) {
		t.Fatalf("unexpected roadmap: %+v", rm)
	}

	_, err = reg.CreateBuiltinMilestone("demo-app", "v1-plan", CreateBuiltinMilestoneRequest{
		ID:            "m1",
		Title:         "M1 MVP",
		TargetVersion: "v0.1.0",
		DueDate:       "2027-01-15",
		Checkpoint:    "required",
	})
	if err != nil {
		t.Fatalf("CreateBuiltinMilestone m1: %v", err)
	}
	rm, err = reg.CreateBuiltinMilestone("demo-app", "v1-plan", CreateBuiltinMilestoneRequest{
		ID:         "m2",
		Title:      "M2 静默迭代",
		Checkpoint: "skip",
	})
	if err != nil {
		t.Fatalf("CreateBuiltinMilestone m2: %v", err)
	}
	if len(rm.Milestones) != 2 {
		t.Fatalf("expected 2 milestones, got %d", len(rm.Milestones))
	}
	if rm.Milestones[0].EffectiveCheckpoint != "required" || rm.Milestones[1].EffectiveCheckpoint != "none" {
		t.Fatalf("unexpected milestone effective checkpoints: m1=%q m2=%q", rm.Milestones[0].EffectiveCheckpoint, rm.Milestones[1].EffectiveCheckpoint)
	}

	// 3. 创建任务（验证全局递增 ID、多文档写入、DependsOn 与三层检查点覆盖）
	t1, err := reg.CreateBuiltinTask("demo-app", CreateBuiltinTaskRequest{
		Title:       "搭建存储引擎",
		Description: "完成 SQLite 迁移",
		Status:      "in_progress",
		Priority:    "P1",
		Roadmap:     "v1-plan",
		Milestone:   "m1",
		Labels:      []string{"backend", "sqlite"},
		Docs: []BuiltinTaskDocInput{
			{Path: "prd.md", Title: "PRD", Content: "# 需求文档\n"},
			{Path: "design.md", Title: "Design", Content: "# 设计文档\n"},
		},
	})
	if err != nil {
		t.Fatalf("CreateBuiltinTask t1: %v", err)
	}
	if t1.Task.ID != "tsk-20261221-001" {
		t.Fatalf("expected first task ID tsk-20261221-001, got %q", t1.Task.ID)
	}
	if len(t1.Docs) != 2 {
		t.Fatalf("expected 2 docs on t1, got %d", len(t1.Docs))
	}

	// t2 归属 m2（skip），但显式 checkpoint=required -> Task 覆盖 Milestone -> required
	t2, err := reg.CreateBuiltinTask("demo-app", CreateBuiltinTaskRequest{
		Title:      "上线前安全审计",
		Status:     "blocked",
		Priority:   "P0",
		Roadmap:    "v1-plan",
		Milestone:  "m2",
		Checkpoint: "required",
		DependsOn:  []string{t1.Task.ID},
	})
	if err != nil {
		t.Fatalf("CreateBuiltinTask t2: %v", err)
	}
	if t2.Task.ID != "tsk-20261221-002" {
		t.Fatalf("expected second task ID tsk-20261221-002, got %q", t2.Task.ID)
	}
	if len(t2.Task.DependsOn) != 1 || t2.Task.DependsOn[0] != t1.Task.ID {
		t.Fatalf("unexpected depends_on: %+v", t2.Task.DependsOn)
	}

	// 水合后的路线图应正确推导有效检查点
	hydrated, err := reg.GetBuiltinRoadmap("demo-app", "v1-plan")
	if err != nil {
		t.Fatalf("GetBuiltinRoadmap: %v", err)
	}
	if hydrated.Milestones[0].ResolvedTasks[0].EffectiveCheckpoint != "required" {
		t.Fatalf("expected t1 effective_checkpoint=required (from policy=task), got %q", hydrated.Milestones[0].ResolvedTasks[0].EffectiveCheckpoint)
	}
	if hydrated.Milestones[1].ResolvedTasks[0].EffectiveCheckpoint != "required" {
		t.Fatalf("expected t2 effective_checkpoint=required (task override), got %q", hydrated.Milestones[1].ResolvedTasks[0].EffectiveCheckpoint)
	}

	// 4. 更新任务状态为 completed + 独立归档标记 + 多文档增改删
	doneStatus := "completed"
	archivedTrue := true
	updated, err := reg.UpdateBuiltinTask(t1.Task.ID, UpdateBuiltinTaskRequest{
		Status:   &doneStatus,
		Archived: &archivedTrue,
	})
	if err != nil {
		t.Fatalf("UpdateBuiltinTask: %v", err)
	}
	if updated.Task.Status != "completed" || !updated.Task.Archived || updated.Task.CompletedAt == "" {
		t.Fatalf("unexpected updated task: %+v", updated.Task)
	}

	// 新增 notes.md 并通过 ReadDocument 与 GetBuiltinTaskDoc 读取
	doc, err := reg.PutBuiltinTaskDoc(t1.Task.ID, "notes.md", "开发笔记", "## Note\nhello")
	if err != nil {
		t.Fatalf("PutBuiltinTaskDoc: %v", err)
	}
	if doc.Path != "notes.md" || doc.RelPath != t1.Task.RelDir+"/notes.md" {
		t.Fatalf("unexpected doc: %+v", doc)
	}
	gotDoc, err := reg.GetBuiltinTaskDoc(t1.Task.ID, "notes.md")
	if err != nil || gotDoc.Content != "## Note\nhello" {
		t.Fatalf("GetBuiltinTaskDoc mismatch: doc=%+v err=%v", gotDoc, err)
	}
	rawRead, err := reg.ReadDocument("demo-app", "task", doc.RelPath)
	if err != nil || rawRead.Content != "## Note\nhello" {
		t.Fatalf("ReadDocument mismatch: doc=%+v err=%v", rawRead, err)
	}
	if err := reg.DeleteBuiltinTaskDoc(t1.Task.ID, "notes.md"); err != nil {
		t.Fatalf("DeleteBuiltinTaskDoc: %v", err)
	}
	if _, err := reg.GetBuiltinTaskDoc(t1.Task.ID, "notes.md"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist after delete, got %v", err)
	}

	// 5. 同步一个本地 FernFlow 工作区，验证 __builtin__ / __local__ / __all__ 虚拟分区完全隔离
	_, err = reg.SyncRemote(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID:         "local-repo",
			Name:       "Local Repo",
			Kind:       FrameworkFernFlow,
			SourceMode: "local",
		},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					ID:     "local-t1",
					RelDir: "12-21-local",
					Title:  "本地只读任务",
					Status: "in_progress",
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("SyncRemote local-repo: %v", err)
	}

	builtinOv, err := reg.Overview(BuiltinWorkspacesID, 30)
	if err != nil {
		t.Fatalf("Overview(__builtin__): %v", err)
	}
	if builtinOv.Workspace.ID != BuiltinWorkspacesID || builtinOv.TaskStats.Total != 2 || len(builtinOv.Roadmaps) != 1 {
		t.Fatalf("unexpected __builtin__ overview: ws=%+v stats=%+v roadmaps=%d", builtinOv.Workspace, builtinOv.TaskStats, len(builtinOv.Roadmaps))
	}

	localOv, err := reg.Overview(LocalWorkspacesID, 30)
	if err != nil {
		t.Fatalf("Overview(__local__): %v", err)
	}
	if localOv.TaskStats.Total != 1 {
		t.Fatalf("expected __local__ to isolate builtin tasks (want 1), got %d", localOv.TaskStats.Total)
	}

	allOv, err := reg.Overview(AllWorkspacesID, 30)
	if err != nil {
		t.Fatalf("Overview(__all__): %v", err)
	}
	if allOv.TaskStats.Total != 3 {
		t.Fatalf("expected __all__ to aggregate all 3 tasks, got %d", allOv.TaskStats.Total)
	}

	// 6. 严格只读护栏：禁止向本地 FernFlow 工作区写任务；禁止 ApplySync 覆盖 builtin 工作区
	if _, err := reg.CreateBuiltinTask("local-repo", CreateBuiltinTaskRequest{Title: "illegal"}); !errors.Is(err, ErrBuiltinReadOnly) {
		t.Fatalf("expected ErrBuiltinReadOnly on local workspace write, got: %v", err)
	}
	if err := reg.DeleteBuiltinWorkspace("local-repo"); !errors.Is(err, ErrBuiltinReadOnly) {
		t.Fatalf("expected ErrBuiltinReadOnly on local workspace delete, got: %v", err)
	}
	if _, err := reg.SyncRemote(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID:         "demo-app",
			Name:       "Spoofed Local",
			Kind:       FrameworkFernFlow,
			SourceMode: "local",
		},
	}); err == nil {
		t.Fatalf("expected SyncRemote to refuse overwriting builtin workspace")
	}

	// 7. AutoCreateWorkspace 便捷路径
	autoTask, err := reg.CreateBuiltinTask("quick-ws", CreateBuiltinTaskRequest{
		AutoCreateWorkspace: true,
		Title:               "快速建仓并创建任务",
	})
	if err != nil {
		t.Fatalf("CreateBuiltinTask with AutoCreateWorkspace: %v", err)
	}
	if autoTask.Task.ID != "tsk-20261221-003" || autoTask.Task.WorkspaceID != "quick-ws" {
		t.Fatalf("unexpected autoTask: %+v", autoTask.Task)
	}

	// 8. 删除任务与工作区级联清理
	if err := reg.DeleteBuiltinTask(t2.Task.ID); err != nil {
		t.Fatalf("DeleteBuiltinTask: %v", err)
	}
	if err := reg.DeleteBuiltinWorkspace("demo-app"); err != nil {
		t.Fatalf("DeleteBuiltinWorkspace: %v", err)
	}
	if len(events) == 0 {
		t.Fatalf("expected SSE change callback notifications on builtin mutations")
	}
}

func TestResolveCheckpointsMatrix(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		policy   string
		ms       string
		task     string
		baseline bool
		wantMS   string
		wantTask string
	}{
		{"default milestone policy", "milestone", "inherit", "inherit", false, "required", "none"},
		{"task policy inherits required", "task", "inherit", "inherit", false, "none", "required"},
		{"task policy suppressed by milestone skip", "task", "skip", "inherit", false, "none", "none"},
		{"task override beats milestone skip", "task", "skip", "required", false, "none", "required"},
		{"task skip beats task policy", "task", "inherit", "skip", false, "none", "none"},
		{"baseline never triggers milestone checkpoint", "milestone", "required", "inherit", true, "none", "none"},
		{"manual policy only triggers explicit overrides", "manual", "required", "inherit", false, "required", "none"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ResolveMilestoneCheckpoint(tc.policy, tc.ms, tc.baseline); got != tc.wantMS {
				t.Fatalf("ResolveMilestoneCheckpoint = %q, want %q", got, tc.wantMS)
			}
			if got := ResolveTaskCheckpoint(tc.policy, tc.ms, tc.task, tc.baseline); got != tc.wantTask {
				t.Fatalf("ResolveTaskCheckpoint = %q, want %q", got, tc.wantTask)
			}
		})
	}
}
