package skills

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestEmbeddedCatalogAndDevFiltering(t *testing.T) {
	catalog, err := LoadCatalog(DefaultFS())
	if err != nil {
		t.Fatalf("LoadCatalog(DefaultFS): %v", err)
	}
	if len(catalog) < 2 {
		t.Fatalf("expected at least 2 bundled skills, got %d", len(catalog))
	}

	byName := make(map[string]Entry, len(catalog))
	for _, entry := range catalog {
		byName[entry.Name] = entry
		bundle, err := LoadBundle(DefaultFS(), entry)
		if err != nil {
			t.Fatalf("LoadBundle(%q): %v", entry.Name, err)
		}
		if _, ok := bundle.Files["SKILL.md"]; !ok {
			t.Fatalf("bundle %q missing SKILL.md", entry.Name)
		}
		for rel := range bundle.Files {
			if isSkippedSkillPath(rel) {
				t.Fatalf("dev-only path %q leaked into bundle %q", rel, entry.Name)
			}
		}
	}

	if !byName["askify"].Default || byName["askify"].Tier != TierCore {
		t.Fatalf("expected askify to be default core skill, got %+v", byName["askify"])
	}
	if byName["askify-explainer"].Default || byName["askify-explainer"].Tier != TierOptional {
		t.Fatalf("expected askify-explainer to be optional non-default skill, got %+v", byName["askify-explainer"])
	}

	// 验证所有嵌入顶层目录均已登记到 catalog.json，防止新增 Skill 漏登记。
	dirEntries, err := fs.ReadDir(DefaultFS(), ".")
	if err != nil {
		t.Fatalf("ReadDir(DefaultFS): %v", err)
	}
	for _, de := range dirEntries {
		if !de.IsDir() {
			continue
		}
		if _, ok := byName[de.Name()]; !ok {
			t.Fatalf("embedded skill dir %q is not registered in catalog.json", de.Name())
		}
	}
}

func TestManagerInstallListUpdateUninstallLifecycle(t *testing.T) {
	home := t.TempDir()
	// 预先创建 ~/.claude 目录以验证宿主相对软链自动维护
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}

	mgr, err := NewManager(Options{
		Scope:     ScopeGlobal,
		HomeDir:   home,
		Version:   "0.5.0-test",
		LinkHosts: true,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// 1. 默认无参 install 只安装 core/default skill（askify），不强塞 optional skill
	res, err := mgr.Install(nil, false)
	if err != nil {
		t.Fatalf("Install default: %v", err)
	}
	if len(res) != 1 || res[0].Name != "askify" || res[0].Action != actionInstalled {
		t.Fatalf("unexpected default install result: %+v", res)
	}
	claudeLink := filepath.Join(home, ".claude", "skills", "askify")
	if !symlinkPointsTo(claudeLink, filepath.Join(home, ".agents", "skills", "askify")) {
		t.Fatalf("expected relative symlink at %s", claudeLink)
	}

	// 2. 再次安装应保持幂等（unchanged）
	resAgain, err := mgr.Install([]string{"askify"}, false)
	if err != nil {
		t.Fatalf("Install idempotent: %v", err)
	}
	if len(resAgain) != 1 || resAgain[0].Action != actionUnchanged {
		t.Fatalf("expected unchanged on repeat install, got %+v", resAgain)
	}

	// 3. 按名称显式安装第 2 个 optional skill（askify-explainer），确认开发态 tests/ 未被写入
	resExp, err := mgr.Install([]string{"askify-explainer"}, false)
	if err != nil {
		t.Fatalf("Install askify-explainer: %v", err)
	}
	if len(resExp) != 1 || resExp[0].Action != actionInstalled {
		t.Fatalf("unexpected explainer install result: %+v", resExp)
	}
	expDir := filepath.Join(home, ".agents", "skills", "askify-explainer")
	if _, err := os.Stat(filepath.Join(expDir, "scripts", "build_explainer.py")); err != nil {
		t.Fatalf("expected build_explainer.py installed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(expDir, "tests")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dev tests/ dir must not be installed, stat err=%v", err)
	}

	// 4. 校验 List 状态均为 installed 且包含宿主软链
	statuses, err := mgr.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, st := range statuses {
		if st.State != StateInstalled {
			t.Fatalf("expected %s state=installed, got %s", st.Name, st.State)
		}
		if len(st.Links) != 1 {
			t.Fatalf("expected 1 host link for %s, got %v", st.Name, st.Links)
		}
	}

	// 5. 卸载可选 skill：移除实体与软链，但不影响 core skill
	unRes, err := mgr.Uninstall([]string{"askify-explainer"})
	if err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(unRes) != 1 || unRes[0].Action != actionUninstalled {
		t.Fatalf("unexpected uninstall result: %+v", unRes)
	}
	if _, err := os.Stat(expDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected %s removed, err=%v", expDir, err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".claude", "skills", "askify-explainer")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected claude symlink removed, err=%v", err)
	}

	// 6. 未知 Skill 返回明确 ErrSkillNotFound
	if _, err := mgr.Install([]string{"nonexistent-skill"}, false); !errors.Is(err, ErrSkillNotFound) {
		t.Fatalf("expected ErrSkillNotFound, got %v", err)
	}
}

