package workspace

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/core"
)

func TestWorkspaceAdapterSQLiteIncrementalSyncArchivesLegacyTrellisAndSecurity(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	// 1. 根目录配置 FernFlow：包含父子任务、归档任务（含 research 子目录文档）、Spec 与运行期事件日志
	mustWriteFile(t, filepath.Join(root, ".fernflow", "tasks", "12-19-parent-task", "task.json"), `{
		"id": "parent-task",
		"name": "parent-task",
		"title": "父任务：工作区观测台",
		"status": "in_progress",
		"priority": "P1",
		"scope": "workbench",
		"createdAt": "2026-12-19",
		"repos": ["agents/askify"]
	}`)
	mustWriteFile(t, filepath.Join(root, ".fernflow", "tasks", "12-19-parent-task", "prd.md"), "# 父任务 PRD\n\n目标描述：支持看板与半屏抽屉。\n")
	mustWriteFile(t, filepath.Join(root, ".fernflow", "tasks", "12-19-child-task", "task.json"), `{
		"id": "child-task",
		"name": "child-task",
		"title": "子任务：Spec 体检面板",
		"status": "planning",
		"priority": "P2",
		"parent": "12-19-parent-task",
		"createdAt": "2026-12-19"
	}`)
	mustWriteFile(t, filepath.Join(root, ".fernflow", "archive", "2026-12", "12-01-done", "task.json"), `{
		"id": "done-1",
		"title": "已归档任务：早期架构定稿",
		"status": "completed",
		"priority": "P1",
		"createdAt": "2026-12-01",
		"completedAt": "2026-12-05"
	}`)
	mustWriteFile(t, filepath.Join(root, ".fernflow", "archive", "2026-12", "12-01-done", "prd.md"), "# 归档任务 PRD\n\n包含独一无二的检索关键词：QuantumDuckArchive。\n")
	mustWriteFile(t, filepath.Join(root, ".fernflow", "archive", "2026-12", "12-01-done", "research", "step1.md"), "# 调研笔记\n\n详细对比记录。\n")

	// Spec 文档：1 篇健康热门、1 篇超长+未校验僵尸、1 篇占位符+过期、1 篇无 frontmatter 老格式、1 篇归档
	mustWriteFile(t, filepath.Join(root, ".fernflow", "spec", "index.md"), "# Spec 索引\n")
	mustWriteFile(t, filepath.Join(root, ".fernflow", "spec", "backend", "api.md"), `---
title: 后端 API 规范
status: active
scope: backend
last_verified: 2026-12-10
repos: [agents/askify]
---
# 后端 API 规范

正文内容。
`)
	longBody := strings.Repeat("这是一段用于测试超长检测的规范内容。\n", 420)
	mustWriteFile(t, filepath.Join(root, ".fernflow", "spec", "backend", "legacy-giant.md"), "---\nstatus: active\n---\n# 超长僵尸规范\n\n"+longBody)
	mustWriteFile(t, filepath.Join(root, ".fernflow", "spec", "frontend", "stub.md"), "---\nstatus: active\nlast_verified: 2026-01-01\n---\n# 前端草稿\n\nTODO 待补充具体规则。\n")
	mustWriteFile(t, filepath.Join(root, ".fernflow", "spec", "legacy-no-fm.md"), "# 老 Trellis 无头规范\n\n纯 Markdown 正文，没有 YAML frontmatter。\n")
	mustWriteFile(t, filepath.Join(root, ".fernflow", "spec", "_archive", "old.md"), "---\nstatus: active\n---\n# 历史规范\n")

	// 运行期调用事件（0 错误，验证 by_error 必须序列化为 [] 而非 null）
	eventsContent := strings.Join([]string{
		`{"schema_version":1,"event_id":"ev-1","ts":"2026-12-19T10:00:00Z","action":"spec","subaction":"match","duration_ms":18.5,"ok":true,"exit_code":0,"host":"claude","task_id":"12-19-parent-task","payload":{"matched_specs":["backend/api.md"],"zero_hit":false}}`,
		`{"schema_version":1,"event_id":"ev-2","ts":"2026-12-19T10:05:00Z","action":"spec","subaction":"match","duration_ms":25.0,"ok":true,"exit_code":0,"host":"codex","task_id":"12-19-parent-task","payload":{"matched_specs":[],"zero_hit":true,"candidate_dirs":["web/src/components"]}}`,
		`{"schema_version":1,"event_id":"ev-3","ts":"2026-12-19T10:10:00Z","action":"spec","subaction":"audit","duration_ms":42.0,"ok":true,"exit_code":0,"host":"claude","payload":{"stale_paths_by_spec":["backend/api.md"]}}`,
		`{"schema_version":1,"event_id":"ev-4","ts":"2026-12-19T10:15:00Z","action":"context","duration_ms":55.0,"ok":true,"exit_code":0,"host":"claude","task_id":"12-19-parent-task","payload":{"truncated":true}}`,
	}, "\n") + "\n"
	mustWriteFile(t, filepath.Join(root, ".fernflow", ".runtime", "events-2026-12.jsonl"), eventsContent)

	// 2. 子仓（infra/sample-infra）使用老 Trellis：含 .trellis/tasks/archive/2026-11 老归档 + 无 frontmatter 老 Spec
	mustWriteFile(t, filepath.Join(root, "infra", "sample-infra", ".trellis", "tasks", "12-15-deploy", "task.json"), `{
		"id": "deploy",
		"title": "部署服务",
		"status": "completed",
		"priority": "P1",
		"createdAt": "2026-12-15"
	}`)
	mustWriteFile(t, filepath.Join(root, "infra", "sample-infra", ".trellis", "tasks", "archive", "2026-11", "11-20-old-migration", "task.json"), `{
		"id": "old-migration",
		"title": "老 Trellis 归档迁移",
		"status": "completed",
		"priority": "P2",
		"createdAt": "2026-11-20",
		"completedAt": "2026-11-25"
	}`)
	mustWriteFile(t, filepath.Join(root, "infra", "sample-infra", ".trellis", "tasks", "archive", "2026-11", "11-20-old-migration", "prd.md"), "# 老 Trellis 归档 PRD\n\n迁移步骤。\n")
	mustWriteFile(t, filepath.Join(root, "infra", "sample-infra", ".trellis", "spec", "ingress.md"), "# Ingress 老规范\n\n无 frontmatter。\n")
	mustWriteFile(t, filepath.Join(root, "infra", "sample-infra", ".trellis", "fernflow.json"), `{"mode":"trellis"}`)
	mustWriteFile(t, filepath.Join(root, "infra", "sample-infra", ".trellis", ".runtime", "fernflow", "events-2026-12.jsonl"),
		`{"schema_version":1,"event_id":"sub-1","ts":"2026-12-19T11:00:00Z","action":"validate","duration_ms":12.0,"ok":true,"exit_code":0,"host":"claude"}`+"\n")

	// 仅含 .gitignore 的空 .fernflow 目录应被忽略
	mustWriteFile(t, filepath.Join(root, "apps", "empty-shell", ".fernflow", ".gitignore"), "*\n")

	// 放一个逃逸符号链接，扫描时必须被安全跳过
	outside := filepath.Join(t.TempDir(), "secret.md")
	mustWriteFile(t, outside, "# secret\n")
	_ = os.Symlink(outside, filepath.Join(root, ".fernflow", "spec", "escape.md"))

	dbPath := filepath.Join(t.TempDir(), "workspaces.db")
	reg, err := NewRegistryWithDB(dbPath, []core.WorkspaceMount{{Name: "demo-workspace", Path: root}})
	if err != nil {
		t.Fatalf("NewRegistryWithDB failed: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close() })
	reg.SetNowForTest(func() time.Time {
		return time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	})

	// 首次同步应写入全部任务、归档、Spec、正文和事件
	firstSync, err := reg.SyncLocal()
	if err != nil {
		t.Fatalf("first SyncLocal failed: %v", err)
	}
	if firstSync.WorkspacesSynced != 2 || firstSync.TasksUpserted != 5 || firstSync.DocsUpserted < 8 || firstSync.EventsInserted != 5 {
		t.Fatalf("unexpected first sync result: %+v", firstSync)
	}

	// 二次无变更增量同步应全部命中指纹跳过（0 upsert）
	secondSync, err := reg.SyncLocal()
	if err != nil {
		t.Fatalf("second SyncLocal failed: %v", err)
	}
	if secondSync.TasksUpserted != 0 || secondSync.SpecsUpserted != 0 || secondSync.DocsUpserted != 0 || secondSync.EventsInserted != 0 {
		t.Fatalf("expected 0 upserts on unchanged incremental sync, got %+v", secondSync)
	}

	list := reg.List()
	if len(list) != 2 {
		t.Fatalf("expected 2 discovered workspaces, got %d: %+v", len(list), list)
	}
	if list[0].ID != "demo-workspace" || list[0].ActiveTasks != 2 || list[0].ArchivedTasks != 1 {
		t.Fatalf("unexpected root workspace summary: %+v", list[0])
	}
	if list[1].Name != "infra/sample-infra" || list[1].ArchivedTasks != 1 {
		t.Fatalf("unexpected sub workspace summary: %+v", list[1])
	}

	ov, err := reg.Overview("demo-workspace", 90)
	if err != nil {
		t.Fatalf("Overview failed: %v", err)
	}
	// 验证 0 错误时 JSON 序列化 by_error 为 [] 而非 null（防止前端崩溃）
	rawJSON, err := json.Marshal(ov)
	if err != nil {
		t.Fatalf("marshal overview: %v", err)
	}
	if strings.Contains(string(rawJSON), `"by_error":null`) || strings.Contains(string(rawJSON), `"zero_hit_dirs":null`) {
		t.Fatalf("overview JSON must never emit null arrays: %s", string(rawJSON))
	}

	// 验证老 Trellis 无 Frontmatter 规范标记为 legacy_format 且不误报 unverified
	if ov.Specs.Summary.LegacyCount != 1 || ov.Specs.Summary.UnverifiedCount != 1 {
		t.Fatalf("expected 1 legacy spec and 1 unverified frontmatter spec, got summary=%+v", ov.Specs.Summary)
	}
	if len(ov.TaskStats.ArchiveMonths) != 1 || ov.TaskStats.ArchiveMonths[0].Month != "2026-12" {
		t.Fatalf("unexpected archive months: %+v", ov.TaskStats.ArchiveMonths)
	}

	// 按正文关键词搜索归档任务（跨 task.json + ws_docs.content）
	archivedTrue := true
	archRes, err := reg.ListTasks("demo-workspace", TaskFilter{Archived: &archivedTrue, Query: "QuantumDuckArchive"})
	if err != nil || archRes.Total != 1 || len(archRes.Tasks) != 1 || archRes.Tasks[0].ID != "done-1" {
		t.Fatalf("expected archived full-text search hit done-1, got res=%+v err=%v", archRes, err)
	}
	if len(archRes.Tasks[0].Docs) != 2 {
		t.Fatalf("expected prd.md + research/step1.md docs on archived task, got %+v", archRes.Tasks[0].Docs)
	}

	// 直接从 SQLite 读回归档任务正文与子目录 research 文档
	archDoc, err := reg.ReadDocument("demo-workspace", "task", "archive/2026-12/12-01-done/research/step1.md")
	if err != nil || !strings.Contains(archDoc.Content, "详细对比记录") {
		t.Fatalf("ReadDocument archived research doc failed: doc=%+v err=%v", archDoc, err)
	}

	// 验证老 Trellis 归档任务也能直接查到并读取
	trellisArch, err := reg.ListTasks("infra-sample-infra", TaskFilter{Archived: &archivedTrue, Month: "2026-11"})
	if err != nil || trellisArch.Total != 1 || trellisArch.Tasks[0].ID != "old-migration" {
		t.Fatalf("expected trellis archive hit old-migration, got res=%+v err=%v", trellisArch, err)
	}
	trellisDoc, err := reg.ReadDocument("infra-sample-infra", "task", "archive/2026-11/11-20-old-migration/prd.md")
	if err != nil || !strings.Contains(trellisDoc.Content, "迁移步骤") {
		t.Fatalf("ReadDocument trellis archive failed: doc=%+v err=%v", trellisDoc, err)
	}

	// 符号链接 escape.md 不应入库；路径穿越与非 Markdown 必须返回 ErrInvalidDocPath
	if _, err := reg.ReadDocument("demo-workspace", "spec", "escape.md"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected symlink spec to be skipped during sync, got %v", err)
	}
	if _, err := reg.ReadDocument("demo-workspace", "task", "../.runtime/events-2026-12.jsonl"); !errors.Is(err, ErrInvalidDocPath) {
		t.Fatalf("expected traversal path to be rejected, got %v", err)
	}
	if _, err := reg.ReadDocument("demo-workspace", "task", "12-19-parent-task/task.json"); !errors.Is(err, ErrInvalidDocPath) {
		t.Fatalf("expected non-markdown doc to be rejected, got %v", err)
	}

	// 验证跨机 CLI 增量推送到独立远端 Registry（BuildRemoteSyncPayloads + SyncRemote）
	remoteReg, err := NewRegistryWithDB(filepath.Join(t.TempDir(), "remote.db"), nil)
	if err != nil {
		t.Fatalf("NewRegistryWithDB remote failed: %v", err)
	}
	t.Cleanup(func() { _ = remoteReg.Close() })

	payloads, err := BuildRemoteSyncPayloads(
		[]core.WorkspaceMount{{Name: "laptop-ws", Path: root}},
		"laptop-mac",
		func(wsID string) (map[string]string, error) {
			h, err := remoteReg.GetHashes(wsID)
			if err != nil {
				return nil, err
			}
			return h.Hashes, nil
		},
	)
	if err != nil || len(payloads) != 2 {
		t.Fatalf("BuildRemoteSyncPayloads failed: len=%d err=%v", len(payloads), err)
	}
	for _, p := range payloads {
		if _, err := remoteReg.SyncRemote(p); err != nil {
			t.Fatalf("SyncRemote(%s) failed: %v", p.Workspace.ID, err)
		}
	}
	if remoteReg.Count() != 2 {
		t.Fatalf("expected 2 remote workspaces synced, got %d", remoteReg.Count())
	}
	remoteDoc, err := remoteReg.ReadDocument("laptop-ws", "task", "12-19-parent-task/prd.md")
	if err != nil || !strings.Contains(remoteDoc.Content, "支持看板与半屏抽屉") {
		t.Fatalf("remote synced doc readback failed: doc=%+v err=%v", remoteDoc, err)
	}

	// 二次跨机同步应产生 0 变更（全量 SHA-256 命中）
	payloads2, err := BuildRemoteSyncPayloads(
		[]core.WorkspaceMount{{Name: "laptop-ws", Path: root}},
		"laptop-mac",
		func(wsID string) (map[string]string, error) {
			h, err := remoteReg.GetHashes(wsID)
			if err != nil {
				return nil, err
			}
			return h.Hashes, nil
		},
	)
	if err != nil {
		t.Fatalf("second BuildRemoteSyncPayloads failed: %v", err)
	}
	for _, p := range payloads2 {
		if len(p.UpsertTasks) != 0 || len(p.UpsertSpecs) != 0 || len(p.UpsertDocs) != 0 {
			t.Fatalf("expected 0 diff on second remote sync for %s, got tasks=%d specs=%d docs=%d",
				p.Workspace.ID, len(p.UpsertTasks), len(p.UpsertSpecs), len(p.UpsertDocs))
		}
	}
}

func TestAllWorkspacesAggregation(t *testing.T) {
	t.Parallel()
	st, err := NewStore(":memory:")
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	// 仓库 A：有父子任务、1 条归档任务、1 篇 Spec 且命中 telemetry
	_, err = st.ApplySync(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID:          "ws-alpha",
			Name:        "alpha-repo",
			Kind:        FrameworkFernFlow,
			DataDirName: ".fernflow",
			SourceMode:  "local",
		},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					DirName:   "12-20-shared-dir",
					RelDir:    "12-20-shared-dir",
					ID:        "12-20-shared-dir",
					Name:      "12-20-shared-dir",
					Title:     "Alpha 父任务",
					Status:    "in_progress",
					Priority:  "P1",
					CreatedAt: "2026-12-20",
				},
			},
			{
				Task: TaskNode{
					DirName:   "12-20-child",
					RelDir:    "12-20-child",
					ID:        "12-20-child",
					Name:      "12-20-child",
					Title:     "Alpha 子任务",
					Status:    "planning",
					Parent:    "12-20-shared-dir",
					CreatedAt: "2026-12-20",
				},
			},
			{
				Task: TaskNode{
					DirName:      "12-01-old",
					RelDir:       "archive/2026-12/12-01-old",
					ArchiveMonth: "2026-12",
					Archived:     true,
					ID:           "12-01-old",
					Name:         "12-01-old",
					Title:        "Alpha 归档任务",
					Status:       "completed",
					CompletedAt:  "2026-12-05",
				},
			},
		},
		UpsertSpecs: []SyncSpecRecord{
			{
				Spec: SpecDoc{
					RelPath:        "backend/api.md",
					Title:          "Alpha API 规范",
					Status:         "active",
					HasFrontmatter: true,
					LastVerified:   "2026-12-19",
					SizeBytes:      1024,
					LineCount:      40,
				},
			},
		},
		UpsertEvents: []TelemetryEvent{
			{
				EventID:    "ev-alpha-1",
				Timestamp:  "2026-12-20T08:00:00Z",
				Action:     "spec",
				Subaction:  "match",
				DurationMs: 12,
				OK:         true,
				Host:       "host-a",
				Payload: map[string]any{
					"matched_specs": []any{"backend/api.md"},
				},
			},
		},
	}, now)
	if err != nil {
		t.Fatalf("ApplySync ws-alpha failed: %v", err)
	}

	// 仓库 B：故意使用与 A 相同的任务目录名 12-20-shared-dir 与 Spec 路径 backend/api.md，且无 telemetry
	_, err = st.ApplySync(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID:          "ws-beta",
			Name:        "beta-service",
			Kind:        FrameworkTrellis,
			DataDirName: ".trellis",
			SourceMode:  "remote",
		},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					DirName:   "12-20-shared-dir",
					RelDir:    "12-20-shared-dir",
					ID:        "12-20-shared-dir",
					Name:      "12-20-shared-dir",
					Title:     "Beta 独立任务",
					Status:    "todo",
					Priority:  "P2",
					CreatedAt: "2026-12-19",
				},
			},
			{
				Task: TaskNode{
					DirName:      "11-15-legacy",
					RelDir:       "archive/2026-11/11-15-legacy",
					ArchiveMonth: "2026-11",
					Archived:     true,
					ID:           "11-15-legacy",
					Name:         "11-15-legacy",
					Title:        "Beta 归档任务",
					Status:       "done",
					CompletedAt:  "2026-11-20",
				},
			},
		},
		UpsertSpecs: []SyncSpecRecord{
			{
				Spec: SpecDoc{
					RelPath:        "backend/api.md",
					Title:          "Beta API 规范",
					Status:         "active",
					HasFrontmatter: true,
					LastVerified:   "2026-12-19",
					SizeBytes:      800,
					LineCount:      30,
				},
			},
		},
	}, now)
	if err != nil {
		t.Fatalf("ApplySync ws-beta failed: %v", err)
	}

	ov, err := st.Overview(AllWorkspacesID, 90, now)
	if err != nil {
		t.Fatalf("Overview(__all__) failed: %v", err)
	}
	if ov.Workspace.ID != AllWorkspacesID || ov.Workspace.Name != "全部工作区" {
		t.Fatalf("unexpected aggregate workspace meta: %+v", ov.Workspace)
	}
	if ov.TaskStats.Active != 3 || ov.TaskStats.Archived != 2 || ov.TaskStats.Total != 5 {
		t.Fatalf("unexpected aggregate task stats: %+v", ov.TaskStats)
	}
	// 树根节点应为 2 条（Alpha 父任务 + Beta 独立任务），Alpha 子任务只挂在 Alpha 父任务下
	if len(ov.TaskTree) != 2 {
		t.Fatalf("expected 2 root nodes in aggregate task tree, got %d", len(ov.TaskTree))
	}
	for _, root := range ov.TaskTree {
		if root.WorkspaceID == "ws-alpha" {
			if root.WorkspaceName != "alpha-repo" || len(root.Children) != 1 || root.Children[0].ID != "12-20-child" {
				t.Fatalf("alpha root mismatch: %+v", root)
			}
		} else if root.WorkspaceID == "ws-beta" {
			if root.WorkspaceName != "beta-service" || len(root.Children) != 0 {
				t.Fatalf("beta root should not inherit alpha child: %+v", root)
			}
		} else {
			t.Fatalf("unexpected root workspace_id: %+v", root)
		}
	}

	// Spec 聚合：两篇同名 backend/api.md 应分属各自工作区，且无 telemetry 的 Beta 不应被误判为僵尸 Spec
	if ov.Specs.Summary.Total != 2 {
		t.Fatalf("expected 2 aggregate specs, got %d", ov.Specs.Summary.Total)
	}
	if ov.Specs.Summary.ZombieCount != 0 {
		t.Fatalf("beta spec without telemetry must not be flagged as zombie, got %d", ov.Specs.Summary.ZombieCount)
	}
	if len(ov.Specs.HotSpecs) != 1 || ov.Specs.HotSpecs[0].WorkspaceID != "ws-alpha" || ov.Specs.HotSpecs[0].HitCount != 1 {
		t.Fatalf("unexpected hot specs: %+v", ov.Specs.HotSpecs)
	}

	// 归档列表跨仓聚合与按工作区名称检索
	archivedOnly := true
	archRes, err := st.ListTasks(AllWorkspacesID, TaskFilter{Archived: &archivedOnly})
	if err != nil {
		t.Fatalf("ListTasks(__all__, archived) failed: %v", err)
	}
	if archRes.Total != 2 || len(archRes.Months) != 2 {
		t.Fatalf("unexpected aggregate archived result: total=%d months=%+v", archRes.Total, archRes.Months)
	}
	betaRes, err := st.ListTasks(AllWorkspacesID, TaskFilter{Archived: &archivedOnly, Query: "beta-service"})
	if err != nil {
		t.Fatalf("ListTasks(__all__, query workspace name) failed: %v", err)
	}
	if betaRes.Total != 1 || betaRes.Tasks[0].WorkspaceID != "ws-beta" {
		t.Fatalf("expected 1 task matching beta-service, got %+v", betaRes)
	}

	// 调用事件跨仓聚合
	evs, evTotal, err := st.ListEvents(AllWorkspacesID, EventFilter{Days: 90, Query: "alpha-repo"}, now)
	if err != nil {
		t.Fatalf("ListEvents(__all__) failed: %v", err)
	}
	if evTotal != 1 || len(evs) != 1 || evs[0].WorkspaceName != "alpha-repo" {
		t.Fatalf("unexpected aggregate events: total=%d evs=%+v", evTotal, evs)
	}
	// 验证 ListEvents 的 limit + offset 分页切片与越界回退
	page1, totalAll, err := st.ListEvents(AllWorkspacesID, EventFilter{Days: 90, Limit: 1, Offset: 0}, now)
	if err != nil {
		t.Fatalf("ListEvents page1 failed: %v", err)
	}
	page2, totalAll2, err := st.ListEvents(AllWorkspacesID, EventFilter{Days: 90, Limit: 1, Offset: 1}, now)
	if err != nil {
		t.Fatalf("ListEvents page2 failed: %v", err)
	}
	pageEmpty, _, err := st.ListEvents(AllWorkspacesID, EventFilter{Days: 90, Limit: 1, Offset: 99}, now)
	if err != nil {
		t.Fatalf("ListEvents overflow offset failed: %v", err)
	}
	if totalAll != totalAll2 || len(page1) != 1 || (totalAll > 1 && (len(page2) != 1 || page1[0].EventID == page2[0].EventID)) || len(pageEmpty) != 0 {
		t.Fatalf("unexpected paginated events: total=%d p1=%+v p2=%+v empty=%+v", totalAll, page1, page2, pageEmpty)
	}
}

