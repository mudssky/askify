package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

func TestArtifactsAPI_EndToEnd(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dir})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	defer store.Close()

	blobs, err := blob.NewLocalStore(dir)
	if err != nil {
		t.Fatalf("NewLocalStore failed: %v", err)
	}

	srv := New(Options{
		Store: store,
		Blobs: blobs,
	})

	// 1. 先上传一个 HTML 文件到 BlobStore
	htmlContent := "<!doctype html><html><body><h1>Demo</h1></body></html>"
	uploadReq := httptest.NewRequest(http.MethodPost, "/api/blobs?kind=file&filename=demo.html", strings.NewReader(htmlContent))
	uploadReq.Header.Set("Content-Type", "text/html")
	uploadRec := httptest.NewRecorder()
	srv.ServeHTTP(uploadRec, uploadReq)
	if uploadRec.Code != http.StatusCreated && uploadRec.Code != http.StatusOK {
		t.Fatalf("upload blob failed: status=%d body=%s", uploadRec.Code, uploadRec.Body.String())
	}
	var uploadedMeta blob.Meta
	if err := json.Unmarshal(uploadRec.Body.Bytes(), &uploadedMeta); err != nil {
		t.Fatalf("decode blob meta: %v", err)
	}

	// 2. 通过 POST /api/artifacts 登记独立产物（不填 mime/size，验证服务端自动从 BlobStore 补全）
	createBody, _ := json.Marshal(map[string]any{
		"title":       "交互原型 Demo",
		"description": "自动补全 Blob 元信息测试",
		"ref_type":    "blob",
		"ref":         uploadedMeta.ID,
		"project":     "askify",
		"tags":        []string{"demo", "html"},
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/artifacts", bytes.NewReader(createBody))
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/artifacts status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		ID           string `json:"id"`
		Kind         string `json:"kind"`
		Filename     string `json:"filename"`
		Size         int64  `json:"size"`
		PreviewURL   string `json:"preview_url"`
		WorkbenchURL string `json:"workbench_url"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created artifact: %v", err)
	}
	if created.Kind != core.ArtifactKindHTML || created.Filename != "demo.html" || created.Size != int64(len(htmlContent)) {
		t.Fatalf("expected auto-enriched html blob metadata, got %+v", created)
	}
	if created.PreviewURL != "/api/blobs/"+uploadedMeta.ID {
		t.Fatalf("unexpected preview_url: %q", created.PreviewURL)
	}

	// 3. 在一条 Ask 中引用同一个 Blob，验证默认去重聚合与逐次展开
	_, err = store.CreateItem(core.CreateItemRequest{
		Kind:    core.KindAsk,
		Title:   "评审 Demo 页面",
		Project: "askify",
		Ask: &core.AskSpec{
			Attachments: []core.MediaAsset{
				{Kind: "html", Label: "Demo 附件", RefType: core.RefBlob, Ref: uploadedMeta.ID},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem failed: %v", err)
	}

	// 4. GET /api/artifacts (dedup=true)
	listReq := httptest.NewRequest(http.MethodGet, "/api/artifacts?kind=html&project=askify", nil)
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/artifacts status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	var listRes core.ArtifactListResult
	if err := json.Unmarshal(listRec.Body.Bytes(), &listRes); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if listRes.Total != 1 || len(listRes.Artifacts) != 1 {
		t.Fatalf("expected 1 dedup artifact, got total=%d len=%d", listRes.Total, len(listRes.Artifacts))
	}
	if listRes.Artifacts[0].ReferenceCount != 2 {
		t.Fatalf("expected reference_count=2, got %d", listRes.Artifacts[0].ReferenceCount)
	}

	// 5. GET /api/artifacts/{id}（支持 standalone ID 和 blob_id 定位）
	getReq := httptest.NewRequest(http.MethodGet, "/api/artifacts/"+uploadedMeta.ID, nil)
	getRec := httptest.NewRecorder()
	srv.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/artifacts/{blobId} status=%d body=%s", getRec.Code, getRec.Body.String())
	}

	// 6. PATCH /api/artifacts/{id} 切换置顶与标题
	patchBody := `{"title":"交互原型 Demo v2","pinned":true}`
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/artifacts/"+created.ID, strings.NewReader(patchBody))
	patchRec := httptest.NewRecorder()
	srv.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/artifacts/{id} status=%d body=%s", patchRec.Code, patchRec.Body.String())
	}

	// 7. DELETE /api/artifacts/{id}
	delReq := httptest.NewRequest(http.MethodDelete, "/api/artifacts/"+created.ID, nil)
	delRec := httptest.NewRecorder()
	srv.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/artifacts/{id} status=%d body=%s", delRec.Code, delRec.Body.String())
	}

	// 8. MCP askify_push_artifact & askify_list_artifacts
	mcpPush := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"askify_push_artifact","arguments":{"title":"内联设计笔记","ref_type":"inline","kind":"markdown","content":"# Hello","project":"askify"}}}`
	mcpRec := doMCPRequest(t, srv, "/mcp", mcpPush)
	if mcpRec.Code != http.StatusOK || strings.Contains(mcpRec.Body.String(), `"isError":true`) || !strings.Contains(mcpRec.Body.String(), `"内联设计笔记"`) {
		t.Fatalf("MCP push artifact failed: status=%d body=%s", mcpRec.Code, mcpRec.Body.String())
	}
}

func TestArtifactsAPI_LocalPathAndSnapshot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dir})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	defer store.Close()

	blobs, err := blob.NewLocalStore(dir)
	if err != nil {
		t.Fatalf("NewLocalStore failed: %v", err)
	}

	srv := New(Options{
		Store: store,
		Blobs: blobs,
	})

	// 准备一个本机 Markdown 文件
	localFile := filepath.Join(dir, "spec.md")
	content := "# Local Spec\nHello local path!"
	if err := os.WriteFile(localFile, []byte(content), 0o644); err != nil {
		t.Fatalf("write local file: %v", err)
	}

	// 1. 以 ref_type=path 创建独立产物（同机零拷贝直连）
	createBody, _ := json.Marshal(map[string]any{
		"title":    "本地规格文档",
		"ref_type": "path",
		"ref":      localFile,
		"project":  "askify",
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/artifacts", bytes.NewReader(createBody))
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/artifacts (path) status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		ID         string `json:"id"`
		RefType    string `json:"ref_type"`
		Kind       string `json:"kind"`
		Filename   string `json:"filename"`
		PreviewURL string `json:"preview_url"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.RefType != string(core.RefPath) || created.Filename != "spec.md" || created.Kind != core.ArtifactKindMarkdown {
		t.Fatalf("unexpected local path artifact: %+v", created)
	}
	if created.PreviewURL != "/api/artifacts/"+created.ID+"/raw" {
		t.Fatalf("unexpected preview_url: %q", created.PreviewURL)
	}

	// 2. GET /api/artifacts/{id}/raw 可读取本机文件内容
	rawReq := httptest.NewRequest(http.MethodGet, created.PreviewURL, nil)
	rawRec := httptest.NewRecorder()
	srv.ServeHTTP(rawRec, rawReq)
	if rawRec.Code != http.StatusOK || rawRec.Body.String() != content {
		t.Fatalf("GET raw failed: status=%d body=%q", rawRec.Code, rawRec.Body.String())
	}
	if rawRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected nosniff header")
	}

	// 3. 尝试为单文件资产附带子路径，必须被拒绝（403）
	badReq := httptest.NewRequest(http.MethodGet, created.PreviewURL+"/secret.txt", nil)
	badRec := httptest.NewRecorder()
	srv.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for subpath on file asset, got %d", badRec.Code)
	}

	// 4. POST /api/artifacts/{id}/snapshot 将本地引用转存为持久 Blob 快照
	snapReq := httptest.NewRequest(http.MethodPost, "/api/artifacts/"+created.ID+"/snapshot", nil)
	snapRec := httptest.NewRecorder()
	srv.ServeHTTP(snapRec, snapReq)
	if snapRec.Code != http.StatusOK {
		t.Fatalf("POST snapshot status=%d body=%s", snapRec.Code, snapRec.Body.String())
	}
	var snapped struct {
		RefType    string `json:"ref_type"`
		Ref        string `json:"ref"`
		PreviewURL string `json:"preview_url"`
	}
	if err := json.Unmarshal(snapRec.Body.Bytes(), &snapped); err != nil {
		t.Fatalf("decode snapshot resp: %v", err)
	}
	if snapped.RefType != string(core.RefBlob) || !strings.HasPrefix(snapped.Ref, "f-") {
		t.Fatalf("expected blob after snapshot, got %+v", snapped)
	}

	// 删除源文件后仍可通过 Blob URL 读取快照内容
	if err := os.Remove(localFile); err != nil {
		t.Fatalf("remove local file: %v", err)
	}
	blobReq := httptest.NewRequest(http.MethodGet, snapped.PreviewURL, nil)
	blobRec := httptest.NewRecorder()
	srv.ServeHTTP(blobRec, blobReq)
	if blobRec.Code != http.StatusOK || blobRec.Body.String() != content {
		t.Fatalf("blob snapshot unreadable after deleting source: status=%d body=%q", blobRec.Code, blobRec.Body.String())
	}

	// 5. 开启 AutoSnapshotLocalFiles 后，通过 MCP askify_push_artifact 推送 ref_type=path 自动转为 blob
	mode := store.GetMode()
	mode.AutoSnapshotLocalFiles = true
	if _, err := store.SetMode(mode); err != nil {
		t.Fatalf("SetMode failed: %v", err)
	}
	localFile2 := filepath.Join(dir, "auto.txt")
	if err := os.WriteFile(localFile2, []byte("auto snapshot ok"), 0o644); err != nil {
		t.Fatalf("write localFile2: %v", err)
	}
	mcpPayload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "askify_push_artifact",
			"arguments": map[string]any{
				"title":    "自动快照测试",
				"ref_type": "path",
				"ref":      localFile2,
			},
		},
	})
	mcpRec := doMCPRequest(t, srv, "/mcp", mcpPayload)
	if mcpRec.Code != http.StatusOK || !strings.Contains(mcpRec.Body.String(), `"ref_type":"blob"`) {
		t.Fatalf("expected auto-snapshot to convert path to blob via MCP, got status=%d body=%s", mcpRec.Code, mcpRec.Body.String())
	}
}

type countedBlobStore struct {
	blob.Store
	calls atomic.Int32
}

func (*countedBlobStore) Driver() string { return "s3" }
func (b *countedBlobStore) Stat(_ context.Context, id string) (*blob.Meta, error) {
	b.calls.Add(1)
	return &blob.Meta{ID: id, Kind: blob.KindFile, Filename: "missing.txt", ContentType: "text/plain", Size: 42}, nil
}

func TestArtifactMetadataRequests(t *testing.T) {
	t.Parallel()
	backend := &countedBlobStore{}
	srv := &Server{blobs: backend}
	var artifacts []*core.StandaloneArtifact
	for i := range 30 {
		id := strconv.Itoa(i)
		artifacts = append(artifacts, &core.StandaloneArtifact{ID: id, RefType: core.RefBlob, Ref: "f-" + id, Filename: "full.txt", Mime: "text/plain", Size: 1})
	}
	for _, id := range []string{"m1", "m2"} {
		artifacts = append(artifacts, &core.StandaloneArtifact{ID: id, RefType: core.RefBlob, Ref: "f-missing"})
	}
	for range 2 {
		result := core.BuildArtifactList(artifacts, nil, core.ArtifactFilter{Limit: 1, Query: "missing.txt"}, srv.artifactBlobResolver(t.Context()))
		if result.Total != 2 || len(result.Artifacts) != 1 || result.Artifacts[0].Size != 42 {
			t.Fatalf("incomplete metadata: %+v", result)
		}
	}
	if n := backend.calls.Load(); n != 1 {
		t.Fatalf("remote calls: got %d want 1", n)
	}
}
