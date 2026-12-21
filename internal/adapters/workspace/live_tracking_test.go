package workspace

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/mudssky/agent-bench/internal/core"
)

func TestNormalizeGitRemoteURLAndSanitizeRepoKey(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"https://github.com/Org/Repo.git", "github.com/org/repo"},
		{"https://oauth2:ghp_SuperSecretToken123@github.com/Org/Repo.git", "github.com/org/repo"},
		{"http://user:pass@git.example.com:8080/Team/Project/", "git.example.com/team/project"},
		{"git@github.com:Org/Repo.git", "github.com/org/repo"},
		{"ssh://git@git.example.com:2222/Team/Project.git", "git.example.com/team/project"},
		{"git://git.example.com/Team/Project.git?foo=bar#main", "git.example.com/team/project"},
		{"file:///tmp/local-repo", ""},
		{"/home/dev/repo", ""},
		{"./relative/repo", ""},
		{"C:\\work\\repo", ""},
		{"", ""},
	}
	for _, tc := range cases {
		got := NormalizeGitRemoteURL(tc.raw)
		if got != tc.want {
			t.Errorf("NormalizeGitRemoteURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
		if strings.Contains(got, "Secret") || strings.Contains(got, "pass") || strings.Contains(got, "@") {
			t.Errorf("NormalizeGitRemoteURL(%q) leaked credentials: %q", tc.raw, got)
		}
	}

	if got := SanitizeRepoKey("GitHub.com/Org/Repo.git"); got != "github.com/org/repo" {
		t.Fatalf("SanitizeRepoKey normal form = %q", got)
	}
	if got := SanitizeRepoKey("https://token:secret@github.com/Org/Repo.git"); got != "github.com/org/repo" {
		t.Fatalf("SanitizeRepoKey url form = %q", got)
	}
	if got := SanitizeRepoKey("user@github.com/org/repo"); got != "" {
		t.Fatalf("SanitizeRepoKey should reject @ in bare key, got %q", got)
	}
}

func TestDetectGitRepoKeyNormalSubmoduleAndWorktree(t *testing.T) {
	tmp := t.TempDir()

	// 1. 标准 .git/config
	repoA := filepath.Join(tmp, "repo-a")
	if err := os.MkdirAll(filepath.Join(repoA, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgA := "[core]\n\trepositoryformatversion = 0\n[remote \"origin\"]\n\turl = https://user:secret_tok@git.example.com/acme/repo-a.git\n"
	if err := os.WriteFile(filepath.Join(repoA, ".git", "config"), []byte(cfgA), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := DetectGitRepoKey(repoA); got != "git.example.com/acme/repo-a" {
		t.Fatalf("repoA repoKey = %q, want git.example.com/acme/repo-a", got)
	}

	// 2. 子目录无独立 .git 时不向上越界到父仓
	subNoGit := filepath.Join(repoA, "apps", "plain-sub")
	if err := os.MkdirAll(subNoGit, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := DetectGitRepoKey(subNoGit); got != "" {
		t.Fatalf("expected empty repoKey for non-git subdir, got %q", got)
	}

	// 3. Submodule .git 文件指针
	subMod := filepath.Join(repoA, "modules", "sub-mod")
	subGitDir := filepath.Join(repoA, ".git", "modules", "sub-mod")
	if err := os.MkdirAll(subMod, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subGitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subMod, ".git"), []byte("gitdir: ../../.git/modules/sub-mod\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subGitDir, "config"), []byte("[remote \"origin\"]\n\turl = git@github.com:Acme/SubMod.git\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := DetectGitRepoKey(subMod); got != "github.com/acme/submod" {
		t.Fatalf("submodule repoKey = %q, want github.com/acme/submod", got)
	}

	// 4. Worktree .git 文件 + commondir
	wtDir := filepath.Join(tmp, "repo-a-wt")
	wtGitDir := filepath.Join(repoA, ".git", "worktrees", "repo-a-wt")
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wtGitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, ".git"), []byte("gitdir: "+wtGitDir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtGitDir, "commondir"), []byte("../..\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := DetectGitRepoKey(wtDir); got != "git.example.com/acme/repo-a" {
		t.Fatalf("worktree repoKey = %q, want git.example.com/acme/repo-a", got)
	}
}

func TestStoreSchemaMigrationLegacyDB(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy-workspaces.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	legacySQL := `
		CREATE TABLE ws_workspaces (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			rel_path TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL,
			data_dir_name TEXT NOT NULL,
			source_host TEXT NOT NULL DEFAULT '',
			source_mode TEXT NOT NULL DEFAULT 'local',
			last_synced_at TEXT NOT NULL DEFAULT ''
		);
		CREATE TABLE ws_tasks (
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
		);
	`
	if _, err := rawDB.Exec(legacySQL); err != nil {
		t.Fatal(err)
	}
	_ = rawDB.Close()

	st, err := NewStore(dbPath)
	if err != nil {
		t.Fatalf("NewStore migration failed: %v", err)
	}
	defer st.Close()

	res, err := st.ApplySync(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID:          "demo",
			Name:        "demo",
			RepoKey:     "github.com/acme/demo",
			Kind:        FrameworkFernFlow,
			DataDirName: ".fernflow",
			SourceHost:  "host-a",
			SourceMode:  "remote",
		},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					DirName: "12-20-t1",
					RelDir:  "12-20-t1",
					ID:      "12-20-t1",
					Name:    "12-20-t1",
					Title:   "Migrated task",
					Status:  "in_progress",
				},
				ContentHash: "h1",
				MtimeNs:     1000,
			},
		},
	}, time.Now())
	if err != nil || res.TasksUpserted != 1 {
		t.Fatalf("ApplySync after migration failed: res=%+v err=%v", res, err)
	}
	list, err := st.ListWorkspaces()
	if err != nil || len(list) != 1 || list[0].RepoKey != "github.com/acme/demo" {
		t.Fatalf("expected migrated repo_key, got %+v err=%v", list, err)
	}
}

