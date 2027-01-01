package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfilesCRUDAndLegacyPreservation(t *testing.T) {
	t.Parallel()
	cfg := DefaultConfig()
	cfg.Server = "http://home.internal"
	cfg.Token = "home-secret"

	// 首次新增第二个实例时，自动把原有顶层 server+token 保留为 default 档案，避免丢连接。
	key, err := cfg.UpsertProfile("work", "公司", "askify.corp.internal/", "work-secret", false)
	if err != nil {
		t.Fatalf("UpsertProfile work: %v", err)
	}
	if key != "work" {
		t.Fatalf("expected key=work, got %q", key)
	}
	if len(cfg.Profiles) != 2 {
		t.Fatalf("expected default + work profiles, got %+v", cfg.Profiles)
	}
	if cfg.ActiveProfile != "default" || cfg.Profiles["default"].Server != "http://home.internal" || cfg.Profiles["default"].Token != "home-secret" {
		t.Fatalf("expected legacy config preserved as default profile, got active=%q default=%+v", cfg.ActiveProfile, cfg.Profiles["default"])
	}

	// 支持按键名和中文 Label 别名查找
	k1, p1, ok := cfg.ResolveProfile("公司")
	if !ok || k1 != "work" || p1.Server != "http://askify.corp.internal" {
		t.Fatalf("ResolveProfile by label failed: k=%q prof=%+v ok=%v", k1, p1, ok)
	}

	// 切换激活档案并同步顶层 server/token
	usedKey, usedProf, err := cfg.UseProfile("公司")
	if err != nil {
		t.Fatalf("UseProfile: %v", err)
	}
	if usedKey != "work" || cfg.ActiveProfile != "work" || cfg.Server != "http://askify.corp.internal" || cfg.Token != "work-secret" {
		t.Fatalf("UseProfile did not sync top-level fields: key=%q prof=%+v cfg=(%q,%q,%q)", usedKey, usedProf, cfg.ActiveProfile, cfg.Server, cfg.Token)
	}

	// 仅更新 label 且不传 token、URL 不变时，自动保留原 token
	if _, err := cfg.UpsertProfile("work", "公司内网", "http://askify.corp.internal", "", false); err != nil {
		t.Fatalf("UpsertProfile keep token: %v", err)
	}
	if cfg.Profiles["work"].Token != "work-secret" || cfg.Profiles["work"].Label != "公司内网" {
		t.Fatalf("expected token preserved and label updated: %+v", cfg.Profiles["work"])
	}

	// 未知档案错误应自带可用列表自引导
	err = cfg.UnknownProfileError("corp")
	if !errors.Is(err, ErrProfileNotFound) || !strings.Contains(err.Error(), "work [公司内网]") {
		t.Fatalf("unexpected unknown profile error: %v", err)
	}

	// 删除当前激活档案清空 ActiveProfile 但保留列表剩余项
	if _, err := cfg.DeleteProfile("work"); err != nil {
		t.Fatalf("DeleteProfile: %v", err)
	}
	if cfg.ActiveProfile != "" || len(cfg.Profiles) != 1 {
		t.Fatalf("unexpected state after delete: active=%q profiles=%+v", cfg.ActiveProfile, cfg.Profiles)
	}
}

func TestLoadLayeredConfigProfilePrecedence(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	globalPath := filepath.Join(tmp, "config.json")
	projectPath := filepath.Join(tmp, ".askify.json")

	globalJSON := `{
  "server": "http://home.internal",
  "token": "home-tok",
  "active_profile": "home",
  "profiles": {
    "home": { "label": "家里", "server": "http://home.internal", "token": "home-tok" },
    "work": { "label": "公司", "server": "http://corp.internal", "token": "work-tok" },
    "open": { "label": "免密", "server": "http://127.0.0.1:4173", "token": "" }
  }
}`
	if err := os.WriteFile(globalPath, []byte(globalJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	noEnv := func(string) string { return "" }

	// 1. 不指定任何覆盖 -> 走全局 active_profile (home)
	cfg1, err := LoadLayeredConfig(globalPath, "", noEnv)
	if err != nil {
		t.Fatalf("LoadLayeredConfig global default: %v", err)
	}
	if cfg1.ActiveProfile != "home" || cfg1.Server != "http://home.internal" || cfg1.Token != "home-tok" {
		t.Fatalf("unexpected global default: %+v", cfg1)
	}

	// 2. 项目 .askify.json 仅写 {"profile": "work"} -> 自动切到公司实例且零明文 token 落盘
	if err := os.WriteFile(projectPath, []byte(`{"profile": "公司"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg2, err := LoadLayeredConfig(globalPath, projectPath, noEnv)
	if err != nil {
		t.Fatalf("LoadLayeredConfig project profile: %v", err)
	}
	if cfg2.ActiveProfile != "work" || cfg2.Server != "http://corp.internal" || cfg2.Token != "work-tok" {
		t.Fatalf("unexpected project profile resolution: active=%q server=%q token=%q", cfg2.ActiveProfile, cfg2.Server, cfg2.Token)
	}

	// 3. 切到免密档案时，严禁把全局 home-tok 泄漏过去
	if err := os.WriteFile(projectPath, []byte(`{"profile": "open"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg3, err := LoadLayeredConfig(globalPath, projectPath, noEnv)
	if err != nil {
		t.Fatalf("LoadLayeredConfig open profile: %v", err)
	}
	if cfg3.Server != "http://127.0.0.1:4173" || cfg3.Token != "" {
		t.Fatalf("expected empty token for open profile, got server=%q token=%q", cfg3.Server, cfg3.Token)
	}

	// 4. ASKIFY_PROFILE 环境变量高于项目配置，ASKIFY_SERVER 高于 ASKIFY_PROFILE
	envMap := map[string]string{
		"ASKIFY_PROFILE": "work",
		"ASKIFY_SERVER":  "http://override.corp.internal",
	}
	cfg4, err := LoadLayeredConfig(globalPath, projectPath, func(k string) string { return envMap[k] })
	if err != nil {
		t.Fatalf("LoadLayeredConfig env override: %v", err)
	}
	if cfg4.ActiveProfile != "work" || cfg4.Server != "http://override.corp.internal" || cfg4.Token != "work-tok" {
		t.Fatalf("unexpected env override result: active=%q server=%q token=%q", cfg4.ActiveProfile, cfg4.Server, cfg4.Token)
	}

	// 5. 未知 profile 必须报错并带可用提示
	if _, err := LoadLayeredConfig(globalPath, projectPath, func(k string) string {
		if k == "ASKIFY_PROFILE" {
			return "ghost"
		}
		return ""
	}); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("expected ErrProfileNotFound for unknown ASKIFY_PROFILE, got %v", err)
	}
}
