package blob

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestLocalStoreFileArchiveAndSecurity(t *testing.T) {
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore failed: %v", err)
	}
	ctx := context.Background()

	// 1. 单文件上传、去重与大小限制
	meta1, err := store.PutFile(ctx, "shot.png", "", bytes.NewReader([]byte("PNG-CONTENT")), 1024)
	if err != nil {
		t.Fatalf("PutFile failed: %v", err)
	}
	meta2, err := store.PutFile(ctx, "shot.png", "", bytes.NewReader([]byte("PNG-CONTENT")), 1024)
	if err != nil || meta2.ID != meta1.ID {
		t.Fatalf("expected content-addressed dedup id %s, got %+v err=%v", meta1.ID, meta2, err)
	}
	if _, err := store.PutFile(ctx, "huge.bin", "", bytes.NewReader(make([]byte, 200)), 100); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge, got %v", err)
	}

	rc, ct, _, err := store.Open(ctx, meta1.ID, "")
	if err != nil {
		t.Fatalf("Open file failed: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "PNG-CONTENT" || ct != "image/png" {
		t.Fatalf("unexpected opened file: body=%q ct=%q", string(got), ct)
	}

	// 2. HTML 原型目录打包上传（自动忽略 .git / node_modules）
	srcDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(srcDir, "assets"), 0o755)
	_ = os.MkdirAll(filepath.Join(srcDir, "node_modules", "pkg"), 0o755)
	_ = os.WriteFile(filepath.Join(srcDir, "index.html"), []byte("<h1>Hi</h1>"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "assets", "app.js"), []byte("console.log(1)"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "node_modules", "pkg", "ignored.js"), []byte("NOPE"), 0o644)

	var tarBuf bytes.Buffer
	_, count, err := PackDirectoryTarGz(srcDir, &tarBuf, 1024*1024)
	if err != nil || count != 2 {
		t.Fatalf("PackDirectoryTarGz expected 2 files (skipping node_modules), got count=%d err=%v", count, err)
	}

	archMeta, err := store.PutArchive(ctx, "demo-proto", &tarBuf, 1024*1024)
	if err != nil {
		t.Fatalf("PutArchive failed: %v", err)
	}
	if archMeta.Kind != KindArchive || archMeta.EntryFile != "index.html" {
		t.Fatalf("unexpected archive meta: %+v", archMeta)
	}

	rc, _, _, err = store.Open(ctx, archMeta.ID, "assets/app.js")
	if err != nil {
		t.Fatalf("Open archive subfile failed: %v", err)
	}
	jsBytes, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(jsBytes) != "console.log(1)" {
		t.Fatalf("unexpected archive subfile content: %q", string(jsBytes))
	}

	// 3. 拒绝路径穿越与符号链接恶意 tar.gz
	malicious := buildCustomTarGz(t, []tar.Header{
		{Name: "../escape.txt", Mode: 0o644, Size: 4, Typeflag: tar.TypeReg},
	}, [][]byte{[]byte("EVIL")})
	if _, err := store.PutArchive(ctx, "evil", bytes.NewReader(malicious), 1024*1024); !errors.Is(err, ErrInvalidBlob) {
		t.Fatalf("expected zip-slip rejection, got %v", err)
	}

	symTar := buildCustomTarGz(t, []tar.Header{
		{Name: "link.txt", Mode: 0o777, Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
	}, [][]byte{nil})
	if _, err := store.PutArchive(ctx, "sym", bytes.NewReader(symTar), 1024*1024); !errors.Is(err, ErrInvalidBlob) {
		t.Fatalf("expected symlink rejection, got %v", err)
	}
}