func TestStrategyAMultiHostMergeByRepoKey(t *testing.T) {
	st, err := NewStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	t1 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(2 * time.Minute)

	// 主机 A 本地目录名 dev-workspace 首次推送
	_, err = st.ApplySync(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID:          "dev-workspace",
			Name:        "dev-workspace",
			RelPath:     ".",
			RepoKey:     "https://token:secret@git.example.com/me/dev-workspace.git",
			Kind:        FrameworkFernFlow,
			DataDirName: ".fernflow",
			SourceHost:  "workstation-a",
			SourceMode:  "remote",
		},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					DirName: "12-20-a",
					RelDir:  "12-20-a",
					ID:      "12-20-a",
					Name:    "12-20-a",
					Title:   "Task A",
					Status:  "in_progress",
				},
				ContentHash: "ha1",
				MtimeNs:     1000,
			},
		},
		UpsertFileStates: []FileStateEntry{
			{FileKind: "task_json", RelPath: "12-20-a", ContentHash: "ha1", MtimeNs: 1000},
		},
	}, t1)
	if err != nil {
		t.Fatal(err)
	}

	// 主机 B 检出目录名不同（my-checkout），查询哈希时应按 repo_key 解析到规范 ID "dev-workspace"
	h, err := st.GetHashesWithRepoKey("my-checkout", "git@git.example.com:me/dev-workspace.git", false)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Exists || h.WorkspaceID != "dev-workspace" || h.Hashes["task_json:12-20-a"] != "ha1" {
		t.Fatalf("expected repo_key hash merge to dev-workspace, got %+v", h)
	}

	// 主机 B 直接以本地目录名 my-checkout 推送新任务，服务端也应自动合并进 dev-workspace
	res, err := st.ApplySync(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID:          "my-checkout",
			Name:        "my-checkout",
			RelPath:     ".",
			RepoKey:     "git.example.com/me/dev-workspace",
			Kind:        FrameworkFernFlow,
			DataDirName: ".fernflow",
			SourceHost:  "laptop-b",
			SourceMode:  "remote",
		},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					DirName: "12-20-b",
					RelDir:  "12-20-b",
					ID:      "12-20-b",
					Name:    "12-20-b",
					Title:   "Task B",
					Status:  "planning",
				},
				ContentHash: "hb1",
				MtimeNs:     2000,
			},
		},
	}, t2)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.ChangedWorkspaceIDs) != 1 || res.ChangedWorkspaceIDs[0] != "dev-workspace" {
		t.Fatalf("expected merged changed workspace id dev-workspace, got %+v", res.ChangedWorkspaceIDs)
	}

	list, err := st.ListWorkspaces()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 merged workspace, got %d: %+v", len(list), list)
	}
	ws := list[0]
	if ws.ID != "dev-workspace" || ws.Name != "dev-workspace" {
		t.Fatalf("expected canonical workspace identity preserved, got id=%q name=%q", ws.ID, ws.Name)
	}
	if ws.SourceHost != "laptop-b" || ws.LastSyncedAt != t2.Format(time.RFC3339) || ws.ActiveTasks != 2 {
		t.Fatalf("unexpected merged workspace state: %+v", ws)
	}
}

