package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

func newReadonlyShareTestServer(t *testing.T) (*Server, *core.Store, blob.Store, *workspace.Registry) {
	t.Helper()
	dir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dir})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	blobs, err := blob.NewLocalStore(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}
	wsReg, err := workspace.NewRegistryWithDB(filepath.Join(dir, "workspaces.db"), nil)
	if err != nil {
		t.Fatalf("NewRegistryWithDB: %v", err)
	}
	t.Cleanup(func() { _ = wsReg.Close() })

	srv := New(Options{
		Store:      store,
		Token:      "owner-secret-token",
		Blobs:      blobs,
		Workspaces: wsReg,
	})
	return srv, store, blobs, wsReg
}

func TestUniversalReadonlyArtifactCompareAndMediaIsolation(t *testing.T) {
	t.Parallel()
	srv, store, blobs, _ := newReadonlyShareTestServer(t)

	b1, err := blobs.PutFile(context.Background(), "proto-a.html", "text/html", bytes.NewReader([]byte("<h1>Proto A</h1>")), int64(len("<h1>Proto A</h1>")))
	if err != nil {
		t.Fatalf("PutFile 1: %v", err)
	}
	b2, err := blobs.PutFile(context.Background(), "proto-b.html", "text/html", bytes.NewReader([]byte("<h1>Proto B</h1>")), int64(len("<h1>Proto B</h1>")))
	if err != nil {
		t.Fatalf("PutFile 2: %v", err)
	}
	secretBlob, err := blobs.PutFile(context.Background(), "secret.txt", "text/plain", bytes.NewReader([]byte("TOP SECRET")), int64(len("TOP SECRET")))
	if err != nil {
		t.Fatalf("PutFile secret: %v", err)
	}

	artA, err := store.CreateArtifact(core.CreateArtifactRequest{
		Title:   "Proto A",
		Kind:    core.ArtifactKindHTML,
		RefType: core.RefBlob,
		Ref:     b1.ID,
		Host:    "private-host-01",
		Project: "secret-proj",
	})
	if err != nil {
		t.Fatalf("CreateArtifact A: %v", err)
	}
	artB, err := store.CreateArtifact(core.CreateArtifactRequest{
		Title:   "Proto B",
		Kind:    core.ArtifactKindHTML,
		RefType: core.RefBlob,
		Ref:     b2.ID,
	})
	if err != nil {
		t.Fatalf("CreateArtifact B: %v", err)
	}

	// 1. 创建单产物只读分享
	artShare := mustCreateShareViaHTTP(t, srv, map[string]any{
		"target_kind": "artifact",
		"target_id":   artA.ID,
	})

	// 公开读取不带主 Token，且不含 host/project 敏感字段
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/share/"+artShare.ShortCode, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) Chrome/131.0.0.0")
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET public artifact share status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "private-host-01") || strings.Contains(rec.Body.String(), "secret-proj") {
		t.Fatalf("public artifact share leaked private metadata: %s", rec.Body.String())
	}

	var artPayload publicSharePayload
	if err := json.Unmarshal(rec.Body.Bytes(), &artPayload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if artPayload.Artifact == nil || artPayload.Artifact.Title != "Proto A" || artPayload.Artifact.Media.URL == "" {
		t.Fatalf("unexpected artifact payload: %+v", artPayload)
	}
	if artPayload.Share.Shell != core.ShareShellFrameless {
		t.Fatalf("expected default artifact share shell frameless, got %q", artPayload.Share.Shell)
	}

	// 验证显式 slim 外壳与非法 shell 拒绝
	slimShare := mustCreateShareViaHTTP(t, srv, map[string]any{
		"target_kind": "artifact",
		"target_id":   artA.ID,
		"shell":       "slim",
	})
	slimRec := httptest.NewRecorder()
	srv.ServeHTTP(slimRec, httptest.NewRequest(http.MethodGet, "/api/share/"+slimShare.ShortCode, nil))
	var slimPayload publicSharePayload
	if err := json.Unmarshal(slimRec.Body.Bytes(), &slimPayload); err != nil {
		t.Fatalf("decode slim payload: %v", err)
	}
	if slimPayload.Share.Shell != core.ShareShellSlim {
		t.Fatalf("expected explicit slim shell, got %q", slimPayload.Share.Shell)
	}

	badShellReq := httptest.NewRequest(http.MethodPost, "/api/shares", strings.NewReader(`{"target_kind":"artifact","target_id":"`+artA.ID+`","shell":"invalid"}`))
	badShellReq.Header.Set("Authorization", "Bearer owner-secret-token")
	badShellReq.Header.Set("Content-Type", "application/json")
	badShellRec := httptest.NewRecorder()
	srv.ServeHTTP(badShellRec, badShellReq)
	if badShellRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid shell, got %d: %s", badShellRec.Code, badShellRec.Body.String())
	}

	// 受控媒体代理允许读 Proto A，严禁越权读 secretBlob 或 Proto B
	mediaRec := httptest.NewRecorder()
	srv.ServeHTTP(mediaRec, httptest.NewRequest(http.MethodGet, artPayload.Artifact.Media.URL, nil))
	if mediaRec.Code != http.StatusOK || !strings.Contains(mediaRec.Body.String(), "Proto A") {
		t.Fatalf("expected shared artifact media 200, got %d %s", mediaRec.Code, mediaRec.Body.String())
	}

	// 原地重推更新 Proto A 的内容后，同一个 /s/{code} 短链必须自动返回新内容并保留累计访问计数
	b1v2, err := blobs.PutFile(context.Background(), "a-v2.html", "text/html", strings.NewReader("<h1>Proto A v2</h1>"), 1024)
	if err != nil {
		t.Fatalf("PutFile b1v2: %v", err)
	}
	replaceBody, _ := json.Marshal(map[string]any{
		"ref_type": "blob",
		"ref":      b1v2.ID,
		"filename": "a-v2.html",
	})
	replaceReq := httptest.NewRequest(http.MethodPut, "/api/artifacts/"+artA.ID+"/content", bytes.NewReader(replaceBody))
	replaceReq.Header.Set("Authorization", "Bearer owner-secret-token")
	replaceReq.Header.Set("Content-Type", "application/json")
	replaceRec := httptest.NewRecorder()
	srv.ServeHTTP(replaceRec, replaceReq)
	if replaceRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/artifacts/{id}/content status=%d body=%s", replaceRec.Code, replaceRec.Body.String())
	}
	var replacedResp createArtifactResponse
	if err := json.Unmarshal(replaceRec.Body.Bytes(), &replacedResp); err != nil {
		t.Fatalf("decode replace resp: %v", err)
	}
	if replacedResp.ID != artA.ID || replacedResp.Revision != 2 || replacedResp.Ref != b1v2.ID {
		t.Fatalf("unexpected replaced artifact: %+v", replacedResp)
	}
	// 再次访问同一个 /s/{code}，确认无需重新生成分享链接即可拿到新内容且 PV 累计递增
	recAfter := httptest.NewRecorder()
	reqAfter := httptest.NewRequest(http.MethodGet, "/api/share/"+artShare.ShortCode, nil)
	reqAfter.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) Chrome/131.0.0.0")
	srv.ServeHTTP(recAfter, reqAfter)
	var payloadAfter publicSharePayload
	if err := json.Unmarshal(recAfter.Body.Bytes(), &payloadAfter); err != nil {
		t.Fatalf("decode payloadAfter: %v", err)
	}
	if payloadAfter.Share.VisitCount < 2 {
		t.Fatalf("expected share visit_count preserved & incremented (>=2), got %d", payloadAfter.Share.VisitCount)
	}
	mediaAfter := httptest.NewRecorder()
	srv.ServeHTTP(mediaAfter, httptest.NewRequest(http.MethodGet, payloadAfter.Artifact.Media.URL, nil))
	if mediaAfter.Code != http.StatusOK || !strings.Contains(mediaAfter.Body.String(), "Proto A v2") {
		t.Fatalf("expected updated shared artifact media v2, got %d %s", mediaAfter.Code, mediaAfter.Body.String())
	}

	leakRec := httptest.NewRecorder()
	srv.ServeHTTP(leakRec, httptest.NewRequest(http.MethodGet, "/api/share/"+artShare.ShortCode+"/media/"+secretBlob.ID, nil))
	if leakRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unshared blob, got %d", leakRec.Code)
	}

	// 2. 创建多方案对比快照分享
	cmpShare := mustCreateShareViaHTTP(t, srv, map[string]any{
		"target_kind":          "compare",
		"title":                "Warm vs Darkroom",
		"compare_artifact_ids": []string{artA.ID, artB.ID},
	})
	cmpRec := httptest.NewRecorder()
	srv.ServeHTTP(cmpRec, httptest.NewRequest(http.MethodGet, "/api/share/"+cmpShare.ShortCode, nil))
	if cmpRec.Code != http.StatusOK {
		t.Fatalf("GET compare share status=%d body=%s", cmpRec.Code, cmpRec.Body.String())
	}
	var cmpPayload publicSharePayload
	if err := json.Unmarshal(cmpRec.Body.Bytes(), &cmpPayload); err != nil {
		t.Fatalf("decode compare payload: %v", err)
	}
	if cmpPayload.Compare == nil || len(cmpPayload.Compare.Items) != 2 {
		t.Fatalf("expected 2 compare items, got %+v", cmpPayload.Compare)
	}
	// 对比快照允许访问 artA 与 artB，拒绝 secretBlob
	for _, it := range cmpPayload.Compare.Items {
		r := httptest.NewRecorder()
		srv.ServeHTTP(r, httptest.NewRequest(http.MethodGet, it.Media.URL, nil))
		if r.Code != http.StatusOK {
			t.Fatalf("expected 200 for compare item %s, got %d", it.ID, r.Code)
		}
	}
	cmpLeak := httptest.NewRecorder()
	srv.ServeHTTP(cmpLeak, httptest.NewRequest(http.MethodGet, "/api/share/"+cmpShare.ShortCode+"/media/"+secretBlob.ID, nil))
	if cmpLeak.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unshared blob in compare share, got %d", cmpLeak.Code)
	}
}