func TestS3StoreWithMockRustFS(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	types := map[string]string{}

	mockS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		isHeaderSigned := strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=rustfs-ak/") && r.Header.Get("X-Amz-Date") != ""
		isQuerySigned := r.URL.Query().Get("X-Amz-Algorithm") == "AWS4-HMAC-SHA256" &&
			strings.HasPrefix(r.URL.Query().Get("X-Amz-Credential"), "rustfs-ak/") &&
			r.URL.Query().Get("X-Amz-Signature") != ""
		if !isHeaderSigned && !isQuerySigned {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/")
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			objects[key] = body
			types[key] = r.Header.Get("Content-Type")
			w.WriteHeader(http.StatusOK)
		case http.MethodHead:
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", string(rune(0)))
			w.Header().Del("Content-Length")
			w.WriteHeader(http.StatusOK)
			_ = data
		case http.MethodGet:
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if ct := types[key]; ct != "" {
				w.Header().Set("Content-Type", ct)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer mockS3.Close()

	store, err := NewS3Store(S3Options{
		Endpoint:       mockS3.URL,
		Region:         "us-east-1",
		Bucket:         "askify-bucket",
		AccessKey:      "rustfs-ak",
		SecretKey:      "rustfs-sk",
		Prefix:         "bench",
		ForcePathStyle: true,
		DirectUpload:   true,
	})
	if err != nil {
		t.Fatalf("NewS3Store failed: %v", err)
	}

	ctx := context.Background()
	meta, err := store.PutFile(ctx, "preview.png", "", bytes.NewReader([]byte("S3-IMG")), 1024)
	if err != nil {
		t.Fatalf("S3 PutFile failed: %v", err)
	}
	rc, ct, _, err := store.Open(ctx, meta.ID, "")
	if err != nil {
		t.Fatalf("S3 Open failed: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "S3-IMG" || ct != "image/png" {
		t.Fatalf("unexpected S3 object: body=%q ct=%q", string(got), ct)
	}

	// 验证目录归档写入 S3 后可按子路径读取
	srcDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(srcDir, "index.html"), []byte("<div>S3 Proto</div>"), 0o644)
	var buf bytes.Buffer
	if _, _, err := PackDirectoryTarGz(srcDir, &buf, 1024*1024); err != nil {
		t.Fatalf("PackDirectoryTarGz failed: %v", err)
	}
	archMeta, err := store.PutArchive(ctx, "s3-proto", &buf, 1024*1024)
	if err != nil {
		t.Fatalf("S3 PutArchive failed: %v", err)
	}
	rc, _, _, err = store.Open(ctx, archMeta.ID, "")
	if err != nil {
		t.Fatalf("S3 Open archive index failed: %v", err)
	}
	html, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(html) != "<div>S3 Proto</div>" {
		t.Fatalf("unexpected s3 archive index: %q", string(html))
	}

	// 验证 Presigned PUT URL 直传 RustFS + CompleteFileUpload 登记
	directID, err := FileBlobIDFromSHA256("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("FileBlobIDFromSHA256 failed: %v", err)
	}
	presign, err := store.PresignPutFile(directID, "image/png", 300)
	if err != nil {
		t.Fatalf("PresignPutFile failed: %v", err)
	}
	putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, presign.UploadURL, bytes.NewReader([]byte("DIRECT-PUT-BYTES")))
	if err != nil {
		t.Fatalf("build direct put req failed: %v", err)
	}
	for k, v := range presign.Headers {
		putReq.Header.Set(k, v)
	}
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil || putResp.StatusCode != http.StatusOK {
		t.Fatalf("direct put failed: err=%v resp=%v", err, putResp)
	}
	_ = putResp.Body.Close()

	completed, err := store.CompleteFileUpload(ctx, &Meta{
		ID:          directID,
		Filename:    "direct.png",
		ContentType: "image/png",
		Size:        int64(len("DIRECT-PUT-BYTES")),
	})
	if err != nil || completed.ID != directID {
		t.Fatalf("CompleteFileUpload failed: meta=%+v err=%v", completed, err)
	}
	rc, ct, _, err = store.Open(ctx, directID, "")
	if err != nil {
		t.Fatalf("open direct-uploaded blob failed: %v", err)
	}
	directGot, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(directGot) != "DIRECT-PUT-BYTES" || ct != "image/png" {
		t.Fatalf("unexpected direct blob content: %q ct=%q", string(directGot), ct)
	}
}

func buildCustomTarGz(t *testing.T, headers []tar.Header, payloads [][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	for i, h := range headers {
		hdr := h
		if err := tw.WriteHeader(&hdr); err != nil {
			t.Fatalf("write tar header: %v", err)
		}
		if len(payloads[i]) > 0 {
			if _, err := tw.Write(payloads[i]); err != nil {
				t.Fatalf("write tar payload: %v", err)
			}
		}
	}
	_ = tw.Close()
	_ = gzw.Close()
	return buf.Bytes()
}

func TestLocalStoreRepairsInterruptedPayload(t *testing.T) {
	root := t.TempDir()
	store, err := NewLocalStore(root)
	if err != nil {
		t.Fatal(err)
	}
	const content = "complete payload"
	put := func() (*Meta, error) {
		return store.PutFile(t.Context(), "note.txt", "text/plain", strings.NewReader(content), 1024)
	}
	meta, err := put()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, meta.ID, "payload")
	for _, bad := range []string{"short", strings.Repeat("x", len(content))} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				if m, err := put(); err != nil || m.ID != meta.ID {
					t.Errorf("retry: %v", err)
				}
			})
		}
		wg.Wait()
		if got, err := os.ReadFile(path); err != nil || string(got) != content {
			t.Fatalf("payload %q: %v", got, err)
		}
		if _, err := store.Stat(t.Context(), meta.ID); err != nil {
			t.Fatal(err)
		}
		if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 2 {
			t.Fatalf("unexpected directory contents: %v %v", files, err)
		}
	}
}