func TestStrategyACrossHostAntiStaleAndArchiveGuard(t *testing.T) {
	st, err := NewStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	baseMeta := func(host string) SyncWorkspaceMeta {
		return SyncWorkspaceMeta{
			ID:          "dev-ws",
			Name:        "dev-ws",
			RepoKey:     "git.example.com/me/dev-ws",
			Kind:        FrameworkFernFlow,
			DataDirName: ".fernflow",
			SourceHost:  host,
			SourceMode:  "remote",
		}
	}

	// 1. 主机 A 将 alpha 标为 completed (mtime=2000) 并新建 beta (mtime=2000)
	_, err = st.ApplySync(SyncPayload{
		Workspace: baseMeta("host-a"),
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					DirName: "12-20-alpha", RelDir: "12-20-alpha",
					ID: "12-20-alpha", Name: "12-20-alpha", Title: "Alpha Done", Status: "completed",
					Docs: []string{"12-20-alpha/prd.md"},
				},
				ContentHash: "alpha-done", MtimeNs: 2000,
			},
			{
				Task: TaskNode{
					DirName: "12-20-beta", RelDir: "12-20-beta",
					ID: "12-20-beta", Name: "12-20-beta", Title: "Beta New", Status: "in_progress",
					Docs: []string{"12-20-beta/prd.md"},
				},
				ContentHash: "beta-new", MtimeNs: 2000,
			},
		},
		UpsertDocs: []SyncedDoc{
			{Kind: "task", RelPath: "12-20-beta/prd.md", TaskRelDir: "12-20-beta", Title: "Beta PRD", Content: "# Beta", ContentHash: "bdoc"},
		},
		UpsertFileStates: []FileStateEntry{
			{FileKind: "task_json", RelPath: "12-20-alpha", ContentHash: "alpha-done", MtimeNs: 2000},
			{FileKind: "task_json", RelPath: "12-20-beta", ContentHash: "beta-new", MtimeNs: 2000},
			{FileKind: "task_doc", RelPath: "12-20-beta/prd.md", ContentHash: "bdoc", MtimeNs: 2000},
		},
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	// 2. 未拉代码的旧主机 B 推送：试图把 alpha 回退到 in_progress (mtime=1000)，并删除它本地没有的 beta
	staleRes, err := st.ApplySync(SyncPayload{
		Workspace: baseMeta("host-b"),
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					DirName: "12-20-alpha", RelDir: "12-20-alpha",
					ID: "12-20-alpha", Name: "12-20-alpha", Title: "Alpha Old", Status: "in_progress",
				},
				ContentHash: "alpha-old", MtimeNs: 1000,
			},
		},
		DeletedTaskDirs: []string{"12-20-beta"},
		DeletedTaskDocs: []string{"12-20-beta/prd.md"},
		UpsertFileStates: []FileStateEntry{
			{FileKind: "task_json", RelPath: "12-20-alpha", ContentHash: "alpha-old", MtimeNs: 1000},
		},
	}, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if staleRes.TasksUpserted != 0 || staleRes.TasksDeleted != 0 || staleRes.DocsDeleted != 0 || staleRes.HasChanges() {
		t.Fatalf("expected stale cross-host sync to be blocked completely, got %+v", staleRes)
	}

	ov, err := st.Overview("dev-ws", 90, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Tasks) != 2 {
		t.Fatalf("expected both alpha and beta preserved, got %d", len(ov.Tasks))
	}
	for _, tk := range ov.Tasks {
		if tk.DirName == "12-20-alpha" && tk.Status != "completed" {
			t.Fatalf("alpha should stay completed, got %q", tk.Status)
		}
	}
	if _, err := st.ReadDocument("dev-ws", "task", "12-20-beta/prd.md"); err != nil {
		t.Fatalf("beta doc should not be deleted by stale host: %v", err)
	}

	// 3. 主机 A 将 alpha 归档到 archive/2026-12/12-20-alpha (mtime=3000)
	archRes, err := st.ApplySync(SyncPayload{
		Workspace:       baseMeta("host-a"),
		DeletedTaskDirs: []string{"12-20-alpha"},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					DirName: "12-20-alpha", RelDir: "archive/2026-12/12-20-alpha",
					Archived: true, ArchiveMonth: "2026-12",
					ID: "12-20-alpha", Name: "12-20-alpha", Title: "Alpha Archived", Status: "completed",
				},
				ContentHash: "alpha-arch", MtimeNs: 3000,
			},
		},
	}, now.Add(2*time.Minute))
	if err != nil || archRes.TasksUpserted != 1 {
		t.Fatalf("archive by host-a failed: res=%+v err=%v", archRes, err)
	}

	// 4. 旧主机 B 仍未拉代码：试图删除 archive/2026-12/12-20-alpha 并复活活跃 12-20-alpha (mtime=1000)
	reviveRes, err := st.ApplySync(SyncPayload{
		Workspace:       baseMeta("host-b"),
		DeletedTaskDirs: []string{"archive/2026-12/12-20-alpha"},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					DirName: "12-20-alpha", RelDir: "12-20-alpha",
					Archived: false,
					ID:       "12-20-alpha", Name: "12-20-alpha", Title: "Alpha Zombie", Status: "in_progress",
				},
				ContentHash: "alpha-zombie", MtimeNs: 1000,
			},
		},
	}, now.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if reviveRes.TasksUpserted != 0 || reviveRes.TasksDeleted != 0 {
		t.Fatalf("expected zombie revival and archive deletion blocked, got %+v", reviveRes)
	}

	activeOnly := false
	archivedOnly := true
	activeList, err := st.ListTasks("dev-ws", TaskFilter{Archived: &activeOnly})
	if err != nil || activeList.Total != 1 || activeList.Tasks[0].DirName != "12-20-beta" {
		t.Fatalf("expected only beta active, got %+v err=%v", activeList, err)
	}
	archList, err := st.ListTasks("dev-ws", TaskFilter{Archived: &archivedOnly})
	if err != nil || archList.Total != 1 || archList.Tasks[0].DirName != "12-20-alpha" {
		t.Fatalf("expected alpha preserved in archive, got %+v err=%v", archList, err)
	}
}

