package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/core"
)

func TestLocalFernFlowRoadmapSyncHydrationAndBaseline(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	ffDir := filepath.Join(tmp, ".fernflow")

	// 1. 创建归档基线任务与活跃任务（带 meta.fernflow.{roadmap,milestone,checkpoint,external_ref}）
	archivedDir := filepath.Join(ffDir, "archive", "2026-12", "12-20-baseline-task")
	activeDir := filepath.Join(ffDir, "tasks", "12-21-roadmap-view")
	roadmapDir := filepath.Join(ffDir, "roadmaps", "v0-workbench")
	for _, d := range []string{archivedDir, activeDir, roadmapDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	mustWriteFile(t, filepath.Join(archivedDir, "task.json"), `{
		"id": "12-20-baseline-task",
		"title": "历史基线能力",
		"status": "completed",
		"priority": "P1",
		"createdAt": "2026-12-20",
		"completedAt": "2026-12-20"
	}`)
	mustWriteFile(t, filepath.Join(archivedDir, "prd.md"), "# 历史基线\n\n已上线。")

	mustWriteFile(t, filepath.Join(activeDir, "task.json"), `{
		"id": "12-21-roadmap-view",
		"title": "工作区路线图适配",
		"status": "in_progress",
		"priority": "P1",
		"createdAt": "2026-12-21",
		"meta": {
			"fernflow": {
				"roadmap": "v0-workbench",
				"milestone": "v0-3-review",
				"checkpoint": "review",
				"external_ref": {
					"provider": "github",
					"kind": "issue",
					"ref": "acme/askify#42",
					"url": "https://github.com/acme/askify/issues/42"
				}
			}
		}
	}`)
	mustWriteFile(t, filepath.Join(activeDir, "prd.md"), "# 路线图适配 PRD\n\n正文内容。")

	mustWriteFile(t, filepath.Join(roadmapDir, "roadmap.json"), `{
		"schema": 1,
		"id": "v0-workbench",
		"title": "v0.x 演进路线",
		"description": "沉淀基线并推进路线图可视化",
		"status": "active",
		"naming": "version",
		"checkpoint_policy": "milestone",
		"createdAt": "2026-12-21",
		"milestones": [
			{
				"id": "v0-2-baseline",
				"title": "v0.2 已交付基线",
				"target_version": "v0.2.0",
				"acceptance": "已完成上线",
				"checkpoint": "none",
				"tasks": ["12-20-baseline-task"]
			},
			{
				"id": "v0-3-review",
				"title": "v0.3 审阅与路线图",
				"target_version": "v0.3.0",
				"acceptance": "路线图可用",
				"checkpoint": "review",
				"tasks": ["12-21-roadmap-view", "12-21-missing-task"]
			}
		]
	}`)
	mustWriteFile(t, filepath.Join(roadmapDir, "roadmap.md"), `# v0.x 演进路线

## 目标与范围

只读聚合工作区演进路线。

## v0-2-baseline

基线能力已完成上线。

## v0-3-review

重点打通路线图视图与任务看板联动。
`)

	scanSub := false
	reg := NewRegistry([]core.WorkspaceMount{{
		ID:      "demo-repo",
		Name:    "demo-repo",
		Path:    tmp,
		ScanSub: &scanSub,
	}})
	defer reg.Close()

	res, err := reg.SyncLocal()
	if err != nil {
		t.Fatalf("SyncLocal failed: %v", err)
	}
	if res.RoadmapsUpserted != 1 {
		t.Fatalf("expected RoadmapsUpserted=1, got %d", res.RoadmapsUpserted)
	}

	// 二次增量同步应零变更（命中文件指纹缓存）
	res2, err := reg.SyncLocal()
	if err != nil {
		t.Fatalf("second SyncLocal failed: %v", err)
	}
	if res2.RoadmapsUpserted != 0 || res2.TasksUpserted != 0 {
		t.Fatalf("expected zero upsert on second sync, got %+v", res2)
	}

	ov, err := reg.Overview("demo-repo", 90)
	if err != nil {
		t.Fatalf("Overview failed: %v", err)
	}
	if len(ov.Roadmaps) != 1 {
		t.Fatalf("expected 1 roadmap in overview, got %d", len(ov.Roadmaps))
	}
	rm := ov.Roadmaps[0]
	if rm.ID != "v0-workbench" || rm.Naming != "version" || rm.CheckpointPolicy != "milestone" {
		t.Fatalf("unexpected roadmap metadata: %+v", rm)
	}
	if rm.TotalTasks != 2 || rm.CompletedTasks != 1 || rm.ArchivedTasks != 1 {
		t.Fatalf("unexpected roadmap stats: total=%d completed=%d archived=%d", rm.TotalTasks, rm.CompletedTasks, rm.ArchivedTasks)
	}
	if rm.DocSummary == "" || rm.DocPath != "v0-workbench/roadmap.md" {
		t.Fatalf("expected roadmap doc metadata, got path=%q summary=%q", rm.DocPath, rm.DocSummary)
	}
	if len(rm.Milestones) != 2 {
		t.Fatalf("expected 2 milestones, got %d", len(rm.Milestones))
	}

	ms0 := rm.Milestones[0]
	if !ms0.IsBaseline || ms0.Status != "completed" || len(ms0.ResolvedTasks) != 1 || !ms0.ResolvedTasks[0].Archived {
		t.Fatalf("expected v0-2-baseline hydrated archived baseline, got %+v", ms0)
	}
	if ms0.DocSection != "基线能力已完成上线。" {
		t.Fatalf("unexpected v0-2-baseline doc section: %q", ms0.DocSection)
	}

	ms1 := rm.Milestones[1]
	if ms1.Status != "in_progress" || ms1.Checkpoint != "review" || len(ms1.ResolvedTasks) != 1 || len(ms1.MissingTasks) != 1 {
		t.Fatalf("unexpected v0-3-review milestone: %+v", ms1)
	}
	activeTask := ms1.ResolvedTasks[0]
	if activeTask.Roadmap != "v0-workbench" || activeTask.Milestone != "v0-3-review" || activeTask.Checkpoint != "review" {
		t.Fatalf("expected meta.fernflow mapped onto TaskNode, got %+v", activeTask)
	}
	if activeTask.ExternalID != "acme/askify#42" || activeTask.ExternalURL != "https://github.com/acme/askify/issues/42" {
		t.Fatalf("expected external_ref mapped onto TaskNode, got id=%q url=%q", activeTask.ExternalID, activeTask.ExternalURL)
	}

	// 验证 ListTasks 支持按 Milestone 过滤
	filtered, err := reg.ListTasks("demo-repo", TaskFilter{Milestones: []string{"v0-3-review"}})
	if err != nil {
		t.Fatalf("ListTasks by milestone failed: %v", err)
	}
	if filtered.Total != 1 || filtered.Tasks[0].DirName != "12-21-roadmap-view" {
		t.Fatalf("expected 1 task matching milestone v0-3-review, got total=%d", filtered.Total)
	}

	// 验证 ReadDocument 支持 kind=roadmap
	doc, err := reg.ReadDocument("demo-repo", "roadmap", "v0-workbench/roadmap.md")
	if err != nil {
		t.Fatalf("ReadDocument roadmap failed: %v", err)
	}
	if doc.Kind != "roadmap" || doc.Content == "" {
		t.Fatalf("unexpected roadmap doc response: %+v", doc)
	}
}

func TestExternalMilestoneAutoProjectionAndLegacyCompat(t *testing.T) {
	t.Parallel()
	reg := NewRegistry(nil)
	defer reg.Close()

	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	reg.SetNowForTest(func() time.Time { return now })

	// 两条外部 GitLab 同步规则含重叠工单，聚合后应按 external_id 自动去重且无重复计数
	_, err := reg.SyncExternal(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID:         "src-gl-1",
			Name:       "GitLab 我负责的",
			Kind:       FrameworkGitLab,
			SourceMode: "external",
			SourceHost: "gitlab.example.com",
		},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					DirName:     "issue-10",
					RelDir:      "issue-10",
					ID:          "10",
					Title:       "修复构建流水线",
					Status:      "in_progress",
					SourceKind:  "gitlab",
					ExternalID:  "team/app#10",
					ExternalURL: "https://gitlab.example.com/team/app/-/issues/10",
					Milestone:   "v2.1",
					UpdatedAt:   "2026-12-21T08:00:00Z",
				},
			},
			{
				Task: TaskNode{
					DirName:     "issue-11",
					RelDir:      "issue-11",
					ID:          "11",
					Title:       "发布说明整理",
					Status:      "completed",
					Archived:    true,
					SourceKind:  "gitlab",
					ExternalID:  "team/app#11",
					ExternalURL: "https://gitlab.example.com/team/app/-/issues/11",
					Milestone:   "v2.1",
					UpdatedAt:   "2026-12-20T08:00:00Z",
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("SyncExternal 1 failed: %v", err)
	}

	_, err = reg.SyncExternal(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID:         "src-gl-2",
			Name:       "GitLab 项目全量",
			Kind:       FrameworkGitLab,
			SourceMode: "external",
			SourceHost: "gitlab.example.com",
		},
		UpsertTasks: []SyncTaskRecord{
			{
				// 与 src-gl-1 重复的 team/app#10，更新时间戳更晚
				Task: TaskNode{
					DirName:     "issue-10",
					RelDir:      "issue-10",
					ID:          "10",
					Title:       "修复构建流水线（已更新）",
					Status:      "in_progress",
					SourceKind:  "gitlab",
					ExternalID:  "team/app#10",
					ExternalURL: "https://gitlab.example.com/team/app/-/issues/10",
					Milestone:   "v2.1",
					UpdatedAt:   "2026-12-21T09:00:00Z",
				},
			},
			{
				Task: TaskNode{
					DirName:    "issue-12",
					RelDir:     "issue-12",
					ID:         "12",
					Title:      "无里程碑杂项",
					Status:     "planning",
					SourceKind: "gitlab",
					ExternalID: "team/app#12",
					UpdatedAt:  "2026-12-21T09:30:00Z",
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("SyncExternal 2 failed: %v", err)
	}

	// 同时同步一个无 roadmaps/ 的旧版 .trellis 仓库，验证 100% 兼容不报错
	_, err = reg.SyncRemote(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID:          "legacy-trellis",
			Name:        "legacy-trellis",
			Kind:        FrameworkTrellis,
			DataDirName: ".trellis",
		},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					DirName: "12-10-old",
					RelDir:  "12-10-old",
					ID:      "12-10-old",
					Title:   "老 Trellis 任务",
					Status:  "planning",
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("SyncRemote legacy trellis failed: %v", err)
	}

	legacyRoadmaps, err := reg.Roadmaps("legacy-trellis")
	if err != nil {
		t.Fatalf("Roadmaps(legacy-trellis) failed: %v", err)
	}
	if len(legacyRoadmaps) != 0 {
		t.Fatalf("expected 0 roadmaps for legacy trellis, got %d", len(legacyRoadmaps))
	}

	extRoadmaps, err := reg.Roadmaps(ExternalWorkspacesID)
	if err != nil {
		t.Fatalf("Roadmaps(__external__) failed: %v", err)
	}
	if len(extRoadmaps) != 1 {
		t.Fatalf("expected 1 projected roadmap for team/app, got %d", len(extRoadmaps))
	}
	rm := extRoadmaps[0]
	if !rm.Projected || rm.SourceKind != "gitlab" || len(rm.Milestones) != 1 {
		t.Fatalf("unexpected projected roadmap: %+v", rm)
	}
	ms := rm.Milestones[0]
	if ms.ID != "v2.1" || ms.TotalTasks != 2 || ms.CompletedTasks != 1 || ms.InProgressTasks != 1 {
		t.Fatalf("expected deduped milestone v2.1 with 2 tasks (1 done, 1 in_progress), got %+v", ms)
	}
	if ms.ResolvedTasks[0].Title != "修复构建流水线（已更新）" {
		t.Fatalf("expected newest deduped copy kept, got %q", ms.ResolvedTasks[0].Title)
	}
}

func TestTrellisReuseRoadmapDiscoveryAndSync(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	trDir := filepath.Join(tmp, ".trellis")
	mustWriteFile(t, filepath.Join(trDir, "fernflow.json"), `{"trellis":"reuse"}`)

	// 1. 在 .trellis/tasks 与 .trellis/tasks/archive 下准备任务
	mustWriteFile(t, filepath.Join(trDir, "tasks", "archive", "2026-12", "12-20-done", "task.json"), `{
		"id": "done",
		"title": "已完成基线任务",
		"status": "completed",
		"priority": "P0",
		"meta": {
			"fernflow": {
				"roadmap": "v2-rewrite",
				"milestone": "v2-0"
			}
		}
	}`)
	mustWriteFile(t, filepath.Join(trDir, "tasks", "12-29-active", "task.json"), `{
		"id": "active",
		"title": "进行中任务",
		"status": "in_progress",
		"priority": "P1",
		"meta": {
			"fernflow": {
				"roadmap": "v2-rewrite",
				"milestone": "v2-1"
			}
		}
	}`)

	// 2. 在 .trellis/roadmaps/<slug>/ 下写入 roadmap.json 与 roadmap.md
	roadmapDir := filepath.Join(trDir, "roadmaps", "v2-rewrite")
	mustWriteFile(t, filepath.Join(roadmapDir, "roadmap.json"), `{
		"schema": 1,
		"id": "v2-rewrite",
		"title": "Trellis Reuse 路线图",
		"status": "active",
		"naming": "version",
		"milestones": [
			{
				"id": "v2-0",
				"title": "v2.0 基座",
				"status": "completed",
				"tasks": ["12-20-done"]
			},
			{
				"id": "v2-1",
				"title": "v2.1 桌面端",
				"status": "in_progress",
				"tasks": ["12-29-active"]
			}
		]
	}`)
	mustWriteFile(t, filepath.Join(roadmapDir, "roadmap.md"), "# Trellis Reuse 路线图\n\n## v2-1\n\n聚焦桌面端体验。\n")

	scanSub := false
	reg := NewRegistry([]core.WorkspaceMount{{
		ID:      "melo-demo",
		Name:    "melo-demo",
		Path:    tmp,
		ScanSub: &scanSub,
	}})
	defer reg.Close()

	res, err := reg.SyncLocal()
	if err != nil {
		t.Fatalf("SyncLocal failed: %v", err)
	}
	if res.RoadmapsUpserted != 1 {
		t.Fatalf("expected RoadmapsUpserted=1, got %d", res.RoadmapsUpserted)
	}

	ov, err := reg.Overview("melo-demo", 90)
	if err != nil {
		t.Fatalf("Overview failed: %v", err)
	}
	if !ov.Workspace.HasRoadmaps || ov.Workspace.RoadmapCount != 1 {
		t.Fatalf("expected trellis reuse workspace to have 1 roadmap, got has=%v count=%d", ov.Workspace.HasRoadmaps, ov.Workspace.RoadmapCount)
	}
	if len(ov.Roadmaps) != 1 {
		t.Fatalf("expected 1 roadmap, got %d", len(ov.Roadmaps))
	}
	rm := ov.Roadmaps[0]
	if rm.ID != "v2-rewrite" || rm.TotalTasks != 2 || rm.CompletedTasks != 1 || rm.ArchivedTasks != 1 {
		t.Fatalf("unexpected roadmap stats: %+v", rm)
	}
	if len(rm.Milestones) != 2 || rm.Milestones[1].DocSection != "聚焦桌面端体验。" {
		t.Fatalf("unexpected milestones: %+v", rm.Milestones)
	}

	doc, err := reg.ReadDocument("melo-demo", "roadmap", "v2-rewrite/roadmap.md")
	if err != nil {
		t.Fatalf("ReadDocument roadmap failed: %v", err)
	}
	if !strings.Contains(doc.Content, "聚焦桌面端体验") {
		t.Fatalf("unexpected roadmap doc content: %q", doc.Content)
	}
}
