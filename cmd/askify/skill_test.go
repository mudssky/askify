package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLISkillLifecycleJSONAndText(t *testing.T) {
	t.Parallel()
	targetDir := filepath.Join(t.TempDir(), "custom-skills")
	run := func(args ...string) (string, error) {
		var out, errBuf bytes.Buffer
		err := runCLI(args, cliIO{in: strings.NewReader(""), out: &out, err: &errBuf})
		return out.String(), err
	}

	// 1. skill --help 列出四个子命令
	helpOut, err := run("skill", "--help")
	if err != nil {
		t.Fatalf("skill --help failed: %v", err)
	}
	for _, sub := range []string{"list", "install", "update", "uninstall"} {
		if !strings.Contains(helpOut, sub) {
			t.Fatalf("expected skill --help to contain %q, got:\n%s", sub, helpOut)
		}
	}

	// 2. 默认 install 只安装 core（askify）
	installOut, err := run("skill", "install", "--dir", targetDir, "--json")
	if err != nil {
		t.Fatalf("skill install failed: %v", err)
	}
	var installResp struct {
		BaseDir string `json:"base_dir"`
		Results []struct {
			Name   string `json:"name"`
			Action string `json:"action"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(installOut), &installResp); err != nil {
		t.Fatalf("decode install json: %v\nraw=%s", err, installOut)
	}
	if len(installResp.Results) != 1 || installResp.Results[0].Name != "askify" || installResp.Results[0].Action != "installed" {
		t.Fatalf("unexpected default install response: %+v", installResp)
	}

	// 3. list --json 展示 askify=installed, askify-explainer=not_installed
	listOut, err := run("skill", "list", "--dir", targetDir, "--json")
	if err != nil {
		t.Fatalf("skill list failed: %v", err)
	}
	var listResp struct {
		Skills []struct {
			Name  string `json:"name"`
			State string `json:"state"`
		} `json:"skills"`
	}
	if err := json.Unmarshal([]byte(listOut), &listResp); err != nil {
		t.Fatalf("decode list json: %v", err)
	}
	states := make(map[string]string, len(listResp.Skills))
	for _, s := range listResp.Skills {
		states[s.Name] = s.State
	}
	if states["askify"] != "installed" || states["askify-explainer"] != "not_installed" {
		t.Fatalf("unexpected skill states: %+v", states)
	}

	// 4. 按名安装 askify-explainer（验证标志位于位置参数之后也能正确解析），随后卸载并校验目录删除
	if _, err := run("skill", "install", "askify-explainer", "--dir", targetDir); err != nil {
		t.Fatalf("install askify-explainer failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(targetDir, "askify-explainer", "scripts", "build_explainer.py")); err != nil {
		t.Fatalf("expected build_explainer.py installed: %v", err)
	}
	if _, err := run("skill", "uninstall", "askify-explainer", "--dir", targetDir); err != nil {
		t.Fatalf("uninstall askify-explainer failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(targetDir, "askify-explainer")); !os.IsNotExist(err) {
		t.Fatalf("expected askify-explainer dir removed, err=%v", err)
	}
}