func TestStrategyASameHostOperationsTrusted(t *testing.T) {
	st, err := NewStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Now().UTC()
	meta := SyncWorkspaceMeta{
		ID:          "same-ws",
		Name:        "same-ws",
		Kind:        FrameworkFernFlow,
		DataDirName: ".fernflow",
		SourceHost:  "host-a",
		SourceMode:  "remote",
	}

	// 创建活跃任务 + 草稿任务
	_, err = st.ApplySync(SyncPayload{
		Workspace: meta,
		UpsertTasks: []SyncTaskRecord{
			{
				Task:        TaskNode{DirName: "12-20-x", RelDir: "12-20-x", ID: "12-20-x", Name: "12-20-x", Title: "X", Status: "in_progress"},
				ContentHash: "x1", MtimeNs: 5000,
			},
			{
				Task:        TaskNode{DirName: "12-20-draft", RelDir: "12-20-draft", ID: "12-20-draft", Name: "12-20-draft", Title: "Draft", Status: "planning"},
				ContentHash: "d1", MtimeNs: 5000,
			},
		},
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 同机归档 X + 删除 draft
	_, err = st.ApplySync(SyncPayload{
		Workspace:       meta,
		DeletedTaskDirs: []string{"12-20-x", "12-20-draft"},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					DirName: "12-20-x", RelDir: "archive/2026-12/12-20-x",
					Archived: true, ArchiveMonth: "2026-12",
					ID: "12-20-x", Name: "12-20-x", Title: "X", Status: "completed",
				},
				ContentHash: "x2", MtimeNs: 6000,
			},
		},
	}, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}

	// 2. 同机执行 task restore（从归档恢复为活跃，即使 mtime 更旧也完全信任本机）
	_, err = st.ApplySync(SyncPayload{
		Workspace:       meta,
		DeletedTaskDirs: []string{"archive/2026-12/12-20-x"},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					DirName: "12-20-x", RelDir: "12-20-x",
					Archived: false,
					ID:       "12-20-x", Name: "12-20-x", Title: "X Restored", Status: "in_progress",
				},
				ContentHash: "x3", MtimeNs: 4000,
			},
		},
	}, now.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}

	activeOnly := false
	archivedOnly := true
	act, err := st.ListTasks("same-ws", TaskFilter{Archived: &activeOnly})
	if err != nil || act.Total != 1 || act.Tasks[0].DirName != "12-20-x" || act.Tasks[0].Status != "in_progress" {
		t.Fatalf("expected X restored as active and draft deleted, got %+v err=%v", act, err)
	}
	arch, err := st.ListTasks("same-ws", TaskFilter{Archived: &archivedOnly})
	if err != nil || arch.Total != 0 {
		t.Fatalf("expected 0 archived after restore, got %+v err=%v", arch, err)
	}
}

