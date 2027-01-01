package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mudssky/askify/internal/blob"
)

func TestIsLoopbackBaseURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		url  string
		want bool
	}{
		{"http://127.0.0.1:8787", true},
		{"http://localhost:8787", true},
		{"http://[::1]:8787", true},
		{"", true},
		{"https://askify.example.com", false},
		{"http://192.168.1.50:8787", false},
		{"http://100.64.0.12:8787", false},
	}
	for _, tc := range cases {
		if got := isLoopbackBaseURL(tc.url); got != tc.want {
			t.Errorf("isLoopbackBaseURL(%q) = %v, want %v", tc.url, got, tc.want)
		}
	}
}

func TestRewriteMCPPayloadForRemote(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	localImg := filepath.Join(tmpDir, "preview.png")
	if err := os.WriteFile(localImg, []byte("\x89PNG\r\n\x1a\nfake-png-bytes"), 0o644); err != nil {
		t.Fatalf("write localImg: %v", err)
	}

	var uploadedCount int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/blobs/presign":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"strategy": "server",
				"blob_id":  "f-mock1234567890abcdef1234567890ab",
			})
		case "/api/blobs":
			uploadedCount++
			body, _ := io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(blob.Meta{
				ID:          "f-mock1234567890abcdef1234567890ab",
				Kind:        blob.KindFile,
				Filename:    r.URL.Query().Get("filename"),
				ContentType: "image/png",
				Size:        int64(len(body)),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. 本机回环且未 forceUpload：原样透传、不触发上传
	loopbackClient := &apiClient{
		baseURL:      srv.URL, // httptest.NewServer 默认绑定 127.0.0.1
		http:         srv.Client(),
		maxFileBytes: 20 * 1024 * 1024,
	}
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "askify_push_artifact",
			"arguments": map[string]any{
				"title":    "本地截图",
				"ref_type": "path",
				"ref":      localImg,
			},
		},
	})
	outLoopback, err := rewriteMCPPayloadForRemote(context.Background(), loopbackClient, payload, false)
	if err != nil {
		t.Fatalf("loopback passthrough err: %v", err)
	}
	if uploadedCount != 0 || !bytes.Equal(outLoopback, payload) {
		t.Fatalf("expected loopback passthrough with 0 uploads, got uploads=%d", uploadedCount)
	}

	// 2. 强制上传（模拟远端或显式 --upload-local-paths）：自动上传并改写为 blob
	outRewritten, err := rewriteMCPPayloadForRemote(context.Background(), loopbackClient, payload, true)
	if err != nil {
		t.Fatalf("rewrite remote err: %v", err)
	}
	if uploadedCount != 1 {
		t.Fatalf("expected 1 blob upload, got %d", uploadedCount)
	}
	if !strings.Contains(string(outRewritten), `"ref_type":"blob"`) ||
		!strings.Contains(string(outRewritten), `"ref":"f-mock1234567890abcdef1234567890ab"`) {
		t.Fatalf("unexpected rewritten payload: %s", string(outRewritten))
	}

	// 3. 嵌套在 askify_ask 附件中的本地路径同样自动改写
	askPayload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "askify_ask",
			"arguments": map[string]any{
				"title": "请确认截图",
				"attachments": []any{
					map[string]any{
						"kind":     "image",
						"ref_type": "path",
						"ref":      localImg,
					},
				},
			},
		},
	})
	outAsk, err := rewriteMCPPayloadForRemote(context.Background(), loopbackClient, askPayload, true)
	if err != nil {
		t.Fatalf("rewrite ask err: %v", err)
	}
	if uploadedCount != 2 || !strings.Contains(string(outAsk), `"ref_type":"blob"`) {
		t.Fatalf("expected nested ask attachment rewritten to blob, uploads=%d body=%s", uploadedCount, string(outAsk))
	}
}
