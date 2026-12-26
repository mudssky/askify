package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKoanfDesktopAllFieldsLayeredMergeAndRoundTrip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	globalPath := filepath.Join(dir, "config.json")
	projectPath := filepath.Join(dir, ".askify.json")

	globalJSON := `{
		"desktop": {
			"large_window_target": "browser",
			"window_split_policy": "always_large",
			"window_interrupt_mode": "toast_first",
			"window_motion_style": "center",
			"update_source": "server",
			"gateway_port": 42740,
			"windows_notify_bridge": {
				"enabled": true,
				"mode": "whitelist",
				"allowed_apps": ["Slack"]
			}
		}
	}`
	if err := os.WriteFile(globalPath, []byte(globalJSON), 0o600); err != nil {
		t.Fatalf("write global config: %v", err)
	}

	// 项目层只覆写其中 2 个字段，其余字段和嵌套对象子键应完整继承全局层。
	projectJSON := `{
		"desktop": {
			"window_interrupt_mode": "urgent_only",
			"update_source": "github"
		}
	}`
	if err := os.WriteFile(projectPath, []byte(projectJSON), 0o600); err != nil {
		t.Fatalf("write project config: %v", err)
	}

	res, err := LoadConfigWithOptions(ConfigLoadOptions{
		GlobalPath:  globalPath,
		ProjectPath: projectPath,
		Getenv:      func(string) string { return "" },
	})
	if err != nil {
		t.Fatalf("LoadConfigWithOptions failed: %v", err)
	}

	d := res.Config.Desktop
	if d.EffectiveLargeWindowTarget() != LargeWindowBrowser {
		t.Fatalf("large_window_target = %q, want %q", d.LargeWindowTarget, LargeWindowBrowser)
	}
	if d.EffectiveWindowSplitPolicy() != WindowSplitAlwaysLarge {
		t.Fatalf("window_split_policy = %q, want %q", d.WindowSplitPolicy, WindowSplitAlwaysLarge)
	}
	if d.EffectiveWindowInterruptMode() != WindowInterruptUrgentOnly {
		t.Fatalf("window_interrupt_mode = %q, want %q", d.WindowInterruptMode, WindowInterruptUrgentOnly)
	}
	if d.EffectiveWindowMotionStyle() != WindowMotionCenter {
		t.Fatalf("window_motion_style = %q, want %q", d.WindowMotionStyle, WindowMotionCenter)
	}
	if d.EffectiveUpdateSource() != UpdateSourceGitHub {
		t.Fatalf("update_source = %q, want %q", d.UpdateSource, UpdateSourceGitHub)
	}
	if d.GatewayPort != 42740 {
		t.Fatalf("gateway_port = %d, want 42740", d.GatewayPort)
	}
	if !d.WindowsNotifyBridge.Enabled || len(d.WindowsNotifyBridge.AllowedApps) != 1 || d.WindowsNotifyBridge.AllowedApps[0] != "Slack" {
		t.Fatalf("windows_notify_bridge not preserved: %+v", d.WindowsNotifyBridge)
	}

	if got := res.KeyOrigin("desktop.large_window_target"); got != ConfigSourceGlobal {
		t.Fatalf("origin(desktop.large_window_target) = %q, want %q", got, ConfigSourceGlobal)
	}
	if got := res.KeyOrigin("desktop.update_source"); got != ConfigSourceProject {
		t.Fatalf("origin(desktop.update_source) = %q, want %q", got, ConfigSourceProject)
	}

	// SaveConfig -> LoadConfig 往返应完整保留这些字段
	roundTripPath := filepath.Join(dir, "roundtrip.json")
	if err := SaveConfig(roundTripPath, res.Config); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}
	loaded, err := LoadConfig(roundTripPath)
	if err != nil {
		t.Fatalf("LoadConfig roundtrip failed: %v", err)
	}
	if loaded.Desktop.EffectiveLargeWindowTarget() != LargeWindowBrowser ||
		loaded.Desktop.EffectiveWindowSplitPolicy() != WindowSplitAlwaysLarge ||
		loaded.Desktop.EffectiveWindowInterruptMode() != WindowInterruptUrgentOnly ||
		loaded.Desktop.EffectiveWindowMotionStyle() != WindowMotionCenter ||
		loaded.Desktop.EffectiveUpdateSource() != UpdateSourceGitHub {
		t.Fatalf("roundtrip desktop fields mismatch: %+v", loaded.Desktop)
	}
}