func TestRegistryOnChangedOnlyFiresWhenMutated(t *testing.T) {
	wsRoot := t.TempDir()
	taskDir := filepath.Join(wsRoot, ".fernflow", "tasks", "12-20-live")
	if err := os.MkdirAll(taskDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(taskDir, "task.json"), []byte(`{"id":"12-20-live","name":"12-20-live","title":"Live","status":"in_progress"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	reg := NewRegistry([]core.WorkspaceMount{{Name: "live-ws", Path: wsRoot}})
	defer reg.Close()

	var fires atomic.Int32
	reg.SetOnChanged(func(res SyncResult, sourceMode, sourceHost string) {
		fires.Add(1)
	})

	// 首次 SyncLocal 产生变更 -> 触发 1 次
	res1, err := reg.SyncLocal()
	if err != nil || !res1.HasChanges() {
		t.Fatalf("first SyncLocal should have changes: res=%+v err=%v", res1, err)
	}
	if fires.Load() != 1 {
		t.Fatalf("expected 1 callback after initial SyncLocal, got %d", fires.Load())
	}

	// 无变更的第二次 SyncLocal -> 不应触发
	res2, err := reg.SyncLocal()
	if err != nil || res2.HasChanges() {
		t.Fatalf("second SyncLocal should have no changes: res=%+v err=%v", res2, err)
	}
	if fires.Load() != 1 {
		t.Fatalf("expected callback still 1 after no-op SyncLocal, got %d", fires.Load())
	}

	// 模拟修改任务状态为 completed -> 触发第 2 次
	time.Sleep(15 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(taskDir, "task.json"), []byte(`{"id":"12-20-live","name":"12-20-live","title":"Live","status":"completed"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res3, err := reg.SyncLocal()
	if err != nil || res3.TasksUpserted != 1 {
		t.Fatalf("third SyncLocal should upsert 1 task: res=%+v err=%v", res3, err)
	}
	if fires.Load() != 2 {
		t.Fatalf("expected 2 callbacks after status update, got %d", fires.Load())
	}

	// 验证 FindNearestWorkspaceRoot 从深层子目录向上定位到 wsRoot
	deepDir := filepath.Join(wsRoot, "a", "b", "c")
	if err := os.MkdirAll(deepDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if found := FindNearestWorkspaceRoot(deepDir); found != wsRoot {
		t.Fatalf("FindNearestWorkspaceRoot(%q) = %q, want %q", deepDir, found, wsRoot)
	}
}
