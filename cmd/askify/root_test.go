package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCobraRootHelpVersionAndCompletion(t *testing.T) {
	t.Parallel()
	run := func(args ...string) (string, error) {
		var out, errBuf bytes.Buffer
		err := runCLI(args, cliIO{in: strings.NewReader(""), out: &out, err: &errBuf})
		return out.String(), err
	}

	// 1. 根帮助包含清晰分组与主要子命令
	helpOut, err := run("--help")
	if err != nil {
		t.Fatalf("--help failed: %v", err)
	}
	for _, want := range []string{"askify", "completion", "ask", "push", "notify", "workspace", "task", "serve", "--server", "--token"} {
		if !strings.Contains(helpOut, want) {
			t.Fatalf("expected --help to contain %q, got:\n%s", want, helpOut)
		}
	}

	// 2. version 子命令与 --version
	verOut, err := run("version")
	if err != nil || !strings.Contains(verOut, "askify ") {
		t.Fatalf("version command failed: out=%q err=%v", verOut, err)
	}
	verFlagOut, err := run("--version")
	if err != nil || !strings.Contains(verFlagOut, "askify ") {
		t.Fatalf("--version failed: out=%q err=%v", verFlagOut, err)
	}

	// 3. 自动补全脚本生成（bash / zsh）
	bashComp, err := run("completion", "bash")
	if err != nil || !strings.Contains(bashComp, "__start_askify") {
		t.Fatalf("completion bash failed: err=%v len=%d", err, len(bashComp))
	}
	zshComp, err := run("completion", "zsh")
	if err != nil || !strings.Contains(zshComp, "#compdef askify") {
		t.Fatalf("completion zsh failed: err=%v len=%d", err, len(zshComp))
	}

	// 4. 嵌套子命令树帮助输出（task / share / workspace）
	taskHelp, err := run("task", "--help")
	if err != nil {
		t.Fatalf("task --help failed: %v", err)
	}
	for _, sub := range []string{"create", "list", "get", "update", "archive", "delete", "doc"} {
		if !strings.Contains(taskHelp, sub) {
			t.Fatalf("expected task --help to list %q, got:\n%s", sub, taskHelp)
		}
	}

	// 5. 未知子命令返回明确错误
	if _, err := run("definitely-not-a-command"); err == nil {
		t.Fatal("expected error for unknown subcommand")
	}
}