func TestManagerUpdateGuardOutdatedAndForce(t *testing.T) {
	home := t.TempDir()
	v1FS := fstest.MapFS{
		"catalog.json": &fstest.MapFile{Data: []byte(`{
			"schema": 1,
			"skills": [
				{"name": "core-one", "tier": "core", "default": true, "summary": "core"},
				{"name": "opt-two", "tier": "optional", "default": false, "summary": "opt"}
			]
		}`)},
		"core-one/SKILL.md":       &fstest.MapFile{Data: []byte("v1 skill")},
		"core-one/assets/old.txt": &fstest.MapFile{Data: []byte("stale")},
		"opt-two/SKILL.md":        &fstest.MapFile{Data: []byte("opt v1")},
	}
	v2FS := fstest.MapFS{
		"catalog.json":            v1FS["catalog.json"],
		"core-one/SKILL.md":       &fstest.MapFile{Data: []byte("v2 skill")},
		"core-one/assets/new.txt": &fstest.MapFile{Data: []byte("fresh")},
		"opt-two/SKILL.md":        &fstest.MapFile{Data: []byte("opt v2")},
	}

	m1, err := NewManager(Options{FS: v1FS, Scope: ScopeGlobal, HomeDir: home, Version: "0.5.0"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m1.Install(nil, false); err != nil {
		t.Fatalf("v1 install: %v", err)
	}

	// 升级到 v2：List 识别 core-one 为 outdated，opt-two 仍为 not_installed
	m2, err := NewManager(Options{FS: v2FS, Scope: ScopeGlobal, HomeDir: home, Version: "0.6.0"})
	if err != nil {
		t.Fatal(err)
	}
	listV2, err := m2.List()
	if err != nil {
		t.Fatal(err)
	}
	if listV2[0].State != StateOutdated || listV2[1].State != StateNotInstalled {
		t.Fatalf("unexpected v2 states: %+v", listV2)
	}

	// 无参 Update 只升级已安装的 core-one，不自动安装 opt-two，且自动清理旧版删除文件 old.txt
	upd, err := m2.Update(nil)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(upd) != 1 || upd[0].Name != "core-one" || upd[0].Action != actionUpdated {
		t.Fatalf("unexpected update result: %+v", upd)
	}
	coreDir := filepath.Join(home, ".agents", "skills", "core-one")
	if _, err := os.Stat(filepath.Join(coreDir, "assets", "old.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected removed file old.txt cleaned up, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(coreDir, "assets", "new.txt")); err != nil {
		t.Fatalf("expected new.txt written: %v", err)
	}

	// 用户本地篡改文件后，非 force 必须拒绝覆盖，force 才允许覆盖
	if err := os.WriteFile(filepath.Join(coreDir, "SKILL.md"), []byte("user edit"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m2.Install([]string{"core-one"}, false); err == nil {
		t.Fatal("expected modified skill to refuse overwrite without --force")
	}

	m2Force, err := NewManager(Options{FS: v2FS, Scope: ScopeGlobal, HomeDir: home, Version: "0.6.0", Force: true})
	if err != nil {
		t.Fatal(err)
	}
	forcedRes, err := m2Force.Install([]string{"core-one"}, false)
	if err != nil {
		t.Fatalf("forced install failed: %v", err)
	}
	if len(forcedRes) != 1 || forcedRes[0].Action != actionUpdated {
		t.Fatalf("unexpected forced install result: %+v", forcedRes)
	}
}

func TestManagerProjectScopeAndInstallAll(t *testing.T) {
	workDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workDir, ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}

	mgr, err := NewManager(Options{
		Scope:     ScopeProject,
		WorkDir:   workDir,
		LinkHosts: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := mgr.Install(nil, true)
	if err != nil {
		t.Fatalf("Install --all: %v", err)
	}
	if len(res) < 2 {
		t.Fatalf("expected --all to install all bundled skills, got %+v", res)
	}
	for _, r := range res {
		if !symlinkPointsTo(filepath.Join(workDir, ".claude", "skills", r.Name), r.Path) {
			t.Fatalf("expected project claude symlink for %s", r.Name)
		}
	}
}