func TestLegacyDBMigrationPreservesTasks(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "legacy-workspaces.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw legacy db: %v", err)
	}
	legacyDDL := []string{
		`CREATE TABLE ws_workspaces (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			rel_path TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL,
			data_dir_name TEXT NOT NULL,
			source_host TEXT NOT NULL DEFAULT '',
			source_mode TEXT NOT NULL DEFAULT 'local',
			last_synced_at TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE TABLE ws_tasks (
			workspace_id TEXT NOT NULL,
			rel_dir TEXT NOT NULL,
			dir_name TEXT NOT NULL,
			archived INTEGER NOT NULL DEFAULT 0,
			archive_month TEXT NOT NULL DEFAULT '',
			id TEXT NOT NULL,
			name TEXT NOT NULL,
			title TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			priority TEXT NOT NULL DEFAULT '',
			scope TEXT NOT NULL DEFAULT '',
			assignee TEXT NOT NULL DEFAULT '',
			parent TEXT NOT NULL DEFAULT '',
			repos_json TEXT NOT NULL DEFAULT '[]',
			branch TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT '',
			completed_at TEXT NOT NULL DEFAULT '',
			docs_json TEXT NOT NULL DEFAULT '[]',
			content_hash TEXT NOT NULL DEFAULT '',
			mtime_ns INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (workspace_id, rel_dir)
		);`,
		`INSERT INTO ws_workspaces (id, name, kind, data_dir_name) VALUES ('ws-old', 'legacy-repo', 'trellis', '.trellis');`,
		`INSERT INTO ws_tasks (workspace_id, rel_dir, dir_name, id, name, title, status, created_at) VALUES ('ws-old', '12-01-old', '12-01-old', 'old', 'old', '历史任务', 'in_progress', '2026-12-01');`,
	}
	for _, stmt := range legacyDDL {
		if _, err := rawDB.Exec(stmt); err != nil {
			t.Fatalf("seed legacy schema failed: %v", err)
		}
	}
	_ = rawDB.Close()

	st, err := NewStore(dbPath)
	if err != nil {
		t.Fatalf("NewStore migration failed: %v", err)
	}
	defer st.Close()

	res, err := st.ListTasks("ws-old", TaskFilter{})
	if err != nil {
		t.Fatalf("ListTasks after migration failed: %v", err)
	}
	if res.Total != 1 || len(res.Tasks) != 1 {
		t.Fatalf("expected 1 preserved legacy task, got %+v", res)
	}
	got := res.Tasks[0]
	if got.SourceKind != "trellis" {
		t.Fatalf("expected fallback source_kind=trellis, got %q", got.SourceKind)
	}
	if got.UpdatedAt != "2026-12-01" {
		t.Fatalf("expected fallback updated_at=2026-12-01, got %q", got.UpdatedAt)
	}
}

