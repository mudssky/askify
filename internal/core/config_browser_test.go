package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigBrowserOpenLayeredOverride(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	globalPath := filepath.Join(dir, "config.json")
	projectPath := filepath.Join(dir, ".askify.json")

	// Default is always "never".
	def := DefaultConfig()
	if got := def.EffectiveBrowserOpen(); got != BrowserOpenNever {
		t.Fatalf("expected default BrowserOpenNever, got %q", got)
	}

	if err := os.WriteFile(globalPath, []byte(`{"browser_open":"when_no_client"}`), 0o600); err != nil {
		t.Fatalf("write global config: %v", err)
	}
	if err := os.WriteFile(projectPath, []byte(`{"browser_open":"never"}`), 0o600); err != nil {
		t.Fatalf("write project config: %v", err)
	}

	// Global -> when_no_client
	cfg, err := LoadLayeredConfig(globalPath, "", func(string) string { return "" })
	if err != nil {
		t.Fatalf("LoadLayeredConfig global: %v", err)
	}
	if cfg.EffectiveBrowserOpen() != BrowserOpenWhenNoClient {
		t.Fatalf("expected when_no_client from global, got %q", cfg.EffectiveBrowserOpen())
	}

	// Project overrides global -> never
	cfg, err = LoadLayeredConfig(globalPath, projectPath, func(string) string { return "" })
	if err != nil {
		t.Fatalf("LoadLayeredConfig project: %v", err)
	}
	if cfg.EffectiveBrowserOpen() != BrowserOpenNever {
		t.Fatalf("expected never from project override, got %q", cfg.EffectiveBrowserOpen())
	}

	// Env overrides project -> always
	cfg, err = LoadLayeredConfig(globalPath, projectPath, func(k string) string {
		if k == "ASKIFY_BROWSER_OPEN" {
			return "always"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("LoadLayeredConfig env: %v", err)
	}
	if cfg.EffectiveBrowserOpen() != BrowserOpenAlways {
		t.Fatalf("expected always from env override, got %q", cfg.EffectiveBrowserOpen())
	}
}
