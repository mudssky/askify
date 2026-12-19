package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mudssky/agent-bench/internal/core"
)

func TestWorkspaceAdapterSQLiteIncrementalSyncArchivesLegacyTrellisAndSecurity(t *testing.T) {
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
		"repos": ["agents/agent-bench"]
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
repos: [agents/agent-bench]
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

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