func TestHistoricalAskRecapTaskShareAndAnalyticsCenterAPI(t *testing.T) {
	t.Parallel()
	srv, store, _, wsReg := newReadonlyShareTestServer(t)

	// 创建内置工作区与任务 + 文档
	ws, err := wsReg.CreateBuiltinWorkspace(workspace.CreateBuiltinWorkspaceRequest{
		ID:   "demo-ws",
		Name: "Demo Builtin",
	})
	if err != nil {
		t.Fatalf("CreateBuiltinWorkspace: %v", err)
	}
	taskDetail, err := wsReg.CreateBuiltinTask(ws.ID, workspace.CreateBuiltinTaskRequest{
		Title:       "Launch v0.4",
		Description: "Public milestone summary",
		Status:      "in_progress",
	})
	if err != nil {
		t.Fatalf("CreateBuiltinTask: %v", err)
	}
	if _, err := wsReg.PutBuiltinTaskDoc(taskDetail.Task.ID, "prd.md", "PRD", "# Launch Spec"); err != nil {
		t.Fatalf("PutBuiltinTaskDoc: %v", err)
	}

	// 创建已结案历史 Ask 并绑定到该内置任务
	askItem, err := store.CreateItem(core.CreateItemRequest{
		Kind:  core.KindAsk,
		Title: "Choose chart style",
		Host:  "internal-box",
		TaskRef: &core.TaskRef{
			WorkspaceID: ws.ID,
			TaskID:      taskDetail.Task.ID,
		},
		Ask: &core.AskSpec{
			Options: []core.AskOption{
				{Key: "mag", Label: "Magazine Bars"},
				{Key: "tree", Label: "Branch Tree"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	if _, err := store.SubmitFeedback(askItem.ID, core.Feedback{
		Decision:   core.StatusAnswered,
		AnsweredBy: "human",
		Comment:    "Magazine bars are much cleaner.",
		Answers: map[string]core.QuestionAnswer{
			"q1": {Selected: []string{"mag"}},
		},
	}); err != nil {
		t.Fatalf("SubmitFeedback: %v", err)
	}

	// 1. 历史 Ask 自动默认 view 模式并带脱敏结案结论
	askShare := mustCreateShareViaHTTP(t, srv, map[string]any{
		"target_kind": "ask",
		"target_id":   askItem.ID,
	})
	if askShare.Mode != core.ShareModeView {
		t.Fatalf("expected historical ask share mode=view, got %s", askShare.Mode)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share/"+askShare.ShortCode, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET historical ask share status=%d", rec.Code)
	}
	var askPayload publicSharePayload
	if err := json.Unmarshal(rec.Body.Bytes(), &askPayload); err != nil {
		t.Fatalf("decode ask payload: %v", err)
	}
	if askPayload.Item == nil || askPayload.Item.Decision == nil || askPayload.Item.Decision.Comment != "Magazine bars are much cleaner." {
		t.Fatalf("expected decision recap on historical ask share, got %+v", askPayload.Item)
	}

	// 2. 任务决策流分享
	taskShare := mustCreateShareViaHTTP(t, srv, map[string]any{
		"target_kind": "task",
		"target_id":   taskDetail.Task.ID,
	})
	taskRec := httptest.NewRecorder()
	srv.ServeHTTP(taskRec, httptest.NewRequest(http.MethodGet, "/api/share/"+taskShare.ShortCode, nil))
	if taskRec.Code != http.StatusOK {
		t.Fatalf("GET task share status=%d body=%s", taskRec.Code, taskRec.Body.String())
	}
	var taskPayload publicSharePayload
	if err := json.Unmarshal(taskRec.Body.Bytes(), &taskPayload); err != nil {
		t.Fatalf("decode task payload: %v", err)
	}
	if taskPayload.Task == nil || len(taskPayload.Task.Docs) != 1 || len(taskPayload.Task.Asks) != 1 {
		t.Fatalf("expected 1 doc & 1 ask on task share, got %+v", taskPayload.Task)
	}

	// 3. 分享统计中心与续期/批量吊销接口必须受主 Token 保护
	unauthRec := httptest.NewRecorder()
	srv.ServeHTTP(unauthRec, httptest.NewRequest(http.MethodGet, "/api/shares", nil))
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token on /api/shares, got %d", unauthRec.Code)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/shares", nil)
	listReq.Header.Set("Authorization", "Bearer owner-secret-token")
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/shares status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Shares   []shareLinkWithURL        `json:"shares"`
		Overview *core.ShareCenterOverview `json:"overview"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode /api/shares: %v", err)
	}
	if len(listResp.Shares) != 2 || listResp.Overview == nil || listResp.Overview.TotalPV != 2 {
		t.Fatalf("unexpected share center response: shares=%d overview=%+v", len(listResp.Shares), listResp.Overview)
	}

	// 批量吊销
	batchBody, _ := json.Marshal(map[string]any{"ids": []string{askShare.ID, taskShare.ID}})
	batchReq := httptest.NewRequest(http.MethodPost, "/api/shares/batch-revoke", bytes.NewReader(batchBody))
	batchReq.Header.Set("Authorization", "Bearer owner-secret-token")
	batchRec := httptest.NewRecorder()
	srv.ServeHTTP(batchRec, batchReq)
	if batchRec.Code != http.StatusOK || !strings.Contains(batchRec.Body.String(), `"revoked_count":2`) {
		t.Fatalf("batch revoke failed: %d %s", batchRec.Code, batchRec.Body.String())
	}
}

func mustCreateShareViaHTTP(t *testing.T, srv *Server, payload map[string]any) shareLinkWithURL {
	t.Helper()
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/shares", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer owner-secret-token")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/shares failed status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out shareLinkWithURL
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode shareLinkWithURL: %v", err)
	}
	return out
}
