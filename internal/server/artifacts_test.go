package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mudssky/agent-bench/internal/blob"
	"github.com/mudssky/agent-bench/internal/core"
)

func TestArtifactsAPI_EndToEnd(t *testing.T) {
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
		"project":     "agent-bench",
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
		Project: "agent-bench",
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
	listReq := httptest.NewRequest(http.MethodGet, "/api/artifacts?kind=html&project=agent-bench", nil)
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

	// 8. MCP agent_bench_push_artifact & agent_bench_list_artifacts
	mcpPush := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"agent_bench_push_artifact","arguments":{"title":"内联设计笔记","ref_type":"inline","kind":"markdown","content":"# Hello","project":"agent-bench"}}}`
	mcpReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(mcpPush))
	mcpRec := httptest.NewRecorder()
	srv.ServeHTTP(mcpRec, mcpReq)
	if mcpRec.Code != http.StatusOK || !strings.Contains(mcpRec.Body.String(), `"isError":false`) {
		t.Fatalf("MCP push artifact failed: status=%d body=%s", mcpRec.Code, mcpRec.Body.String())
	}
}
