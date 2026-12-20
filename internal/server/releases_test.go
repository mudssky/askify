package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mudssky/agent-bench/internal/core"
)

func TestDesktopReleaseEndpoints(t *testing.T) {
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	releasesDir := t.TempDir()
	winPayload := append([]byte{'M', 'Z'}, make([]byte, 4096)...)
	copy(winPayload[2:], []byte("agent-bench-desktop-test-binary"))
	sum := sha256.Sum256(winPayload)
	expectedSHA := hex.EncodeToString(sum[:])

	artifactName := "agent-bench-desktop-windows-amd64.exe"
	if err := os.WriteFile(filepath.Join(releasesDir, artifactName), winPayload, 0o644); err != nil {
		t.Fatalf("write artifact: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(releasesDir, "manifest.json"),
		[]byte(`{"version":"0.2.1","notes":"支持九宫格定位与一键自更新"}`),
		0o644,
	); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	srv := New(Options{
		Store:       store,
		Token:       "tok-rel",
		Version:     "0.2.0-dev",
		ReleasesDir: releasesDir,
	})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	authGet := func(path string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer tok-rel")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// 1. 存在平台产物时返回完整元数据与 SHA-256
	resp := authGet("/api/desktop/release?os=windows&arch=amd64")
	var rel DesktopReleaseInfo
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		t.Fatalf("decode release: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !rel.Available || rel.SHA256 != expectedSHA ||
		rel.Version != "0.2.1" || rel.Size != int64(len(winPayload)) ||
		rel.DownloadURL != "/api/desktop/release/download/"+artifactName {
		t.Fatalf("unexpected release info: %+v", rel)
	}

	// 2. 不存在的平台返回 200 available=false，不刷 404 错误
	missResp := authGet("/api/desktop/release?os=darwin&arch=arm64")
	var miss DesktopReleaseInfo
	_ = json.NewDecoder(missResp.Body).Decode(&miss)
	_ = missResp.Body.Close()
	if missResp.StatusCode != http.StatusOK || miss.Available {
		t.Fatalf("expected available=false for missing platform, got status=%d %+v", missResp.StatusCode, miss)
	}

	// 3. 合法下载校验字节与 X-Checksum-SHA256 响应头
	dlResp := authGet(rel.DownloadURL)
	gotBytes, _ := io.ReadAll(dlResp.Body)
	_ = dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK || string(gotBytes) != string(winPayload) ||
		dlResp.Header.Get("X-Checksum-SHA256") != expectedSHA {
		t.Fatalf("download mismatch: status=%d len=%d sha=%q", dlResp.StatusCode, len(gotBytes), dlResp.Header.Get("X-Checksum-SHA256"))
	}

	// 4. 非法文件名 / 路径穿越必须拒绝
	badResp := authGet("/api/desktop/release/download/manifest.json")
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-desktop filename, got %d", badResp.StatusCode)
	}
}