func TestMultiDimensionalTaskFiltersAndSort(t *testing.T) {
	t.Parallel()
	st, err := NewStore(":memory:")
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer st.Close()

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	_, err = st.ApplySync(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID: "ws-local", Name: "local-repo", Kind: FrameworkFernFlow, DataDirName: ".fernflow", SourceMode: "local",
		},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					RelDir: "12-10-a", DirName: "12-10-a", ID: "a", Name: "a", Title: "本地任务 A",
					Status: "in_progress", Priority: "P2", Assignee: "alice",
					Labels: []string{"backend", "API"}, CreatedAt: "2026-12-10", UpdatedAt: "2026-12-15T09:00:00Z",
				},
			},
			{
				Task: TaskNode{
					RelDir: "archive/2026-12/12-05-done", DirName: "12-05-done", ID: "done", Name: "done", Title: "本地已归档",
					Status: "completed", Priority: "", Archived: true, ArchiveMonth: "2026-12",
					Labels: []string{"ops"}, CreatedAt: "2026-12-01", UpdatedAt: "2026-12-05T10:00:00Z", CompletedAt: "2026-12-05",
				},
			},
		},
	}, now)
	if err != nil {
		t.Fatalf("ApplySync local: %v", err)
	}

	_, err = st.ApplySync(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID: "src-gl-1", Name: "Example GitLab", Kind: FrameworkGitLab, DataDirName: "gitlab", SourceMode: "external",
		},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					SourceKind: "gitlab", ExternalID: "team/app#42", ExternalURL: "https://gitlab.example.com/team/app/-/issues/42",
					RelDir: "issue-42", DirName: "issue-42", ID: "42", Name: "issue-42", Title: "修复登录白屏",
					Status: "blocked", Priority: "P0", Author: "bob", Assignee: "bob", Milestone: "v1.2",
					Labels: []string{"bug", "frontend"}, CreatedAt: "2026-12-18T08:00:00Z", UpdatedAt: "2026-12-20T10:30:00Z",
				},
			},
			{
				Task: TaskNode{
					SourceKind: "gitlab", ExternalID: "team/app#43", ExternalURL: "https://gitlab.example.com/team/app/-/issues/43",
					RelDir: "issue-43", DirName: "issue-43", ID: "43", Name: "issue-43", Title: "补充多源筛选单测",
					Status: "planning", Priority: "P1", Author: "bob", Assignee: "",
					Labels: []string{"feat", "api"}, CreatedAt: "2026-12-19T08:00:00Z", UpdatedAt: "2026-12-19T11:00:00Z",
				},
			},
		},
	}, now)
	if err != nil {
		t.Fatalf("ApplySync gitlab: %v", err)
	}

	// 1. 多选来源 + 多选标签（大小写不敏感）
	res, err := st.ListTasks(AllWorkspacesID, TaskFilter{
		Sources: []string{"fernflow", "gitlab"},
		Labels:  []string{"api"},
		Sort:    "priority",
	})
	if err != nil {
		t.Fatalf("ListTasks multi-filter: %v", err)
	}
	if res.Total != 2 || res.Tasks[0].ID != "43" || res.Tasks[1].ID != "a" {
		t.Fatalf("expected [43(P1), a(P2)], got total=%d ids=%v", res.Total, []string{res.Tasks[0].ID, res.Tasks[1].ID})
	}

	// 2. 时间维度与日期边界筛选（created_at）
	res, err = st.ListTasks(AllWorkspacesID, TaskFilter{
		TimeField: "created_at",
		Since:     "2026-12-18",
		Until:     "2026-12-19",
		Sort:      "updated_desc",
	})
	if err != nil {
		t.Fatalf("ListTasks time range: %v", err)
	}
	if res.Total != 2 || res.Tasks[0].ID != "42" || res.Tasks[1].ID != "43" {
		t.Fatalf("unexpected time range result: total=%d", res.Total)
	}

	// 3. 未指派负责人 + 无优先级组合筛选
	res, err = st.ListTasks(AllWorkspacesID, TaskFilter{
		Assignees:  []string{UnassignedFilterValue},
		Priorities: []string{"NONE"},
	})
	if err != nil {
		t.Fatalf("ListTasks unassigned+NONE: %v", err)
	}
	if res.Total != 1 || res.Tasks[0].ID != "done" {
		t.Fatalf("expected only 'done' task, got %+v", res)
	}

	// 4. 按外部 ID 检索
	res, err = st.ListTasks(AllWorkspacesID, TaskFilter{Query: "team/app#42"})
	if err != nil {
		t.Fatalf("ListTasks external_id query: %v", err)
	}
	if res.Total != 1 || res.Tasks[0].ExternalID != "team/app#42" {
		t.Fatalf("expected match by external_id, got %+v", res)
	}

	// 4.5 LocalWorkspacesID (__local__) 应仅聚合本地/跨机 FernFlow/Trellis 仓库，排除外部 GitLab 源
	localOv, err := st.Overview(LocalWorkspacesID, 90, now)
	if err != nil {
		t.Fatalf("Overview(__local__) failed: %v", err)
	}
	if localOv.Workspace.ID != LocalWorkspacesID || localOv.TaskStats.Active != 1 || localOv.TaskStats.Archived != 1 {
		t.Fatalf("expected __local__ to only include local tasks (1 active, 1 archived), got %+v", localOv.TaskStats)
	}
	localList, err := st.ListTasks(LocalWorkspacesID, TaskFilter{})
	if err != nil || localList.Total != 2 {
		t.Fatalf("ListTasks(__local__) expected 2 local tasks, got total=%d err=%v", localList.Total, err)
	}

	// 5. 删除单个外部工作区不误伤本地工作区
	deleted, err := st.DeleteWorkspace("src-gl-1")
	if err != nil || !deleted {
		t.Fatalf("DeleteWorkspace failed: deleted=%v err=%v", deleted, err)
	}
	after, err := st.ListTasks(AllWorkspacesID, TaskFilter{})
	if err != nil {
		t.Fatalf("ListTasks after delete: %v", err)
	}
	if after.Total != 2 {
		t.Fatalf("expected 2 remaining local tasks, got %d", after.Total)
	}
}

