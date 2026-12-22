package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mudssky/askify/internal/core"
)

func TestCLIMultiFileEntryAndBundleSingle(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("ASKIFY_CONFIG_DIR", cfgDir)
	t.Setenv("ASKIFY_SERVER", "")
	t.Setenv("ASKIFY_TOKEN", "")
	t.Setenv("ASKIFY_PROFILE", "")

	inst := startTestAskifyInstance(t, "")
	courseDir := filepath.Join(t.TempDir(), "my-course")
	if err := os.MkdirAll(filepath.Join(courseDir, "lessons"), 0o750); err != nil {
		t.Fatalf("mkdir lessons: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(courseDir, "assets"), 0o750); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	if err := os.WriteFile(filepath.Join(courseDir, "assets", "theme.css"), []byte("body{color:#333}"), 0o600); err != nil {
		t.Fatalf("write theme.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(courseDir, "assets", "demo.js"), []byte("window.courseOK=1;"), 0o600); err != nil {
		t.Fatalf("write demo.js: %v", err)
	}
	lessonHTML := `<!doctype html><html><head><link rel="stylesheet" href="../assets/theme.css"></head><body><h1>Lesson 1</h1><script src="../assets/demo.js"></script></body></html>`
	if err := os.WriteFile(filepath.Join(courseDir, "lessons", "0001-raft.html"), []byte(lessonHTML), 0o600); err != nil {
		t.Fatalf("write lesson html: %v", err)
	}

	// 1. askify artifact push 目录 + --entry 非根入口
	var out, errBuf bytes.Buffer
	if err := runCLI([]string{
		"--server", inst.server.URL,
		"artifact", "push", courseDir,
		"--entry", "lessons/0001-raft.html",
		"--title", "Raft 第一课",
		"--json",
	}, cliIO{in: strings.NewReader(""), out: &out, err: &errBuf}); err != nil {
		t.Fatalf("artifact push --entry failed: %v (stderr=%s)", err, errBuf.String())
	}
	var artRes map[string]any
	if err := json.Unmarshal(out.Bytes(), &artRes); err != nil {
		t.Fatalf("decode artifact push json: %v (%s)", err, out.String())
	}
	previewURL, _ := artRes["preview_url"].(string)
	if !strings.HasPrefix(previewURL, inst.server.URL+"/api/blobs/d-") || !strings.HasSuffix(previewURL, "/lessons/0001-raft.html") {
		t.Fatalf("unexpected preview_url: %q", previewURL)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, previewURL, http.NoBody)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET previewURL: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(bodyBytes), "Lesson 1") {
		t.Fatalf("unexpected entry HTML response: status=%d body=%q", resp.StatusCode, string(bodyBytes))
	}

	// 2. askify artifact push 目录 + --entry + --bundle-single（纯 Go 轻量内联为单文件 f-*）
	out.Reset()
	errBuf.Reset()
	if err := runCLI([]string{
		"--server", inst.server.URL,
		"artifact", "push", courseDir,
		"--entry", "lessons/0001-raft.html",
		"--bundle-single",
		"--title", "Raft 单文件便携版",
		"--json",
	}, cliIO{in: strings.NewReader(""), out: &out, err: &errBuf}); err != nil {
		t.Fatalf("artifact push --bundle-single failed: %v (stderr=%s)", err, errBuf.String())
	}
	var singleRes map[string]any
	if err := json.Unmarshal(out.Bytes(), &singleRes); err != nil {
		t.Fatalf("decode bundle-single json: %v", err)
	}
	singleRef, _ := singleRes["ref"].(string)
	if !strings.HasPrefix(singleRef, "f-") {
		t.Fatalf("expected single file blob f-*, got %q", singleRef)
	}
	rc, _, _, err := inst.blobs.Open(t.Context(), singleRef, "")
	if err != nil {
		t.Fatalf("open bundled blob: %v", err)
	}
	inlinedHTML, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !strings.Contains(string(inlinedHTML), "body{color:#333}") || !strings.Contains(string(inlinedHTML), "window.courseOK=1;") {
		t.Fatalf("expected CSS and JS inlined in bundled HTML: %s", string(inlinedHTML))
	}

	// 3. askify push --file 目录 --entry 非根入口
	out.Reset()
	errBuf.Reset()
	if err := runCLI([]string{
		"--server", inst.server.URL,
		"push", "--title", "审阅 Raft 课时",
		"--file", courseDir,
		"--entry", "lessons/0001-raft.html",
	}, cliIO{in: strings.NewReader(""), out: &out, err: &errBuf}); err != nil {
		t.Fatalf("askify push --entry failed: %v (stderr=%s)", err, errBuf.String())
	}
	var pushedItem core.Item
	if err := json.Unmarshal(out.Bytes(), &pushedItem); err != nil {
		t.Fatalf("decode pushed item: %v (%s)", err, out.String())
	}
	if len(pushedItem.Candidates) != 1 || !strings.HasSuffix(pushedItem.Candidates[0].Ref, "/lessons/0001-raft.html") {
		t.Fatalf("unexpected pushed candidate: %+v", pushedItem.Candidates)
	}
}
