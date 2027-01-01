package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

func TestMCPMultiFilePushAndArtifactEntry(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dir})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	blobs, err := blob.NewLocalStore(dir)
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}
	srv := New(Options{Store: store, Blobs: blobs})

	files := []map[string]string{
		{"path": "lessons/0001-raft.html", "content": `<link rel="stylesheet" href="../assets/theme.css"><h1>Raft Lesson</h1>`},
		{"path": "assets/theme.css", "content": "body { background: #fbf8f1; }"},
	}

	// 1. MCP askify_push 多文件 + 非根入口
	rec := doMCPRequest(t, srv, "/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "askify_push",
			"arguments": map[string]any{
				"title": "Raft 交互课程",
				"files": files,
				"entry": "lessons/0001-raft.html",
			},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("MCP askify_push status=%d body=%s", rec.Code, rec.Body.String())
	}
	var rpcResp struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rpcResp); err != nil {
		t.Fatalf("decode MCP response: %v", err)
	}
	if rpcResp.Result.IsError || len(rpcResp.Result.Content) == 0 {
		t.Fatalf("MCP askify_push returned error: %s", rec.Body.String())
	}
	var createdItem core.Item
	if err := json.Unmarshal([]byte(rpcResp.Result.Content[0].Text), &createdItem); err != nil {
		t.Fatalf("decode item from MCP result: %v", err)
	}
	if len(createdItem.Candidates) != 1 || !strings.HasSuffix(createdItem.Candidates[0].Ref, "/lessons/0001-raft.html") {
		t.Fatalf("unexpected candidate ref: %+v", createdItem.Candidates)
	}

	// 验证子入口页与同包相对 CSS 均可 200 读取
	entryURL := "/api/blobs/" + createdItem.Candidates[0].Ref
	entryRec := httptest.NewRecorder()
	srv.ServeHTTP(entryRec, httptest.NewRequest(http.MethodGet, entryURL, nil))
	if entryRec.Code != http.StatusOK || !strings.Contains(entryRec.Body.String(), "Raft Lesson") {
		t.Fatalf("GET entry failed: status=%d body=%q", entryRec.Code, entryRec.Body.String())
	}
	baseBlobID, _, _ := strings.Cut(createdItem.Candidates[0].Ref, "/")
	cssRec := httptest.NewRecorder()
	srv.ServeHTTP(cssRec, httptest.NewRequest(http.MethodGet, "/api/blobs/"+baseBlobID+"/assets/theme.css", nil))
	if cssRec.Code != http.StatusOK || !strings.Contains(cssRec.Body.String(), "#fbf8f1") {
		t.Fatalf("GET relative asset failed: status=%d body=%q", cssRec.Code, cssRec.Body.String())
	}

	// 2. MCP askify_push_artifact 多文件 + 非根入口，且统一导出下载整包 zip 正常
	artRec := doMCPRequest(t, srv, "/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "askify_push_artifact",
			"arguments": map[string]any{
				"title":  "Raft 课程归档",
				"files":  files,
				"entry":  "lessons/0001-raft.html",
				"folder": "learn",
			},
		},
	})
	if artRec.Code != http.StatusOK {
		t.Fatalf("MCP askify_push_artifact status=%d body=%s", artRec.Code, artRec.Body.String())
	}
	var artRPC struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(artRec.Body.Bytes(), &artRPC); err != nil {
		t.Fatalf("decode MCP artifact resp: %v", err)
	}
	if artRPC.Result.IsError || len(artRPC.Result.Content) == 0 {
		t.Fatalf("MCP askify_push_artifact error: %s", artRec.Body.String())
	}
	var createdArt createArtifactResponse
	if err := json.Unmarshal([]byte(artRPC.Result.Content[0].Text), &createdArt); err != nil {
		t.Fatalf("decode created artifact: %v", err)
	}
	if !strings.HasSuffix(createdArt.PreviewURL, "/lessons/0001-raft.html") {
		t.Fatalf("expected preview_url with entry subpath, got %q", createdArt.PreviewURL)
	}

	dlRec := httptest.NewRecorder()
	srv.ServeHTTP(dlRec, httptest.NewRequest(http.MethodGet, "/api/artifacts/"+createdArt.ID+"/download?format=zip", nil))
	if dlRec.Code != http.StatusOK || dlRec.Header().Get(headerArtifactArchive) != "true" {
		t.Fatalf("download archive artifact with entry failed: status=%d body=%s", dlRec.Code, dlRec.Body.String())
	}
	assertZipContainsFiles(t, dlRec.Body.Bytes(), map[string]string{
		"lessons/0001-raft.html": `<link rel="stylesheet" href="../assets/theme.css"><h1>Raft Lesson</h1>`,
		"assets/theme.css":       "body { background: #fbf8f1; }",
	})
}
