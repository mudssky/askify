package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

func TestArtifactDownloadAndBlobDownload(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dir})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	defer func() { _ = store.Close() }()

	blobs, err := blob.NewLocalStore(dir)
	if err != nil {
		t.Fatalf("NewLocalStore failed: %v", err)
	}
	srv := New(Options{Store: store, Blobs: blobs})

	// 1. 单文件 Blob 产物下载 + HEAD + /api/blobs/{id}?download=1
	htmlContent := "<!doctype html><html><body><h1>Demo</h1></body></html>"
	fileMeta, err := blobs.PutFile(t.Context(), "explainer.html", "text/html; charset=utf-8", strings.NewReader(htmlContent), 1024*1024)
	if err != nil {
		t.Fatalf("PutFile failed: %v", err)
	}
	fileArt, err := store.CreateArtifact(core.CreateArtifactRequest{
		Title:    "架构讲解页",
		RefType:  core.RefBlob,
		Ref:      fileMeta.ID,
		Filename: "explainer.html",
		Mime:     "text/html",
	})
	if err != nil {
		t.Fatalf("CreateArtifact(file) failed: %v", err)
	}

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/artifacts/"+fileArt.ID+"/download", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("download file artifact status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != htmlContent {
		t.Fatalf("file content mismatch: got %q", rec.Body.String())
	}
	if got := rec.Header().Get(headerArtifactArchive); got != "false" {
		t.Fatalf("expected X-Askify-Artifact-Archive=false, got %q", got)
	}
	if disp := rec.Header().Get(headerContentDisposition); !strings.Contains(disp, "attachment") || !strings.Contains(disp, "explainer.html") {
		t.Fatalf("unexpected Content-Disposition: %q", disp)
	}

	headRec := httptest.NewRecorder()
	srv.ServeHTTP(headRec, httptest.NewRequest(http.MethodHead, "/api/artifacts/"+fileArt.ID+"/download", nil))
	if headRec.Code != http.StatusOK || headRec.Body.Len() != 0 {
		t.Fatalf("HEAD file download failed: status=%d bodyLen=%d", headRec.Code, headRec.Body.Len())
	}

	blobRec := httptest.NewRecorder()
	srv.ServeHTTP(blobRec, httptest.NewRequest(http.MethodGet, "/api/blobs/"+fileMeta.ID+"?download=1", nil))
	if blobRec.Code != http.StatusOK || !strings.Contains(blobRec.Header().Get(headerContentDisposition), "attachment") {
		t.Fatalf("blob ?download=1 failed: status=%d disp=%q", blobRec.Code, blobRec.Header().Get(headerContentDisposition))
	}

	// 2. 目录归档 Blob 产物下载（默认 zip + 显式 tar.gz + /api/blobs/{d-id}?download=1）
	protoDir := filepath.Join(dir, "proto-site")
	if err := os.MkdirAll(filepath.Join(protoDir, "assets"), 0o750); err != nil {
		t.Fatalf("mkdir protoDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(protoDir, "index.html"), []byte("<h1>Prototype</h1>"), 0o600); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	if err := os.WriteFile(filepath.Join(protoDir, "assets", "app.js"), []byte("console.log('ok')"), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	var tarBuf bytes.Buffer
	if _, _, err := blob.PackDirectoryTarGz(protoDir, &tarBuf, 10*1024*1024); err != nil {
		t.Fatalf("PackDirectoryTarGz: %v", err)
	}
	archMeta, err := blobs.PutArchive(t.Context(), "proto-site", &tarBuf, 10*1024*1024)
	if err != nil {
		t.Fatalf("PutArchive: %v", err)
	}
	archArt, err := store.CreateArtifact(core.CreateArtifactRequest{
		Title:    "多文件原型",
		RefType:  core.RefBlob,
		Ref:      archMeta.ID,
		Filename: "proto-site",
		Kind:     core.ArtifactKindHTML,
	})
	if err != nil {
		t.Fatalf("CreateArtifact(archive): %v", err)
	}

	zipRec := httptest.NewRecorder()
	srv.ServeHTTP(zipRec, httptest.NewRequest(http.MethodGet, "/api/artifacts/"+archArt.ID+"/download", nil))
	if zipRec.Code != http.StatusOK {
		t.Fatalf("download archive zip failed: status=%d body=%s", zipRec.Code, zipRec.Body.String())
	}
	if zipRec.Header().Get(headerArtifactArchive) != "true" || zipRec.Header().Get(headerArchiveFormat) != blob.ArchiveFormatZip {
		t.Fatalf("unexpected archive headers: archive=%q format=%q", zipRec.Header().Get(headerArtifactArchive), zipRec.Header().Get(headerArchiveFormat))
	}
	assertZipContainsFiles(t, zipRec.Body.Bytes(), map[string]string{
		"index.html":    "<h1>Prototype</h1>",
		"assets/app.js": "console.log('ok')",
	})

	tgzRec := httptest.NewRecorder()
	srv.ServeHTTP(tgzRec, httptest.NewRequest(http.MethodGet, "/api/artifacts/"+archArt.ID+"/download?format=tar.gz", nil))
	if tgzRec.Code != http.StatusOK {
		t.Fatalf("download archive tar.gz failed: status=%d body=%s", tgzRec.Code, tgzRec.Body.String())
	}
	if tgzRec.Header().Get(headerArchiveFormat) != blob.ArchiveFormatTarGz {
		t.Fatalf("expected format=tar.gz, got %q", tgzRec.Header().Get(headerArchiveFormat))
	}
	extractedDir := filepath.Join(t.TempDir(), "extracted")
	count, _, err := blob.ExtractTarGzToDir(bytes.NewReader(tgzRec.Body.Bytes()), extractedDir, 10*1024*1024)
	if err != nil || count != 2 {
		t.Fatalf("ExtractTarGzToDir failed: count=%d err=%v", count, err)
	}

	blobArchRec := httptest.NewRecorder()
	srv.ServeHTTP(blobArchRec, httptest.NewRequest(http.MethodGet, "/api/blobs/"+archMeta.ID+"?download=1", nil))
	if blobArchRec.Code != http.StatusOK {
		t.Fatalf("blob archive ?download=1 expected 200, got %d", blobArchRec.Code)
	}
	assertZipContainsFiles(t, blobArchRec.Body.Bytes(), map[string]string{
		"index.html": "<h1>Prototype</h1>",
	})

	// 3. 本地路径（单文件与目录）下载
	localFile := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(localFile, []byte("local-notes"), 0o600); err != nil {
		t.Fatalf("write localFile: %v", err)
	}
	pathFileArt, err := store.CreateArtifact(core.CreateArtifactRequest{
		Title:   "本地文本",
		RefType: core.RefPath,
		Ref:     localFile,
	})
	if err != nil {
		t.Fatalf("CreateArtifact(path file): %v", err)
	}
	pfRec := httptest.NewRecorder()
	srv.ServeHTTP(pfRec, httptest.NewRequest(http.MethodGet, "/api/artifacts/"+pathFileArt.ID+"/download", nil))
	if pfRec.Code != http.StatusOK || pfRec.Body.String() != "local-notes" {
		t.Fatalf("path file download failed: status=%d body=%q", pfRec.Code, pfRec.Body.String())
	}

	pathDirArt, err := store.CreateArtifact(core.CreateArtifactRequest{
		Title:   "本地原型目录",
		RefType: core.RefPath,
		Ref:     protoDir,
	})
	if err != nil {
		t.Fatalf("CreateArtifact(path dir): %v", err)
	}
	pdRec := httptest.NewRecorder()
	srv.ServeHTTP(pdRec, httptest.NewRequest(http.MethodGet, "/api/artifacts/"+pathDirArt.ID+"/download?format=zip", nil))
	if pdRec.Code != http.StatusOK || pdRec.Header().Get(headerArtifactArchive) != "true" {
		t.Fatalf("path dir download failed: status=%d", pdRec.Code)
	}
	assertZipContainsFiles(t, pdRec.Body.Bytes(), map[string]string{
		"index.html":    "<h1>Prototype</h1>",
		"assets/app.js": "console.log('ok')",
	})

	// 4. Inline Markdown 产物下载
	inlineArt, err := store.CreateArtifact(core.CreateArtifactRequest{
		Title:   "发布说明",
		Kind:    core.ArtifactKindMarkdown,
		RefType: core.RefInline,
		Content: "# Release\n\nAll good.",
	})
	if err != nil {
		t.Fatalf("CreateArtifact(inline): %v", err)
	}
	inRec := httptest.NewRecorder()
	srv.ServeHTTP(inRec, httptest.NewRequest(http.MethodGet, "/api/artifacts/"+inlineArt.ID+"/download", nil))
	if inRec.Code != http.StatusOK || inRec.Body.String() != "# Release\n\nAll good." {
		t.Fatalf("inline download failed: status=%d body=%q", inRec.Code, inRec.Body.String())
	}
	if disp := inRec.Header().Get(headerContentDisposition); !strings.Contains(disp, ".md") {
		t.Fatalf("expected .md attachment filename, got %q", disp)
	}

	// 5. 外部 URL 产物拒绝代理下载（返回 400）
	urlArt, err := store.CreateArtifact(core.CreateArtifactRequest{
		Title:   "外部文档",
		RefType: core.RefURL,
		Ref:     "https://example.com/spec",
	})
	if err != nil {
		t.Fatalf("CreateArtifact(url): %v", err)
	}
	urlRec := httptest.NewRecorder()
	srv.ServeHTTP(urlRec, httptest.NewRequest(http.MethodGet, "/api/artifacts/"+urlArt.ID+"/download", nil))
	if urlRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for URL artifact download, got %d (%s)", urlRec.Code, urlRec.Body.String())
	}

	// 6. 审阅条目投影产物（非 standalone）也可直接通过聚合 ID 下载
	reviewMeta, err := blobs.PutFile(t.Context(), "review-shot.png", "image/png", strings.NewReader("fakepngbytes"), 1024*1024)
	if err != nil {
		t.Fatalf("PutFile(review): %v", err)
	}
	_, err = store.CreateItem(core.CreateItemRequest{
		Kind:  core.KindVisual,
		Title: "页面视觉验收",
		Candidates: []core.Candidate{
			{
				ID:      "c1",
				Label:   "方案 A",
				RefType: core.RefBlob,
				Ref:     reviewMeta.ID,
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem failed: %v", err)
	}
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/api/artifacts?source_group=review", nil))
	if listRec.Code != http.StatusOK {
		t.Fatalf("list review artifacts failed: %d", listRec.Code)
	}
	var listRes core.ArtifactListResult
	if err := json.Unmarshal(listRec.Body.Bytes(), &listRes); err != nil {
		t.Fatalf("unmarshal artifact list: %v", err)
	}
	if len(listRes.Artifacts) == 0 {
		t.Fatalf("expected projected review artifact")
	}
	revDlRec := httptest.NewRecorder()
	srv.ServeHTTP(revDlRec, httptest.NewRequest(http.MethodGet, "/api/artifacts/"+listRes.Artifacts[0].ID+"/download", nil))
	if revDlRec.Code != http.StatusOK || revDlRec.Body.String() != "fakepngbytes" {
		t.Fatalf("projected review artifact download failed: status=%d body=%q", revDlRec.Code, revDlRec.Body.String())
	}
}

func assertZipContainsFiles(t *testing.T, data []byte, expected map[string]string) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open zip reader: %v", err)
	}
	got := make(map[string]string, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		raw, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read zip entry %s: %v", f.Name, err)
		}
		got[f.Name] = string(raw)
	}
	for name, want := range expected {
		if got[name] != want {
			t.Fatalf("zip entry %s mismatch: got %q want %q", name, got[name], want)
		}
	}
}
