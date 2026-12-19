package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mudssky/agent-bench/internal/core"
)

func TestWorkspaceAdapterDiscoveryTasksSpecsTelemetryAndSecurity(t *testing.T) {
	root := t.TempDir()

	// 1. 根目录配置 FernFlow：包含父子任务、归档任务、Spec 与运行期事件日志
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
	mustWriteFile(t, filepath.Join(root, ".fernflow", "tasks", "12-19-parent-task", "prd.md"), "# 父任务 PRD\n\n目标描述。\n")
	mustWriteFile(t, filepath.Join(root, ".fernflow", "tasks", "12-19-child-task", "task.json"), `{
		"id": "child-task",
		"name": "child-task",
		"title": "子任务：Spec 体检面板",
		"status": "planning",
		"priority": "P2",
		"parent": "12-19-parent-task",
		"createdAt": "2026-12-19"
	}`)
	mustWriteFile(t, filepath.Join(root, ".fernflow", "archive", "2026-12", "12-01-done", "task.json"), `{"id":"done-1","title":"已归档任务","status":"completed"}`)

	// Spec 文档：1 篇健康热门、1 篇超长+未校验僵尸、1 篇占位符模板、1 篇归档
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
	mustWriteFile(t, filepath.Join(root, ".fernflow", "spec", "_archive", "old.md"), "---\nstatus: active\n---\n# 历史规范\n")

	// 运行期调用事件（events-2026-12.jsonl）
	eventsContent := strings.Join([]string{
		`{"schema_version":1,"event_id":"ev-1","ts":"2026-12-19T10:00:00Z","action":"spec","subaction":"match","duration_ms":18.5,"ok":true,"exit_code":0,"host":"claude","task_id":"12-19-parent-task","payload":{"matched_specs":["backend/api.md"],"zero_hit":false}}`,
		`{"schema_version":1,"event_id":"ev-2","ts":"2026-12-19T10:05:00Z","action":"spec","subaction":"match","duration_ms":25.0,"ok":true,"exit_code":0,"host":"codex","task_id":"12-19-parent-task","payload":{"matched_specs":[],"zero_hit":true,"candidate_dirs":["web/src/components"]}}`,
		`{"schema_version":1,"event_id":"ev-3","ts":"2026-12-19T10:10:00Z","action":"spec","subaction":"audit","duration_ms":42.0,"ok":true,"exit_code":0,"host":"claude","payload":{"stale_paths_by_spec":["backend/api.md"]}}`,
		`{"schema_version":1,"event_id":"ev-4","ts":"2026-12-19T10:15:00Z","action":"context","duration_ms":55.0,"ok":true,"exit_code":0,"host":"claude","task_id":"12-19-parent-task","payload":{"truncated":true}}`,
		`{"schema_version":1,"event_id":"ev-5","ts":"2026-12-19T10:20:00Z","action":"verify","duration_ms":120.0,"ok":false,"exit_code":1,"error_code":"verify_gate","host":"codex","task_id":"12-19-child-task"}`,
	}, "\n") + "\n"
	mustWriteFile(t, filepath.Join(root, ".fernflow", ".runtime", "events-2026-12.jsonl"), eventsContent)

	// 2. 子仓（infra/sample-infra）使用 .trellis 且混有空 .fernflow 骨架（空骨架不应被当作独立工作区）
	mustWriteFile(t, filepath.Join(root, "infra", "sample-infra", ".trellis", "tasks", "12-15-deploy", "task.json"), `{
		"id": "deploy",
		"title": "部署服务",
		"status": "completed",
		"priority": "P1",
		"createdAt": "2026-12-15"
	}`)
	mustWriteFile(t, filepath.Join(root, "infra", "sample-infra", ".trellis", "fernflow.json"), `{"mode":"trellis"}`)
	mustWriteFile(t, filepath.Join(root, "infra", "sample-infra", ".trellis", ".runtime", "fernflow", "events-2026-12.jsonl"),
		`{"schema_version":1,"event_id":"sub-1","ts":"2026-12-19T11:00:00Z","action":"validate","duration_ms":12.0,"ok":true,"exit_code":0,"host":"claude"}`+"\n")

	// 仅含 .gitignore 的空 .fernflow 目录应被忽略
	mustWriteFile(t, filepath.Join(root, "apps", "empty-shell", ".fernflow", ".gitignore"), "*\n")

	reg := NewRegistry([]core.WorkspaceMount{{Name: "demo-workspace", Path: root}})
	reg.SetNowForTest(func() time.Time {
		return time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	})

	list := reg.List()
	if len(list) != 2 {
		t.Fatalf("expected 2 discovered workspaces (root + infra/sample-infra), got %d: %+v", len(list), list)
	}
	if list[0].ID != "demo-workspace" || list[0].Kind != FrameworkFernFlow {
		t.Fatalf("unexpected primary workspace summary: %+v", list[0])
	}
	if list[1].Name != "infra/sample-infra" || list[1].Kind != FrameworkHybrid || list[1].EventCount != 1 {
		t.Fatalf("unexpected sub workspace summary: %+v", list[1])
	}

	ov, err := reg.Overview("demo-workspace", 90)
	if err != nil {
		t.Fatalf("Overview failed: %v", err)
	}
	if ov.TaskStats.Active != 2 || ov.TaskStats.Archived != 1 || len(ov.TaskTree) != 1 || len(ov.TaskTree[0].Children) != 1 {
		t.Fatalf("unexpected task tree/stats: stats=%+v tree=%+v", ov.TaskStats, ov.TaskTree)
	}
	if ov.Specs.Summary.Total != 5 || ov.Specs.Summary.Archived != 1 || ov.Specs.Summary.OversizedCount != 1 || ov.Specs.Summary.StubCount != 1 || ov.Specs.Summary.StaleCount != 1 {
		t.Fatalf("unexpected spec summary: %+v", ov.Specs.Summary)
	}
	if len(ov.Specs.HotSpecs) != 1 || ov.Specs.HotSpecs[0].RelPath != "backend/api.md" {
		t.Fatalf("unexpected hot specs: %+v", ov.Specs.HotSpecs)
	}
	if len(ov.Specs.FragileSpecs) != 1 || ov.Specs.FragileSpecs[0].StaleHits != 1 {
		t.Fatalf("unexpected fragile specs: %+v", ov.Specs.FragileSpecs)
	}
	if ov.Specs.Summary.ZombieCount != 2 {
		t.Fatalf("expected 2 zombie specs (legacy-giant + stub), got %d: %+v", ov.Specs.Summary.ZombieCount, ov.Specs.ZombieSpecs)
	}
	if ov.Telemetry.TotalEvents != 5 || ov.Telemetry.ErrorEvents != 1 || ov.Telemetry.TruncatedCount != 1 || ov.Telemetry.ZeroHitCount != 1 {
		t.Fatalf("unexpected telemetry report: %+v", ov.Telemetry)
	}
	if len(ov.Telemetry.ZeroHitDirs) != 1 || ov.Telemetry.ZeroHitDirs[0].Name != "web/src/components" {
		t.Fatalf("unexpected zero-hit dirs: %+v", ov.Telemetry.ZeroHitDirs)
	}

	// 原始事件筛选
	failedEvents, totalFail, err := reg.Events("demo-workspace", EventFilter{Days: 90, OnlyFail: true})
	if err != nil || totalFail != 1 || len(failedEvents) != 1 || failedEvents[0].ErrorCode != "verify_gate" {
		t.Fatalf("unexpected failed events filter: total=%d events=%+v err=%v", totalFail, failedEvents, err)
	}

	// 只读文档安全读取与逃逸防护
	doc, err := reg.ReadDocument("demo-workspace", "task", "12-19-parent-task/prd.md")
	if err != nil || doc.Title != "父任务 PRD" || !strings.Contains(doc.Content, "目标描述") {
		t.Fatalf("ReadDocument task prd failed: doc=%+v err=%v", doc, err)
	}
	specDoc, err := reg.ReadDocument("demo-workspace", "spec", "backend/api.md")
	if err != nil || !strings.Contains(specDoc.Content, "后端 API 规范") {
		t.Fatalf("ReadDocument spec failed: doc=%+v err=%v", specDoc, err)
	}

	// 拒绝路径穿越与非 Markdown 文件
	if _, err := reg.ReadDocument("demo-workspace", "task", "../.runtime/events-2026-12.jsonl"); !errors.Is(err, ErrInvalidDocPath) {
		t.Fatalf("expected traversal path to be rejected, got %v", err)
	}
	if _, err := reg.ReadDocument("demo-workspace", "task", "12-19-parent-task/task.json"); !errors.Is(err, ErrInvalidDocPath) {
		t.Fatalf("expected non-markdown doc to be rejected, got %v", err)
	}

	// 拒绝符号链接逃逸
	outside := filepath.Join(t.TempDir(), "secret.md")
	mustWriteFile(t, outside, "# secret\n")
	linkPath := filepath.Join(root, ".fernflow", "spec", "escape.md")
	if err := os.Symlink(outside, linkPath); err == nil {
		if _, err := reg.ReadDocument("demo-workspace", "spec", "escape.md"); !errors.Is(err, ErrInvalidDocPath) {
			t.Fatalf("expected symlink escape to be rejected, got %v", err)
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