func TestKoanfOriginsOverridesAndCanonicalEnvCleanup(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	globalPath := filepath.Join(dir, "config.json")
	projectPath := filepath.Join(dir, ".askify.json")

	globalJSON := `{
		"server": "http://global.local:4173",
		"token": "global-token",
		"profiles": {
			"work": { "label": "公司", "server": "http://work.local", "token": "work-token" },
			"open": { "label": "免密", "server": "http://127.0.0.1:4173", "token": "" }
		}
	}`
	if err := os.WriteFile(globalPath, []byte(globalJSON), 0o600); err != nil {
		t.Fatalf("write global config: %v", err)
	}
	if err := os.WriteFile(projectPath, []byte(`{"profile":"work"}`), 0o600); err != nil {
		t.Fatalf("write project config: %v", err)
	}

	// 验证规范环境变量 ASKIFY_S3_FORCE_PATH_STYLE 与 ASKIFY_WORKSPACES，
	// 同时确认已清理的旧冗余变量（ASKIFY_S3_PATH_STYLE、ASKIFY_OPEN_BROWSER）不再生效。
	envMap := map[string]string{
		"ASKIFY_S3_FORCE_PATH_STYLE": "false",
		"ASKIFY_S3_PATH_STYLE":       "true",
		"ASKIFY_OPEN_BROWSER":        "always",
		"ASKIFY_WORKSPACES":          "demo=/tmp/demo-ws",
		"ASKIFY_DESKTOP_MODE":        "remote",
	}
	res, err := LoadConfigWithOptions(ConfigLoadOptions{
		GlobalPath:  globalPath,
		ProjectPath: projectPath,
		Getenv:      func(k string) string { return envMap[k] },
		Overrides: map[string]any{
			"desktop.mode": "local",
			"profile":      "open",
		},
	})
	if err != nil {
		t.Fatalf("LoadConfigWithOptions failed: %v", err)
	}

	if res.Config.Storage.S3.EffectiveForcePathStyle() {
		t.Fatal("expected ASKIFY_S3_FORCE_PATH_STYLE=false to take effect")
	}
	if res.Config.EffectiveBrowserOpen() != BrowserOpenNever {
		t.Fatalf("expected removed alias ASKIFY_OPEN_BROWSER to be ignored, got %q", res.Config.EffectiveBrowserOpen())
	}
	if res.Config.Desktop.Mode != DesktopModeLocal {
		t.Fatalf("expected override desktop.mode=local to beat env remote, got %q", res.Config.Desktop.Mode)
	}
	if res.KeyOrigin("desktop.mode") != ConfigSourceOverride {
		t.Fatalf("origin(desktop.mode) = %q, want %q", res.KeyOrigin("desktop.mode"), ConfigSourceOverride)
	}
	if res.KeyOrigin("workspaces") != ConfigSourceEnv {
		t.Fatalf("origin(workspaces) = %q, want %q", res.KeyOrigin("workspaces"), ConfigSourceEnv)
	}
	// Overrides 切到免密档案 open 时，必须清空下层/项目 token 且清空瞬态 Profile 字段
	if res.Config.ActiveProfile != "open" || res.Config.Server != "http://127.0.0.1:4173" || res.Config.Token != "" {
		t.Fatalf("unexpected override profile resolution: active=%q server=%q token=%q", res.Config.ActiveProfile, res.Config.Server, res.Config.Token)
	}
	if res.Config.Profile != "" {
		t.Fatalf("expected transient Config.Profile to be cleared after resolution, got %q", res.Config.Profile)
	}
}

func TestKoanfStrictDecodeRejectsUnknownKeyAndBadType(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	unknownPath := filepath.Join(dir, "unknown.json")
	if err := os.WriteFile(unknownPath, []byte(`{"listen":"127.0.0.1:4173","typo_key":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(unknownPath); err == nil || !strings.Contains(err.Error(), "typo_key") {
		t.Fatalf("expected unknown key error mentioning typo_key, got %v", err)
	}

	badTypePath := filepath.Join(dir, "badtype.json")
	if err := os.WriteFile(badTypePath, []byte(`{"storage":{"max_file_mb":"64"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(badTypePath); err == nil {
		t.Fatal("expected strict decode error for string max_file_mb, got nil")
	}
}
