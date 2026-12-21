package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mudssky/agent-bench/internal/blob"
	"github.com/mudssky/agent-bench/internal/core"
	"github.com/mudssky/agent-bench/internal/server"
)

func TestCLIArtifactPushListDeleteAndShareAlias(t *testing.T) {
	dir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dir})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer store.Close()

	blobs, err := blob.NewLocalStore(dir)
	if err != nil {
		t.Fatalf("new blob store: %v", err)
	}

	srv := server.New(server.Options{Store: store, Blobs: blobs})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// 1. 通过 abench share 别名上传本地 CSV 文件
	csvPath := filepath.Join(dir, "metrics.csv")
	if err := os.WriteFile(csvPath, []byte("name,latency_ms\napi,42\nweb,18\n"), 0o600); err != nil {
		t.Fatalf("write csv: %v", err)
	}

	var outBuf, errBuf bytes.Buffer
	err = runCLI([]string{
		"share", csvPath,
		"--server", ts.URL,
		"--project", "demo-app",
		"--tags", "perf,q4",
		"--pinned",
		"--json",
	}, cliIO{in: strings.NewReader(""), out: &outBuf, err: &errBuf})
	if err != nil {
		t.Fatalf("abench share failed: %v (stderr=%s)", err, errBuf.String())
	}

	var pushed map[string]any
	if err := json.Unmarshal(outBuf.Bytes(), &pushed); err != nil {
		t.Fatalf("decode share json: %v (out=%s)", err, outBuf.String())
	}
	artID, _ := pushed["id"].(string)
	if !strings.HasPrefix(artID, "art-") {
		t.Fatalf("expected art-* id, got %v", pushed)
	}
	if pushed["kind"] != core.ArtifactKindTable {
		t.Fatalf("expected csv to normalize as table, got %v", pushed["kind"])
	}
	if previewURL, _ := pushed["preview_url"].(string); !strings.HasPrefix(previewURL, ts.URL+"/api/blobs/f-") {
		t.Fatalf("unexpected preview_url: %q", previewURL)
	}

	// 2. 通过 abench artifact push 上传静态 HTML 原型目录（应返回带尾部斜杠的 d-* 链接）
	protoDir := filepath.Join(dir, "dist-proto")
	if err := os.MkdirAll(protoDir, 0o755); err != nil {
		t.Fatalf("mkdir protoDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(protoDir, "index.html"), []byte("<h1>Prototype</h1>"), 0o600); err != nil {
		t.Fatalf("write index.html: %v", err)
	}

	outBuf.Reset()
	errBuf.Reset()
	err = runCLI([]string{
		"artifact", "push", protoDir,
		"--server", ts.URL,
		"--title", "交互原型目录",
		"--project", "demo-app",
		"--json",
	}, cliIO{in: strings.NewReader(""), out: &outBuf, err: &errBuf})
	if err != nil {
		t.Fatalf("abench artifact push dir failed: %v (stderr=%s)", err, errBuf.String())
	}
	var dirPushed map[string]any
	if err := json.Unmarshal(outBuf.Bytes(), &dirPushed); err != nil {
		t.Fatalf("decode dir push json: %v", err)
	}
	if dirPushed["kind"] != core.ArtifactKindHTML {
		t.Fatalf("expected dir archive kind=html, got %v", dirPushed["kind"])
	}
	if previewURL, _ := dirPushed["preview_url"].(string); !strings.HasPrefix(previewURL, ts.URL+"/api/blobs/d-") || !strings.HasSuffix(previewURL, "/") {
		t.Fatalf("expected archive preview_url with trailing slash, got %q", previewURL)
	}

	// 3. 检索列表
	outBuf.Reset()
	errBuf.Reset()
	err = runCLI([]string{
		"artifact", "list",
		"--server", ts.URL,
		"--project", "demo-app",
		"--json",
	}, cliIO{in: strings.NewReader(""), out: &outBuf, err: &errBuf})
	if err != nil {
		t.Fatalf("abench artifact list failed: %v", err)
	}
	var listed core.ArtifactListResult
	if err := json.Unmarshal(outBuf.Bytes(), &listed); err != nil {
		t.Fatalf("decode list json: %v", err)
	}
	if listed.Total != 2 {
		t.Fatalf("expected 2 listed artifacts, got %d", listed.Total)
	}

	// 4. 删除第一条
	outBuf.Reset()
	errBuf.Reset()
	err = runCLI([]string{
		"artifact", "delete", artID,
		"--server", ts.URL,
	}, cliIO{in: strings.NewReader(""), out: &outBuf, err: &errBuf})
	if err != nil {
		t.Fatalf("abench artifact delete failed: %v", err)
	}
	if !strings.Contains(outBuf.String(), artID) {
		t.Fatalf("expected delete confirmation with id, got %q", outBuf.String())
	}
}
