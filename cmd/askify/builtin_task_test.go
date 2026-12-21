package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
	"github.com/mudssky/agent-bench/internal/server"
)

func TestCLIBuiltinTaskWorkflow(t *testing.T) {
	dir := t.TempDir()
	st, err := core.NewStore(core.StoreOptions{DataDir: dir})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	reg, err := workspace.NewRegistryWithDB(filepath.Join(dir, "workspaces.db"), nil)
	if err != nil {
		t.Fatalf("NewRegistryWithDB: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close() })

	srv := server.New(server.Options{Store: st, Workspaces: reg})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	runCmd := func(args ...string) string {
		t.Helper()
		var outBuf, errBuf bytes.Buffer
		full := append(append([]string(nil), args...), "--server", ts.URL)
		if err := runCLI(full, cliIO{in: strings.NewReader(""), out: &outBuf, err: &errBuf}); err != nil {
			t.Fatalf("runCLI(%v) failed: %v\nstderr=%s", args, err, errBuf.String())
		}
		return outBuf.String()
	}

	// 1. workspace create & list
	runCmd("workspace", "create", "cli-demo", "--name", "CLI Demo", "--desc", "测试工作区")
	wsOut := runCmd("workspace", "list", "--kind", "builtin")
	if !strings.Contains(wsOut, "cli-demo") {
		t.Fatalf("expected cli-demo in workspace list, got: %s", wsOut)
	}

	// 2. roadmap & milestone create
	runCmd("roadmap", "create", "--ws", "cli-demo", "--id", "v1", "--title", "V1", "--checkpoint-policy", "milestone")
	runCmd("milestone", "create", "--ws", "cli-demo", "--roadmap", "v1", "--id", "m1", "--title", "M1", "--checkpoint", "required")

	// 3. task create with local doc file
	prdPath := filepath.Join(dir, "prd.md")
	if err := os.WriteFile(prdPath, []byte("# PRD Content\n"), 0o600); err != nil {
		t.Fatalf("write prd.md: %v", err)
	}
	taskJSON := runCmd("task", "create", "--ws", "cli-demo", "--title", "CLI 测试任务", "--roadmap", "v1", "--milestone", "m1", "--doc-file", "prd.md:"+prdPath, "--json")
	var created workspace.BuiltinTaskDetail
	if err := json.Unmarshal([]byte(taskJSON), &created); err != nil {
		t.Fatalf("unmarshal task create: %v (raw=%s)", err, taskJSON)
	}
	if created.Task == nil || !strings.HasPrefix(created.Task.ID, "tsk-") || len(created.Docs) != 1 {
		t.Fatalf("unexpected created task: %+v", created)
	}

	// 4. task doc set / get / list / rm
	runCmd("task", "doc", "set", created.Task.ID, "design.md", "--title", "设计稿", "--content", "# Design")
	docOut := runCmd("task", "doc", "get", created.Task.ID, "design.md")
	if strings.TrimSpace(docOut) != "# Design" {
		t.Fatalf("unexpected doc get output: %q", docOut)
	}
	listDocs := runCmd("task", "doc", "list", created.Task.ID)
	if !strings.Contains(listDocs, "design.md") || !strings.Contains(listDocs, "prd.md") {
		t.Fatalf("unexpected doc list: %s", listDocs)
	}
	runCmd("task", "doc", "rm", created.Task.ID, "design.md")

	// 5. task update & archive & list
	runCmd("task", "update", created.Task.ID, "--status", "completed")
	runCmd("task", "archive", created.Task.ID)
	archivedList := runCmd("task", "list", "--ws", "cli-demo", "--scope", "archive")
	if !strings.Contains(archivedList, created.Task.ID) {
		t.Fatalf("expected archived task in list, got: %s", archivedList)
	}

	// 6. guide task
	var guideOut bytes.Buffer
	if err := runCLI([]string{"guide", "task"}, cliIO{in: strings.NewReader(""), out: &guideOut, err: &bytes.Buffer{}}); err != nil {
		t.Fatalf("guide task failed: %v", err)
	}
	if !strings.Contains(guideOut.String(), "abench task create") {
		t.Fatalf("unexpected guide task output: %s", guideOut.String())
	}
}