func TestExternalWorkspacesPartitionAndCrossRuleDedup(t *testing.T) {
	t.Parallel()
	st, err := NewStore(filepath.Join(t.TempDir(), "workspaces.db"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer st.Close()

	now := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)

	// 1. 本地 FernFlow 仓库（1 活跃 + 1 归档，无 external_id，绝不被误去重）
	if _, err := st.ApplySync(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID: "local-repo", Name: "Local Repo", Kind: FrameworkFernFlow, DataDirName: ".fernflow", SourceMode: "local",
		},
		UpsertTasks: []SyncTaskRecord{
			{Task: TaskNode{SourceKind: "fernflow", RelDir: "t1", DirName: "t1", ID: "t1", Title: "本地任务", Status: "in_progress", UpdatedAt: "2026-12-20T09:00:00Z"}},
			{Task: TaskNode{SourceKind: "fernflow", RelDir: "archive/2026-12/t2", DirName: "t2", ID: "t2", Title: "本地归档", Status: "completed", Archived: true, ArchiveMonth: "2026-12", UpdatedAt: "2026-12-18T09:00:00Z"}},
		},
	}, now); err != nil {
		t.Fatalf("ApplySync local: %v", err)
	}

	// 2. 外部规则 A（如「指派给我」）：包含 #10(旧 todo)、#11(独有)、#20(旧未归档)、#30(归档)
	if _, err := st.ApplySync(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID: "src-gl-assigned", Name: "GitLab Assigned", Kind: FrameworkGitLab, DataDirName: "gitlab", SourceMode: "external",
		},
		UpsertTasks: []SyncTaskRecord{
			{Task: TaskNode{SourceKind: "gitlab", ExternalID: "team/app#10", RelDir: "gl-10", DirName: "gl-10", ID: "10", Title: "重叠工单 #10（旧快照）", Status: "todo", Assignee: "alice", UpdatedAt: "2026-12-20T08:00:00Z"}},
			{Task: TaskNode{SourceKind: "gitlab", ExternalID: "team/app#11", RelDir: "gl-11", DirName: "gl-11", ID: "11", Title: "仅指派给我 #11", Status: "in_progress", Assignee: "alice", UpdatedAt: "2026-12-20T09:00:00Z"}},
			{Task: TaskNode{SourceKind: "gitlab", ExternalID: "team/app#20", RelDir: "gl-20", DirName: "gl-20", ID: "20", Title: "即将关闭 #20（旧活跃快照）", Status: "in_progress", Assignee: "alice", UpdatedAt: "2026-12-19T12:00:00Z"}},
			{Task: TaskNode{SourceKind: "gitlab", ExternalID: "team/app#30", RelDir: "gl-30", DirName: "gl-30", ID: "30", Title: "重叠归档 #30", Status: "completed", Archived: true, ArchiveMonth: "2026-12", Assignee: "alice", UpdatedAt: "2026-12-15T10:00:00Z"}},
		},
	}, now); err != nil {
		t.Fatalf("ApplySync src-gl-assigned: %v", err)
	}

	// 3. 外部规则 B（如「指定项目全量」）：包含 #10(新 in_progress)、#12(独有)、#20(新已关闭归档)、#30(归档)
	if _, err := st.ApplySync(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID: "src-gl-project", Name: "GitLab Project", Kind: FrameworkGitLab, DataDirName: "gitlab", SourceMode: "external",
		},
		UpsertTasks: []SyncTaskRecord{
			{Task: TaskNode{SourceKind: "gitlab", ExternalID: "team/app#10", RelDir: "gl-10", DirName: "gl-10", ID: "10", Title: "重叠工单 #10（最新快照）", Status: "in_progress", Assignee: "alice", UpdatedAt: "2026-12-20T11:00:00Z"}},
			{Task: TaskNode{SourceKind: "gitlab", ExternalID: "team/app#12", RelDir: "gl-12", DirName: "gl-12", ID: "12", Title: "仅项目全量 #12", Status: "todo", Assignee: "bob", UpdatedAt: "2026-12-20T10:00:00Z"}},
			{Task: TaskNode{SourceKind: "gitlab", ExternalID: "team/app#20", RelDir: "gl-20", DirName: "gl-20", ID: "20", Title: "已关闭 #20（最新归档快照）", Status: "completed", Archived: true, ArchiveMonth: "2026-12", Assignee: "alice", UpdatedAt: "2026-12-20T12:00:00Z"}},
			{Task: TaskNode{SourceKind: "gitlab", ExternalID: "team/app#30", RelDir: "gl-30", DirName: "gl-30", ID: "30", Title: "重叠归档 #30", Status: "completed", Archived: true, ArchiveMonth: "2026-12", Assignee: "alice", UpdatedAt: "2026-12-16T10:00:00Z"}},
		},
	}, now); err != nil {
		t.Fatalf("ApplySync src-gl-project: %v", err)
	}

	// 验证 __external__ Overview：活跃应为 #10/#11/#12 共 3 条；归档应为 #20/#30 共 2 条（#20 不应再出现在活跃里，#30 不重复计数）
	extOv, err := st.Overview(ExternalWorkspacesID, 90, now)
	if err != nil {
		t.Fatalf("Overview(__external__): %v", err)
	}
	if extOv.Workspace.ID != ExternalWorkspacesID || extOv.TaskStats.Active != 3 || extOv.TaskStats.Archived != 2 {
		t.Fatalf("expected __external__ 3 active + 2 archived, got %+v", extOv.TaskStats)
	}
	if len(extOv.TaskStats.ArchiveMonths) != 1 || extOv.TaskStats.ArchiveMonths[0].Month != "2026-12" || extOv.TaskStats.ArchiveMonths[0].Count != 2 {
		t.Fatalf("expected deduplicated archive month 2026-12 count=2, got %+v", extOv.TaskStats.ArchiveMonths)
	}
	for _, task := range extOv.Tasks {
		if task.ExternalID == "team/app#10" && task.Status != "in_progress" {
			t.Fatalf("expected #10 to keep newest status in_progress, got %q", task.Status)
		}
		if task.ExternalID == "team/app#20" {
			t.Fatalf("#20 was closed in newer snapshot and must not appear in active tasks")
		}
	}

	// 验证 __external__ ListTasks：筛选 status=todo 不应“复活” #10 的旧 todo 快照，只应命中 #12
	todoRes, err := st.ListTasks(ExternalWorkspacesID, TaskFilter{Statuses: []string{"todo"}})
	if err != nil {
		t.Fatalf("ListTasks(__external__, todo): %v", err)
	}
	if todoRes.Total != 1 || len(todoRes.Tasks) != 1 || todoRes.Tasks[0].ExternalID != "team/app#12" {
		t.Fatalf("expected only #12 for status=todo after dedup, got total=%d tasks=%+v", todoRes.Total, todoRes.Tasks)
	}

	// 验证按负责人筛选（指派给我）在去重后精确返回 alice 的 2 条归档（#20, #30）
	archivedTrue := true
	aliceArchived, err := st.ListTasks(ExternalWorkspacesID, TaskFilter{Archived: &archivedTrue, Assignees: []string{"alice"}})
	if err != nil {
		t.Fatalf("ListTasks(__external__, archived, alice): %v", err)
	}
	if aliceArchived.Total != 2 {
		t.Fatalf("expected 2 deduplicated archived tasks for alice, got %d", aliceArchived.Total)
	}

	// 验证 __local__ 只含本地 1 活跃 + 1 归档
	localOv, err := st.Overview(LocalWorkspacesID, 90, now)
	if err != nil {
		t.Fatalf("Overview(__local__): %v", err)
	}
	if localOv.TaskStats.Active != 1 || localOv.TaskStats.Archived != 1 {
		t.Fatalf("expected __local__ 1 active + 1 archived, got %+v", localOv.TaskStats)
	}

	// 验证 __all__ 同样自动去重（本地 1+1 + 外部去重 3+2 = 4 活跃 + 3 归档）
	allOv, err := st.Overview(AllWorkspacesID, 90, now)
	if err != nil {
		t.Fatalf("Overview(__all__): %v", err)
	}
	if allOv.TaskStats.Active != 4 || allOv.TaskStats.Archived != 3 {
		t.Fatalf("expected __all__ 4 active + 3 archived, got %+v", allOv.TaskStats)
	}

	// 验证按仓库（Repos）多选筛选：兼容外部 external_id 前缀（如 team/app）与本地 repos_json
	if _, err := st.ApplySync(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID: "src-gl-other", Name: "GitLab Other", Kind: FrameworkGitLab, DataDirName: "gitlab", SourceMode: "external",
		},
		UpsertTasks: []SyncTaskRecord{
			{Task: TaskNode{SourceKind: "gitlab", ExternalID: "team/other-svc#99", RelDir: "gl-99", DirName: "gl-99", ID: "99", Title: "另一个仓库工单", Status: "todo", UpdatedAt: "2026-12-20T13:00:00Z"}},
		},
	}, now); err != nil {
		t.Fatalf("ApplySync src-gl-other: %v", err)
	}

	repoSingle, err := st.ListTasks(ExternalWorkspacesID, TaskFilter{Repos: []string{"team/other-svc"}})
	if err != nil {
		t.Fatalf("ListTasks(__external__, repos=team/other-svc): %v", err)
	}
	if repoSingle.Total != 1 || repoSingle.Tasks[0].ExternalID != "team/other-svc#99" {
		t.Fatalf("expected 1 task in team/other-svc, got total=%d tasks=%+v", repoSingle.Total, repoSingle.Tasks)
	}

	repoMulti, err := st.ListTasks(ExternalWorkspacesID, TaskFilter{Repos: []string{"TEAM/APP", "team/other-svc"}})
	if err != nil {
		t.Fatalf("ListTasks(__external__, multi repos): %v", err)
	}
	if repoMulti.Total != 6 {
		t.Fatalf("expected 6 deduplicated tasks across both repos (5+1), got %d", repoMulti.Total)
	}

	// 验证本地任务 meta.fernflow.repos 对象数组解析及单仓工作区名回退筛选
	parsedNode, ok := parseTaskBytes(
		[]byte(`{"id":"multi-repo-task","title":"多仓任务","status":"in_progress","meta":{"fernflow":{"repos":[{"path":"agents/askify","remote":"https://git.example.com/org/askify.git"}]}}}`),
		taskDirCandidate{relDir: "12-20-multi", dirName: "12-20-multi"},
		nil,
		now,
		FrameworkFernFlow,
	)
	if !ok || len(parsedNode.Repos) != 1 || parsedNode.Repos[0] != "agents/askify" {
		t.Fatalf("expected meta.fernflow.repos path extracted, got ok=%v repos=%+v", ok, parsedNode.Repos)
	}
	activeOnly := false
	localByWsName, err := st.ListTasks(LocalWorkspacesID, TaskFilter{Archived: &activeOnly, Repos: []string{"Local Repo"}})
	if err != nil {
		t.Fatalf("ListTasks(__local__, repos=Local Repo): %v", err)
	}
	if localByWsName.Total != 1 || localByWsName.Tasks[0].ID != "t1" {
		t.Fatalf("expected local task without repos to match workspace_name fallback, got total=%d tasks=%+v", localByWsName.Total, localByWsName.Tasks)
	}
}

