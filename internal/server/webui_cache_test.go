package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/mudssky/agent-bench/internal/core"
)

func TestWebUICacheHeadersAndETag304(t *testing.T) {
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	webFS := fstest.MapFS{
		"index.html":          {Data: []byte(`<!doctype html><html><body>main-spa</body></html>`)},
		"popup.html":          {Data: []byte(`<!doctype html><html><body>lite-popup</body></html>`)},
		"assets/popup-abc.js": {Data: []byte(`console.log("popup")`)},
		"assets/main-xyz.css": {Data: []byte(`body{margin:0}`)},
	}
	srv := New(Options{
		Store:   store,
		Version: "test",
		WebFS:   webFS,
	})

	// 1. /assets/* 必须携带 1 年 immutable 强缓存头
	for _, assetPath := range []string{"/assets/popup-abc.js", "/assets/main-xyz.css"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, assetPath, nil)
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s expected 200, got %d", assetPath, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
			t.Fatalf("%s Cache-Control = %q, want immutable", assetPath, got)
		}
	}

	// 2. HTML 入口（/、/index.html、/popup.html、SPA 路由回落）必须带 no-cache + ETag，且 If-None-Match 返回 304
	cases := []struct {
		path     string
		wantBody string
	}{
		{path: "/", wantBody: "main-spa"},
		{path: "/index.html", wantBody: "main-spa"},
		{path: "/popup.html", wantBody: "lite-popup"},
		{path: "/some/deep/spa-route", wantBody: "main-spa"},
	}
	for _, tc := range cases {
		rec1 := httptest.NewRecorder()
		req1 := httptest.NewRequest(http.MethodGet, tc.path, nil)
		srv.ServeHTTP(rec1, req1)
		if rec1.Code != http.StatusOK {
			t.Fatalf("%s expected 200, got %d", tc.path, rec1.Code)
		}
		if got := rec1.Header().Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("%s Cache-Control = %q, want no-cache", tc.path, got)
		}
		etag := rec1.Header().Get("ETag")
		if etag == "" {
			t.Fatalf("%s expected non-empty ETag", tc.path)
		}
		if body := rec1.Body.String(); body == "" || !containsSubstr(body, tc.wantBody) {
			t.Fatalf("%s unexpected body: %q", tc.path, body)
		}

		// 精确 ETag 命中 -> 304 Not Modified 且响应体为空
		rec2 := httptest.NewRecorder()
		req2 := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req2.Header.Set("If-None-Match", etag)
		srv.ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusNotModified {
			t.Fatalf("%s with If-None-Match=%s expected 304, got %d", tc.path, etag, rec2.Code)
		}
		if rec2.Body.Len() != 0 {
			t.Fatalf("%s 304 body should be empty, got %d bytes", tc.path, rec2.Body.Len())
		}

		// Weak ETag 形式也应命中 304
		rec3 := httptest.NewRecorder()
		req3 := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req3.Header.Set("If-None-Match", `"other", W/`+etag)
		srv.ServeHTTP(rec3, req3)
		if rec3.Code != http.StatusNotModified {
			t.Fatalf("%s with weak If-None-Match expected 304, got %d", tc.path, rec3.Code)
		}
	}

	// 3. popup.html 变更时 /api/health 返回的 ui_hash 同步变化
	recHealth1 := httptest.NewRecorder()
	srv.ServeHTTP(recHealth1, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	var h1 struct {
		UIHash string `json:"ui_hash"`
	}
	_ = json.NewDecoder(recHealth1.Body).Decode(&h1)

	webFS["popup.html"] = &fstest.MapFile{Data: []byte(`<!doctype html><html><body>lite-popup-v2</body></html>`)}
	srv2 := New(Options{Store: store, Version: "test", WebFS: webFS})
	recHealth2 := httptest.NewRecorder()
	srv2.ServeHTTP(recHealth2, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	var h2 struct {
		UIHash string `json:"ui_hash"`
	}
	_ = json.NewDecoder(recHealth2.Body).Decode(&h2)
	if h1.UIHash == "" || h2.UIHash == "" || h1.UIHash == h2.UIHash {
		t.Fatalf("expected ui_hash to change when popup.html changes: h1=%q h2=%q", h1.UIHash, h2.UIHash)
	}
}

func containsSubstr(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
