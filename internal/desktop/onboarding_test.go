package desktop

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mudssky/askify/internal/core"
)

func TestResolveMCPClientConfigPath(t *testing.T) {
	p, err := resolveMCPClientConfigPath("claude_desktop", "darwin", "/Users/alice", "", "")
	if err != nil || p != "/Users/alice/Library/Application Support/Claude/claude_desktop_config.json" {
		t.Fatalf("darwin claude_desktop unexpected: %q err=%v", p, err)
	}
	p, err = resolveMCPClientConfigPath("claude_desktop", "linux", "/home/alice", "", "/home/alice/.cfg")
	if err != nil || p != "/home/alice/.cfg/Claude/claude_desktop_config.json" {
		t.Fatalf("linux claude_desktop unexpected: %q err=%v", p, err)
	}
	p, err = resolveMCPClientConfigPath("cursor", "linux", "/home/alice", "", "")
	if err != nil || p != "/home/alice/.cursor/mcp.json" {
		t.Fatalf("cursor unexpected: %q err=%v", p, err)
	}
	p, err = resolveMCPClientConfigPath("claude_code", "linux", "/home/alice", "", "")
	if err != nil || p != "/home/alice/.claude.json" {
		t.Fatalf("claude_code unexpected: %q err=%v", p, err)
	}
	if _, err := resolveMCPClientConfigPath("unknown", "linux", "/home/alice", "", ""); err == nil {
		t.Fatal("expected error for unknown client")
	}
}

func TestMergeMCPServerConfig_PreservesExistingKeys(t *testing.T) {
	existing := []byte(`{
  "theme": "dark",
  "mcpServers": {
    "github": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-github"]
    }
  }
}`)
	entry, tr := buildMCPServerEntry("cursor", "http", "http://127.0.0.1:8787", "tok-123", "askify")
	if tr != "http" {
		t.Fatalf("expected http transport, got %q", tr)
	}
	merged, err := mergeMCPServerConfig(existing, entry)
	if err != nil {
		t.Fatalf("mergeMCPServerConfig failed: %v", err)
	}
	if !hasAskifyMCPServer(merged) {
		t.Fatal("expected askify entry to be detected after merge")
	}
	var parsed map[string]any
	if err := json.Unmarshal(merged, &parsed); err != nil {
		t.Fatalf("unmarshal merged: %v", err)
	}
	if parsed["theme"] != "dark" {
		t.Fatalf("expected theme preserved, got %v", parsed["theme"])
	}
	servers := parsed["mcpServers"].(map[string]any)
	if _, ok := servers["github"]; !ok {
		t.Fatal("expected existing github MCP server preserved")
	}
	askifyCfg := servers["askify"].(map[string]any)
	if askifyCfg["url"] != "http://127.0.0.1:8787/mcp" {
		t.Fatalf("unexpected askify url: %v", askifyCfg["url"])
	}

	// 损坏 JSON 必须拒绝覆盖
	if _, err := mergeMCPServerConfig([]byte(`{invalid`), entry); err == nil {
		t.Fatal("expected error when existing JSON is invalid")
	}
}

func TestControllerTestMCPConnection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer secret-tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"protocolVersion": "2025-03-26"},
			})
		case "tools/list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"tools": []map[string]any{
						{"name": "askify_ask"},
						{"name": "askify_push_artifact"},
					},
				},
			})
		}
	}))
	defer srv.Close()

	ctrl := &Controller{
		mode:      core.DesktopModeRemote,
		targetURL: srv.URL,
		token:     "secret-tok",
		version:   "0.4.0-test",
	}
	res := ctrl.TestMCPConnection(context.Background())
	if !res.OK || res.ToolCount != 2 || res.ProtocolVersion != "2025-03-26" {
		t.Fatalf("unexpected MCP test result: %+v", res)
	}
}

func TestWriteMCPClientConfig_WithBackup(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	cursorPath := filepath.Join(fakeHome, ".cursor", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(cursorPath), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := `{"mcpServers":{"other":{"url":"http://example.com"}}}`
	if err := os.WriteFile(cursorPath, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}

	ctrl := &Controller{
		mode:      core.DesktopModeLocal,
		targetURL: "http://127.0.0.1:8787",
	}
	res, err := ctrl.WriteMCPClientConfig(context.Background(), "cursor", "http")
	if err != nil {
		t.Fatalf("WriteMCPClientConfig failed: %v", err)
	}
	if !res.OK || res.BackupPath == "" {
		t.Fatalf("expected backup created, got %+v", res)
	}
	bak, err := os.ReadFile(res.BackupPath)
	if err != nil || string(bak) != orig {
		t.Fatalf("backup mismatch: %q err=%v", string(bak), err)
	}
	updated, err := os.ReadFile(cursorPath)
	if err != nil || !hasAskifyMCPServer(updated) {
		t.Fatalf("expected askify in written file: %q err=%v", string(updated), err)
	}
}
