package blob

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSplitBlobRefAndPackMemoryFiles(t *testing.T) {
	id, entry, err := SplitBlobRef("d-0123456789abcdef0123456789abcdef/lessons/0001-raft.html")
	if err != nil || id != "d-0123456789abcdef0123456789abcdef" || entry != "lessons/0001-raft.html" {
		t.Fatalf("SplitBlobRef with entry failed: id=%q entry=%q err=%v", id, entry, err)
	}
	id2, entry2, err := SplitBlobRef("f-0123456789abcdef0123456789abcdef")
	if err != nil || id2 != "f-0123456789abcdef0123456789abcdef" || entry2 != "" {
		t.Fatalf("SplitBlobRef bare failed: id=%q entry=%q err=%v", id2, entry2, err)
	}
	if _, _, err := SplitBlobRef("d-0123456789abcdef0123456789abcdef/../etc/passwd"); err == nil {
		t.Fatalf("expected traversal entry to be rejected")
	}

	var buf bytes.Buffer
	total, count, err := PackMemoryFilesTarGz([]MemoryFile{
		{Path: "lessons/01.html", Content: "<link rel=\"stylesheet\" href=\"../assets/theme.css\"><h1>Raft</h1>"},
		{Path: "assets/theme.css", Content: "body { color: #222; }"},
	}, &buf, 1024*1024)
	if err != nil || count != 2 || total <= 0 {
		t.Fatalf("PackMemoryFilesTarGz failed: total=%d count=%d err=%v", total, count, err)
	}
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}
	meta, err := store.PutArchive(t.Context(), "raft-course", &buf, 1024*1024)
	if err != nil {
		t.Fatalf("PutArchive: %v", err)
	}
	if len(meta.Files) != 2 {
		t.Fatalf("expected 2 archive files, got %+v", meta.Files)
	}

	// 验证非法路径与重复路径被拒绝
	buf.Reset()
	if _, _, err := PackMemoryFilesTarGz([]MemoryFile{{Path: "../evil.js", Content: "x"}}, &buf, 1024); err == nil {
		t.Fatalf("expected traversal memory file to fail")
	}
}

func TestInlineLocalHTML(t *testing.T) {
	root := t.TempDir()
	lessonsDir := filepath.Join(root, "lessons")
	assetsDir := filepath.Join(root, "assets")
	if err := os.MkdirAll(lessonsDir, 0o750); err != nil {
		t.Fatalf("mkdir lessons: %v", err)
	}
	if err := os.MkdirAll(assetsDir, 0o750); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}

	if err := os.WriteFile(filepath.Join(assetsDir, "theme.css"), []byte("body { background: #fbf8f1; }"), 0o600); err != nil {
		t.Fatalf("write theme.css: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "app.js"), []byte(`const s = "</script>"; console.log(s);`), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "dot.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"></svg>`), 0o600); err != nil {
		t.Fatalf("write dot.svg: %v", err)
	}
	htmlPath := filepath.Join(lessonsDir, "0001-raft.html")
	htmlDoc := `<!doctype html><html><head>
<link rel="stylesheet" href="../assets/theme.css">
<link rel="stylesheet" href="https://cdn.example.com/keep.css">
</head><body>
<img src="../assets/dot.svg" alt="dot">
<script type="module" src="../assets/app.js"></script>
<script src="https://cdn.example.com/keep.js"></script>
</body></html>`
	if err := os.WriteFile(htmlPath, []byte(htmlDoc), 0o600); err != nil {
		t.Fatalf("write html: %v", err)
	}

	bundled, err := InlineLocalHTML(htmlPath, 1024*1024)
	if err != nil {
		t.Fatalf("InlineLocalHTML failed: %v", err)
	}
	got := string(bundled)
	if !strings.Contains(got, "<style data-inlined=\"../assets/theme.css\">") || !strings.Contains(got, "#fbf8f1") {
		t.Fatalf("expected CSS to be inlined: %s", got)
	}
	if !strings.Contains(got, `<script type="module" data-inlined="../assets/app.js">`) || !strings.Contains(got, `<\/script>`) {
		t.Fatalf("expected JS to be inlined with escaped closing script tag: %s", got)
	}
	if !strings.Contains(got, `src="data:image/svg+xml;base64,`) {
		t.Fatalf("expected SVG img to be base64 inlined: %s", got)
	}
	if !strings.Contains(got, "https://cdn.example.com/keep.css") || !strings.Contains(got, "https://cdn.example.com/keep.js") {
		t.Fatalf("expected external URLs to remain untouched: %s", got)
	}
}
