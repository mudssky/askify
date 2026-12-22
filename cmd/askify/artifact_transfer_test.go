package main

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
	"github.com/mudssky/askify/internal/server"
)

type testAskifyInstance struct {
	store  *core.Store
	blobs  *blob.LocalStore
	server *httptest.Server
	token  string
}

func startTestAskifyInstance(t *testing.T, token string) *testAskifyInstance {
	t.Helper()
	dir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dir})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	blobs, err := blob.NewLocalStore(dir)
	if err != nil {
		t.Fatalf("NewLocalStore failed: %v", err)
	}
	var ts *httptest.Server
	srv := server.New(server.Options{
		Store: store,
		Blobs: blobs,
		Token: token,
	})
	ts = httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &testAskifyInstance{
		store:  store,
		blobs:  blobs,
		server: ts,
		token:  token,
	}
}

func TestCLIArtifactDownloadAndCrossInstanceCopy(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("ASKIFY_CONFIG_DIR", cfgDir)
	t.Setenv("ASKIFY_SERVER", "")
	t.Setenv("ASKIFY_TOKEN", "")
	t.Setenv("ASKIFY_PROFILE", "")

	home := startTestAskifyInstance(t, "home-secret-token")
	work := startTestAskifyInstance(t, "work-secret-token")

	// 写入共享多实例配置：默认激活 home，另登记 work（别名「公司」）
	cfg := core.DefaultConfig()
	cfg.Server = home.server.URL
	cfg.Token = home.token
	cfg.ActiveProfile = "home"
	cfg.Profiles = map[string]core.ServerProfile{
		"home": {Label: "家里", Server: home.server.URL, Token: home.token},
		"work": {Label: "公司", Server: work.server.URL, Token: work.token},
	}
	if err := core.SaveConfig(filepath.Join(cfgDir, "config.json"), cfg); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}

	// 在 home 实例准备 4 种产物：单文件 Blob、目录归档 Blob、inline Markdown、外部 URL
	fileMeta, err := home.blobs.PutFile(t.Context(), "architecture.html", "text/html", strings.NewReader("<h1>Home Explainer</h1>"), 1024*1024)
	if err != nil {
		t.Fatalf("PutFile failed: %v", err)
	}
	fileArt, err := home.store.CreateArtifact(core.CreateArtifactRequest{
		Title:       "架构讲解页",
		Description: "用于团队宣讲",
		Kind:        core.ArtifactKindHTML,
		RefType:     core.RefBlob,
		Ref:         fileMeta.ID,
		Filename:    "architecture.html",
		Project:     "askify",
		FolderPath:  "/explainers",
		Tags:        []string{"arch", "demo"},
	})
	if err != nil {
		t.Fatalf("CreateArtifact(file) failed: %v", err)
	}

	protoSrcDir := filepath.Join(t.TempDir(), "proto-app")
	if err := os.MkdirAll(filepath.Join(protoSrcDir, "assets"), 0o750); err != nil {
		t.Fatalf("mkdir protoSrcDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(protoSrcDir, "index.html"), []byte("<main>Multi-file Prototype</main>"), 0o600); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	if err := os.WriteFile(filepath.Join(protoSrcDir, "assets", "app.js"), []byte("window.ok=true;"), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	var tarBuf bytes.Buffer
	if _, _, err := blob.PackDirectoryTarGz(protoSrcDir, &tarBuf, 10*1024*1024); err != nil {
		t.Fatalf("PackDirectoryTarGz failed: %v", err)
	}
	archMeta, err := home.blobs.PutArchive(t.Context(), "proto-app", &tarBuf, 10*1024*1024)
	if err != nil {
		t.Fatalf("PutArchive failed: %v", err)
	}
	archArt, err := home.store.CreateArtifact(core.CreateArtifactRequest{
		Title:      "多文件原型包",
		Kind:       core.ArtifactKindHTML,
		RefType:    core.RefBlob,
		Ref:        archMeta.ID,
		Filename:   "proto-app",
		FolderPath: "/prototypes",
	})
	if err != nil {
		t.Fatalf("CreateArtifact(archive) failed: %v", err)
	}

	inlineArt, err := home.store.CreateArtifact(core.CreateArtifactRequest{
		Title:   "设计评审纪要",
		Kind:    core.ArtifactKindMarkdown,
		RefType: core.RefInline,
		Content: "# Review Notes\n\n- LGTM",
	})
	if err != nil {
		t.Fatalf("CreateArtifact(inline) failed: %v", err)
	}

	urlArt, err := home.store.CreateArtifact(core.CreateArtifactRequest{
		Title:   "Figma 设计稿",
		Kind:    core.ArtifactKindURL,
		RefType: core.RefURL,
		Ref:     "https://example.com/design/42",
	})
	if err != nil {
		t.Fatalf("CreateArtifact(url) failed: %v", err)
	}

	// 1. 测试 artifact download：单文件输出到指定目录（保留文件名）
	dlDir := t.TempDir()
	var out, errBuf bytes.Buffer
	if err := runCLI([]string{"artifact", "download", fileArt.ID, "-o", dlDir, "--json"}, cliIO{
		in: strings.NewReader(""), out: &out, err: &errBuf,
	}); err != nil {
		t.Fatalf("artifact download file failed: %v (stderr=%s)", err, errBuf.String())
	}
	var dlFileRes artifactDownloadResult
	if err := json.Unmarshal(out.Bytes(), &dlFileRes); err != nil {
		t.Fatalf("decode download json: %v (%s)", err, out.String())
	}
	if dlFileRes.IsArchive || dlFileRes.Extracted || dlFileRes.SHA256 == "" {
		t.Fatalf("unexpected file download result: %+v", dlFileRes)
	}
	gotFileBytes, err := os.ReadFile(filepath.Join(dlDir, "architecture.html"))
	if err != nil || string(gotFileBytes) != "<h1>Home Explainer</h1>" {
		t.Fatalf("downloaded file mismatch: content=%q err=%v", string(gotFileBytes), err)
	}

	// 2. 测试 artifact pull（别名）：目录归档默认安全解压到本地目录
	extractDir := filepath.Join(t.TempDir(), "unpacked-proto")
	out.Reset()
	errBuf.Reset()
	if err := runCLI([]string{"artifact", "pull", archArt.ID, "-o", extractDir, "--json"}, cliIO{
		in: strings.NewReader(""), out: &out, err: &errBuf,
	}); err != nil {
		t.Fatalf("artifact pull archive failed: %v (stderr=%s)", err, errBuf.String())
	}
	var dlArchRes artifactDownloadResult
	if err := json.Unmarshal(out.Bytes(), &dlArchRes); err != nil {
		t.Fatalf("decode archive download json: %v", err)
	}
	if !dlArchRes.IsArchive || !dlArchRes.Extracted || dlArchRes.Files != 2 {
		t.Fatalf("expected extracted archive with 2 files, got %+v", dlArchRes)
	}
	gotJS, err := os.ReadFile(filepath.Join(extractDir, "assets", "app.js"))
	if err != nil || string(gotJS) != "window.ok=true;" {
		t.Fatalf("extracted archive file mismatch: %q err=%v", string(gotJS), err)
	}

	// 3. 测试 artifact download --archive -o out.zip 保留 zip 归档包
	zipOut := filepath.Join(t.TempDir(), "proto.zip")
	out.Reset()
	errBuf.Reset()
	if err := runCLI([]string{"artifact", "download", archArt.ID, "--archive", "-o", zipOut}, cliIO{
		in: strings.NewReader(""), out: &out, err: &errBuf,
	}); err != nil {
		t.Fatalf("artifact download --archive zip failed: %v (stderr=%s)", err, errBuf.String())
	}
	zr, err := zip.OpenReader(zipOut)
	if err != nil {
		t.Fatalf("open downloaded zip: %v", err)
	}
	if len(zr.File) != 2 {
		t.Fatalf("expected 2 files in zip, got %d", len(zr.File))
	}
	_ = zr.Close()

	// 4. 测试 artifact copy --to 公司 --folder /demos --share readonly（跨实例定向复制 + 只读分享）
	out.Reset()
	errBuf.Reset()
	if err := runCLI([]string{"artifact", "copy", fileArt.ID, "--to", "公司", "--folder", "/demos", "--share", "readonly", "--json"}, cliIO{
		in: strings.NewReader(""), out: &out, err: &errBuf,
	}); err != nil {
		t.Fatalf("artifact copy file to 公司 failed: %v (stderr=%s)", err, errBuf.String())
	}
	var copyFileRes artifactCopyResultItem
	if err := json.Unmarshal(out.Bytes(), &copyFileRes); err != nil {
		t.Fatalf("decode copy file json: %v (%s)", err, out.String())
	}
	if copyFileRes.TargetID == "" || copyFileRes.ShareURL == "" {
		t.Fatalf("expected target_id and share_url, got %+v", copyFileRes)
	}
	workEntry, ok := work.store.GetArtifact(copyFileRes.TargetID, true, nil)
	if !ok {
		t.Fatalf("copied artifact %s not found on work instance", copyFileRes.TargetID)
	}
	if workEntry.Title != "架构讲解页" || workEntry.FolderPath != "demos" || len(workEntry.Tags) != 2 {
		t.Fatalf("copied metadata mismatch: %+v", workEntry)
	}
	rc, _, _, err := work.blobs.Open(t.Context(), workEntry.BlobID, "")
	if err != nil {
		t.Fatalf("open copied blob on work: %v", err)
	}
	copiedBytes, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(copiedBytes) != "<h1>Home Explainer</h1>" {
		t.Fatalf("copied blob content mismatch: %q", string(copiedBytes))
	}

	// 验证目标实例生成的只读分享页无需主 Token 即可访问
	shareTargetURL := copyFileRes.ShareURL
	if strings.HasPrefix(shareTargetURL, "/") {
		shareTargetURL = work.server.URL + shareTargetURL
	}
	shareReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, shareTargetURL, nil)
	if err != nil {
		t.Fatalf("build share request: %v", err)
	}
	shareHTTPResp, err := http.DefaultClient.Do(shareReq)
	if err != nil {
		t.Fatalf("GET target share URL failed: %v", err)
	}
	_ = shareHTTPResp.Body.Close()
	if shareHTTPResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on target share page %s, got %d", copyFileRes.ShareURL, shareHTTPResp.StatusCode)
	}

	// 5. 测试目录归档跨实例复制（无损 tar.gz 直传）
	out.Reset()
	errBuf.Reset()
	if err := runCLI([]string{"artifact", "copy", archArt.ID, "--to", "work", "--json"}, cliIO{
		in: strings.NewReader(""), out: &out, err: &errBuf,
	}); err != nil {
		t.Fatalf("artifact copy archive to work failed: %v (stderr=%s)", err, errBuf.String())
	}
	var copyArchRes artifactCopyResultItem
	if err := json.Unmarshal(out.Bytes(), &copyArchRes); err != nil {
		t.Fatalf("decode copy archive json: %v", err)
	}
	workArch, ok := work.store.GetArtifact(copyArchRes.TargetID, true, nil)
	if !ok || !strings.HasPrefix(workArch.BlobID, "d-") {
		t.Fatalf("expected copied archive blob on work, got %+v", workArch)
	}
	arcRC, _, _, err := work.blobs.Open(t.Context(), workArch.BlobID, "assets/app.js")
	if err != nil {
		t.Fatalf("open copied archive subfile on work: %v", err)
	}
	subBytes, _ := io.ReadAll(arcRC)
	_ = arcRC.Close()
	if string(subBytes) != "window.ok=true;" {
		t.Fatalf("copied archive subfile mismatch: %q", string(subBytes))
	}

	// 6. 测试批量复制 inline + URL（使用 cp 别名）
	out.Reset()
	errBuf.Reset()
	if err := runCLI([]string{"artifact", "cp", inlineArt.ID, urlArt.ID, "--to", "work", "--json"}, cliIO{
		in: strings.NewReader(""), out: &out, err: &errBuf,
	}); err != nil {
		t.Fatalf("artifact cp multi failed: %v (stderr=%s)", err, errBuf.String())
	}
	var multiRes struct {
		Count int                      `json:"count"`
		Items []artifactCopyResultItem `json:"items"`
	}
	if err := json.Unmarshal(out.Bytes(), &multiRes); err != nil {
		t.Fatalf("decode multi copy json: %v", err)
	}
	if multiRes.Count != 2 || len(multiRes.Items) != 2 {
		t.Fatalf("expected 2 copied items, got %+v", multiRes)
	}

	// 7. 安全边界：显式 --to <URL> 且未传 --to-token 时绝不泄漏默认 home Token（应返回 401）
	out.Reset()
	errBuf.Reset()
	err = runCLI([]string{"artifact", "copy", inlineArt.ID, "--to", work.server.URL}, cliIO{
		in: strings.NewReader(""), out: &out, err: &errBuf,
	})
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 when copying to explicit URL without --to-token, got err=%v", err)
	}
}
