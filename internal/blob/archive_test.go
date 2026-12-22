package blob

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLocalStoreArchiveExportZipTarGzAndExtract(t *testing.T) {
	ctx := context.Background()
	srcDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(srcDir, "assets"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "index.html"), []byte("<h1>Prototype</h1>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "assets", "app.js"), []byte("console.log('ok')"), 0o600); err != nil {
		t.Fatal(err)
	}

	var tarBuf bytes.Buffer
	if _, count, err := PackDirectoryTarGz(srcDir, &tarBuf, 10*1024*1024); err != nil || count != 2 {
		t.Fatalf("PackDirectoryTarGz failed: count=%d err=%v", count, err)
	}

	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	meta, err := store.PutArchive(ctx, "demo-proto", bytes.NewReader(tarBuf.Bytes()), 10*1024*1024)
	if err != nil {
		t.Fatalf("PutArchive failed: %v", err)
	}
	wantFiles := []string{"assets/app.js", "index.html"}
	if !slices.Equal(meta.Files, wantFiles) {
		t.Fatalf("meta.Files = %v, want %v", meta.Files, wantFiles)
	}

	// 验证存量归档（清空 meta.json 里的 files 字段）仍可通过遍历 files/ 列出全部条目。
	meta.Files = nil
	if err := writeMetaFile(filepath.Join(store.root, meta.ID, "meta.json"), meta); err != nil {
		t.Fatal(err)
	}
	listed, err := store.ListArchiveFiles(ctx, meta.ID)
	if err != nil {
		t.Fatalf("ListArchiveFiles fallback failed: %v", err)
	}
	if !slices.Equal(listed, wantFiles) {
		t.Fatalf("fallback listed = %v, want %v", listed, wantFiles)
	}

	// 验证导出 ZIP
	var zipBuf bytes.Buffer
	if err := ExportArchive(ctx, store, meta.ID, ArchiveFormatZip, &zipBuf); err != nil {
		t.Fatalf("ExportArchive zip failed: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBuf.Bytes()), int64(zipBuf.Len()))
	if err != nil {
		t.Fatalf("invalid zip output: %v", err)
	}
	var gotZipNames []string
	for _, f := range zr.File {
		gotZipNames = append(gotZipNames, f.Name)
	}
	slices.Sort(gotZipNames)
	if !slices.Equal(gotZipNames, wantFiles) {
		t.Fatalf("zip entries = %v, want %v", gotZipNames, wantFiles)
	}

	// 验证导出 TAR.GZ 并安全解压回磁盘
	var exportedTar bytes.Buffer
	if err := ExportArchive(ctx, store, meta.ID, ArchiveFormatTarGz, &exportedTar); err != nil {
		t.Fatalf("ExportArchive tar.gz failed: %v", err)
	}
	extractDir := filepath.Join(t.TempDir(), "out")
	fc, _, err := ExtractTarGzToDir(bytes.NewReader(exportedTar.Bytes()), extractDir, 10*1024*1024)
	if err != nil || fc != 2 {
		t.Fatalf("ExtractTarGzToDir failed: count=%d err=%v", fc, err)
	}
	gotHTML, err := os.ReadFile(filepath.Join(extractDir, "index.html"))
	if err != nil || string(gotHTML) != "<h1>Prototype</h1>" {
		t.Fatalf("extracted index.html mismatch: %q err=%v", string(gotHTML), err)
	}
	gotJS, err := os.ReadFile(filepath.Join(extractDir, "assets", "app.js"))
	if err != nil || string(gotJS) != "console.log('ok')" {
		t.Fatalf("extracted assets/app.js mismatch: %q err=%v", string(gotJS), err)
	}
}

func TestPackDirectoryZipFiltersNoise(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	_, count, err := PackDirectoryZip(dir, &buf, 1024*1024)
	if err != nil || count != 1 {
		t.Fatalf("PackDirectoryZip failed: count=%d err=%v", count, err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != "index.html" {
		t.Fatalf("unexpected zip entries: %+v", zr.File)
	}
}

func TestS3StoreListArchiveFilesFallbackViaListObjectsV2(t *testing.T) {
	ctx := context.Background()
	objects := map[string][]byte{}
	meta := Meta{
		ID:          "d-legacy1234567890abcdef12345678",
		Kind:        KindArchive,
		Filename:    "legacy-site",
		ContentType: "text/html; charset=utf-8",
		EntryFile:   "index.html",
	}
	metaRaw, _ := json.Marshal(meta)
	objects["askify/blobs/"+meta.ID+"/meta.json"] = metaRaw
	objects["askify/blobs/"+meta.ID+"/files/index.html"] = []byte("<html>legacy</html>")
	objects["askify/blobs/"+meta.ID+"/files/css/site.css"] = []byte("body{}")

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("list-type") == "2" {
			prefix := r.URL.Query().Get("prefix")
			var b strings.Builder
			b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><IsTruncated>false</IsTruncated>`)
			for k := range objects {
				if strings.HasPrefix(k, prefix) {
					b.WriteString("<Contents><Key>")
					b.WriteString(k)
					b.WriteString("</Key></Contents>")
				}
			}
			b.WriteString(`</ListBucketResult>`)
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, b.String())
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/bucket/")
		if data, ok := objects[key]; ok {
			_, _ = w.Write(data)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	store, err := NewS3Store(S3Options{
		Endpoint:       ts.URL,
		Region:         "us-east-1",
		Bucket:         "bucket",
		AccessKey:      "ak",
		SecretKey:      "sk",
		Prefix:         "askify",
		ForcePathStyle: true,
		Client:         ts.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	files, err := store.ListArchiveFiles(ctx, meta.ID)
	if err != nil {
		t.Fatalf("S3 ListArchiveFiles failed: %v", err)
	}
	want := []string{"css/site.css", "index.html"}
	if !slices.Equal(files, want) {
		t.Fatalf("S3 ListArchiveFiles = %v, want %v", files, want)
	}
	var zipBuf bytes.Buffer
	if err := ExportArchive(ctx, store, meta.ID, ArchiveFormatZip, &zipBuf); err != nil {
		t.Fatalf("S3 ExportArchive failed: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBuf.Bytes()), int64(zipBuf.Len()))
	if err != nil || len(zr.File) != 2 {
		t.Fatalf("unexpected S3 zip output: len=%d err=%v", len(zr.File), err)
	}
}
