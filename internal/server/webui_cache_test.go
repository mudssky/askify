package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mudssky/askify/internal/core"
)

func TestWebUICacheHeadersAndETag304(t *testing.T) {
	t.Parallel()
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

func TestWebUIPrecompressedGzipAssets(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	origJS := `console.log("hello precompressed askify asset");`
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write([]byte(origJS)); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}

	webFS := fstest.MapFS{
		"index.html":           {Data: []byte(`<!doctype html><html><body>main-spa</body></html>`)},
		"assets/app-abc.js.gz": {Data: gzBuf.Bytes()},
	}
	srv := New(Options{Store: store, Version: "test", WebFS: webFS})

	// 1. 支持 gzip 的客户端：直接返回预压缩流并带 Content-Encoding: gzip 与 immutable 强缓存
	recGzip := httptest.NewRecorder()
	reqGzip := httptest.NewRequest(http.MethodGet, "/assets/app-abc.js", nil)
	reqGzip.Header.Set("Accept-Encoding", "br, gzip, deflate")
	srv.ServeHTTP(recGzip, reqGzip)
	if recGzip.Code != http.StatusOK {
		t.Fatalf("gzip request expected 200, got %d", recGzip.Code)
	}
	if got := recGzip.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := recGzip.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("Cache-Control = %q, want immutable", got)
	}
	if got := recGzip.Header().Get("Content-Type"); !strings.Contains(got, "javascript") {
		t.Fatalf("Content-Type = %q, want javascript", got)
	}
	if got := recGzip.Header().Get("Vary"); !strings.Contains(got, "Accept-Encoding") {
		t.Fatalf("Vary = %q, want Accept-Encoding", got)
	}
	gr, err := gzip.NewReader(bytes.NewReader(recGzip.Body.Bytes()))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	decompressed, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil || string(decompressed) != origJS {
		t.Fatalf("decompressed = %q (err=%v), want %q", string(decompressed), err, origJS)
	}

	// 2. 不支持 gzip 的客户端：服务端透明解压返回明文
	recPlain := httptest.NewRecorder()
	reqPlain := httptest.NewRequest(http.MethodGet, "/assets/app-abc.js", nil)
	srv.ServeHTTP(recPlain, reqPlain)
	if recPlain.Code != http.StatusOK {
		t.Fatalf("plain request expected 200, got %d", recPlain.Code)
	}
	if got := recPlain.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("plain Content-Encoding = %q, want empty", got)
	}
	if got := recPlain.Body.String(); got != origJS {
		t.Fatalf("plain body = %q, want %q", got, origJS)
	}

	// 3. Accept-Encoding: gzip;q=0 同样回落明文
	recQZero := httptest.NewRecorder()
	reqQZero := httptest.NewRequest(http.MethodGet, "/assets/app-abc.js", nil)
	reqQZero.Header.Set("Accept-Encoding", "gzip;q=0")
	srv.ServeHTTP(recQZero, reqQZero)
	if recQZero.Header().Get("Content-Encoding") != "" || recQZero.Body.String() != origJS {
		t.Fatalf("gzip;q=0 expected plain body, got encoding=%q body=%q", recQZero.Header().Get("Content-Encoding"), recQZero.Body.String())
	}

	// 4. HEAD 请求仅返回头信息、无响应体
	recHead := httptest.NewRecorder()
	reqHead := httptest.NewRequest(http.MethodHead, "/assets/app-abc.js", nil)
	reqHead.Header.Set("Accept-Encoding", "gzip")
	srv.ServeHTTP(recHead, reqHead)
	if recHead.Code != http.StatusOK || recHead.Body.Len() != 0 {
		t.Fatalf("HEAD expected 200 empty body, got code=%d len=%d", recHead.Code, recHead.Body.Len())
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