func TestArchivedFernFlowResolutionStatusMapping(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name       string
		archived   bool
		rawJSON    string
		wantStatus string
	}{
		{
			name:       "archived deferred resolution maps to deferred",
			archived:   true,
			rawJSON:    `{"id":"later","title":"长期暂缓","status":"completed","meta":{"fernflow":{"resolution":"deferred","reason":"排期延后"}}}`,
			wantStatus: "deferred",
		},
		{
			name:       "archived cancelled resolution maps to cancelled",
			archived:   true,
			rawJSON:    `{"id":"drop","title":"已取消","status":"completed","meta":{"fernflow":{"resolution":"cancelled","reason":"需求取消"}}}`,
			wantStatus: "cancelled",
		},
		{
			name:       "archived superseded resolution maps to superseded",
			archived:   true,
			rawJSON:    `{"id":"old","title":"已替代","status":"completed","meta":{"fernflow":{"resolution":"superseded","reason":"由新方案替代"}}}`,
			wantStatus: "superseded",
		},
		{
			name:       "archived normal completed stays completed",
			archived:   true,
			rawJSON:    `{"id":"done","title":"已完成","status":"completed"}`,
			wantStatus: "completed",
		},
		{
			name:       "active review and blocked statuses pass through unchanged",
			archived:   false,
			rawJSON:    `{"id":"rev","title":"待审任务","status":"review"}`,
			wantStatus: "review",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node, ok := parseTaskBytes(
				[]byte(tc.rawJSON),
				taskDirCandidate{
					relDir:       "12-27-case",
					dirName:      "12-27-case",
					archived:     tc.archived,
					archiveMonth: "2026-12",
				},
				nil,
				now,
				FrameworkFernFlow,
			)
			if !ok {
				t.Fatalf("parseTaskBytes returned ok=false")
			}
			if node.Status != tc.wantStatus {
				t.Fatalf("expected status %q, got %q", tc.wantStatus, node.Status)
			}
		})
	}
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
