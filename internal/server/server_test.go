package server

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

func newTestServer(t *testing.T, token string) (*Server, *core.Store) {
	t.Helper()
	dataDir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	blobs, err := blob.NewLocalStore(filepath.Join(dataDir, "blobs"))
	if err != nil {
		t.Fatalf("NewLocalStore failed: %v", err)
	}
	webFS := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><html><body>askify-ui</body></html>")},
		"app.js":     {Data: []byte("console.log('ok');")},
	}
	srv := New(Options{
		Store:   store,
		Blobs:   blobs,
		Token:   token,
		Version: "0.1.0-test",
		WebFS:   webFS,
	})
	return srv, store
}

func TestIsLoopbackListen(t *testing.T) {
	t.Parallel()
	cases := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:4173", true},
		{"localhost:4173", true},
		{"[::1]:4173", true},
		{"0.0.0.0:4173", false},
		{":4173", false},
		{"198.51.100.10:4173", false},
	}
	for _, tc := range cases {
		if got := IsLoopbackListen(tc.addr); got != tc.want {
			t.Errorf("IsLoopbackListen(%q) = %v, want %v", tc.addr, got, tc.want)
		}
	}
}

func TestAuthTokenCookieFlowAndBearer(t *testing.T) {
	t.Parallel()
	const secret = "test-secret-token-123456"
	srv, _ := newTestServer(t, secret)
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// 1. /api/health 免鉴权放行
	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatalf("health failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on health, got %d", resp.StatusCode)
	}

	// 2. 未携带凭据调用 /api/items 必须 401
	resp, err = http.Get(ts.URL + "/api/items")
	if err != nil {
		t.Fatalf("unauth items failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// 3. 浏览器首次带 ?token=... 访问 -> 种 HttpOnly + SameSite=Lax Cookie 且 302 剥离 token 参数
	noRedirectClient := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err = noRedirectClient.Get(ts.URL + "/?item=ask-1&token=" + secret)
	if err != nil {
		t.Fatalf("query token request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 redirect on query token, got %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if loc != "/?item=ask-1" {
		t.Fatalf("expected stripped redirect location /?item=ask-1, got %q", loc)
	}
	cookies := resp.Cookies()
	if len(cookies) == 0 || cookies[0].Name != authCookieName || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("expected HttpOnly SameSite=Lax cookie, got %+v", cookies)
	}

	// 4. 携带 Cookie 访问 API 成功
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/items", nil)
	req.AddCookie(cookies[0])
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("cookie request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with session cookie, got %d", resp.StatusCode)
	}

	// 5. 携带 Bearer Token 访问 API 成功
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/items", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("bearer request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with bearer token, got %d", resp.StatusCode)
	}
}

func TestSafeAssetProxyBlocksTraversalAndSymlinkEscape(t *testing.T) {
	t.Parallel()
	srv, store := newTestServer(t, "")
	ts := httptest.NewServer(srv)
	defer ts.Close()

	baseDir := t.TempDir()
	protoDir := filepath.Join(baseDir, "proto")
	if err := os.MkdirAll(filepath.Join(protoDir, "assets"), 0o755); err != nil {
		t.Fatalf("mkdir proto failed: %v", err)
	}
	outsideFile := filepath.Join(baseDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("TOP-SECRET"), 0o600); err != nil {
		t.Fatalf("write outside file failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(protoDir, "index.html"), []byte("<h1>Prototype OK</h1>"), 0o644); err != nil {
		t.Fatalf("write index failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(protoDir, "assets", "app.js"), []byte("window.ok = true;"), 0o644); err != nil {
		t.Fatalf("write app.js failed: %v", err)
	}
	// 在合法目录中放置一个指向目录外 secret.txt 的符号链接，模拟符号链接逃逸攻击。
	if err := os.Symlink(outsideFile, filepath.Join(protoDir, "escape.txt")); err != nil {
		t.Fatalf("create symlink failed: %v", err)
	}

	singleImg := filepath.Join(baseDir, "shot.png")
	if err := os.WriteFile(singleImg, []byte("PNGDATA"), 0o644); err != nil {
		t.Fatalf("write singleImg failed: %v", err)
	}

	item, err := store.CreateItem(core.CreateItemRequest{
		Kind:  core.KindPrototype,
		Title: "安全资源代理测试",
		Candidates: []core.Candidate{
			{ID: "dir", Label: "目录原型", RefType: core.RefPath, Ref: protoDir},
			{ID: "img", Label: "单文件截图", RefType: core.RefPath, Ref: singleImg},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem failed: %v", err)
	}

	dirAssetID := item.Candidates[0].AssetID
	fileAssetID := item.Candidates[1].AssetID

	// 1. 合法目录入口（自动补齐斜杠并读取 index.html）
	resp, err := http.Get(ts.URL + "/api/assets/" + item.ID + "/" + dirAssetID)
	if err != nil {
		t.Fatalf("get dir asset failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Prototype OK") {
		t.Fatalf("expected dir index.html 200, got status=%d body=%q", resp.StatusCode, string(body))
	}

	// 2. 合法子资源访问
	resp, err = http.Get(ts.URL + "/api/assets/" + item.ID + "/" + dirAssetID + "/assets/app.js")
	if err != nil {
		t.Fatalf("get sub asset failed: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "window.ok") {
		t.Fatalf("expected sub asset 200, got status=%d body=%q", resp.StatusCode, string(body))
	}

	// 3. 符号链接逃逸必须被拒绝（403）
	resp, err = http.Get(ts.URL + "/api/assets/" + item.ID + "/" + dirAssetID + "/escape.txt")
	if err != nil {
		t.Fatalf("symlink request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on symlink escape, got %d", resp.StatusCode)
	}

	// 4. 路径穿越必须被拒绝（测试直接调用 resolveSafeAssetPath 以绕过 http.ServeMux 路径规范化）
	if _, _, status, err := resolveSafeAssetPath(protoDir, "../secret.txt"); err == nil || status != http.StatusForbidden {
		t.Fatalf("expected path traversal rejection 403, got status=%d err=%v", status, err)
	}

	// 5. 单文件资产合法读取 & 拒绝附带子路径
	resp, err = http.Get(ts.URL + "/api/assets/" + item.ID + "/" + fileAssetID)
	if err != nil {
		t.Fatalf("get file asset failed: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "PNGDATA" {
		t.Fatalf("expected file asset 200 PNGDATA, got status=%d body=%q", resp.StatusCode, string(body))
	}
	resp, err = http.Get(ts.URL + "/api/assets/" + item.ID + "/" + fileAssetID + "/extra")
	if err != nil {
		t.Fatalf("get file subpath failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for file asset subpath, got %d", resp.StatusCode)
	}

	// 6. 未登记的 assetId 返回 404
	resp, err = http.Get(ts.URL + "/api/assets/" + item.ID + "/unknown")
	if err != nil {
		t.Fatalf("get unknown asset failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unregistered asset, got %d", resp.StatusCode)
	}
}

func TestSSERealtimeAndWaitEndpoint(t *testing.T) {
	t.Parallel()
	srv, _ := newTestServer(t, "")
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// 连接 SSE
	sseResp, err := http.Get(ts.URL + "/api/events")
	if err != nil {
		t.Fatalf("connect SSE failed: %v", err)
	}
	defer sseResp.Body.Close()

	lineCh := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			lineCh <- sc.Text()
		}
	}()

	// 创建一条 pending ask
	createBody := `{"kind":"ask","title":"确认部署方案？","ask":{"options":[{"key":"a","label":"方案 A","recommended":true}]}}`
	resp, err := http.Post(ts.URL+"/api/items", "application/json", strings.NewReader(createBody))
	if err != nil {
		t.Fatalf("POST /api/items failed: %v", err)
	}
	var created core.Item
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode created failed: %v", err)
	}
	_ = resp.Body.Close()

	// 验证 SSE 收到 item.created
	gotCreatedEvent := false
	deadline := time.After(2 * time.Second)
	for !gotCreatedEvent {
		select {
		case line := <-lineCh:
			if strings.Contains(line, "event: item.created") {
				gotCreatedEvent = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for SSE item.created")
		}
	}

	// 启动 /wait 长连接，并在另一协程提交反馈
	waitDone := make(chan core.Item, 1)
	go func() {
		wResp, wErr := http.Get(ts.URL + "/api/items/" + created.ID + "/wait?timeout=5s")
		if wErr != nil {
			return
		}
		defer wResp.Body.Close()
		var doneItem core.Item
		if json.NewDecoder(wResp.Body).Decode(&doneItem) == nil {
			waitDone <- doneItem
		}
	}()

	time.Sleep(40 * time.Millisecond)
	fbResp, err := http.Post(
		ts.URL+"/api/items/"+created.ID+"/feedback",
		"application/json",
		strings.NewReader(`{"decision":"answered","answers":{"q1":{"selected":["a"],"note":"就按方案 A"}},"comment":"就按方案 A"}`),
	)
	if err != nil || fbResp.StatusCode != http.StatusOK {
		t.Fatalf("submit feedback failed: err=%v status=%v", err, fbResp)
	}
	_ = fbResp.Body.Close()

	select {
	case done := <-waitDone:
		if done.Status != core.StatusAnswered || done.Feedback == nil || done.Feedback.Comment != "就按方案 A" {
			t.Fatalf("unexpected waited result: %+v", done)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for /wait response")
	}
}

func TestMCPEndpointEndToEnd(t *testing.T) {
	t.Parallel()
	srv, _ := newTestServer(t, "")
	ts := httptest.NewServer(srv)
	defer ts.Close()

	callMCP := func(payload map[string]any) testJSONRPCResponse {
		t.Helper()
		raw, _ := json.Marshal(payload)
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("new POST /mcp request failed: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /mcp failed: %v", err)
		}
		defer resp.Body.Close()
		var out testJSONRPCResponse
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode mcp response failed: %v", err)
		}
		return out
	}

	// 1. initialize
	initResp := callMCP(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "test-client", "version": "1.0.0"},
		},
	})
	if initResp.Error != nil {
		t.Fatalf("initialize error: %+v", initResp.Error)
	}

	// 2. tools/list
	listResp := callMCP(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	if listResp.Error != nil {
		t.Fatalf("tools/list error: %+v", listResp.Error)
	}

	// 3. tools/call askify_ask (wait=false)
	askResp := callMCP(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "askify_ask",
			"arguments": map[string]any{
				"question": "是否合并重构分支？",
				"project":  "demo",
				"wait":     false,
			},
		},
	})
	if askResp.Error != nil {
		t.Fatalf("askify_ask error: %+v", askResp.Error)
	}
	resMap := askResp.Result.(map[string]any)
	itemMap := resMap["structuredContent"].(map[string]any)
	itemID := itemMap["id"].(string)

	// 4. tools/call askify_reply (主 Agent 代答)
	replyResp := callMCP(map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "askify_reply",
			"arguments": map[string]any{
				"id":       itemID,
				"decision": "answered",
				"comment":  "已核验单测全绿，允许合并",
				"by":       "agent:supervisor",
			},
		},
	})
	if replyResp.Error != nil {
		t.Fatalf("askify_reply error: %+v", replyResp.Error)
	}
	replyMap := replyResp.Result.(map[string]any)["structuredContent"].(map[string]any)
	if replyMap["status"] != "answered" {
		t.Fatalf("expected answered after mcp reply, got %+v", replyMap)
	}
}

func TestBlobEndpointsAndSearchAPI(t *testing.T) {
	t.Parallel()
	srv, _ := newTestServer(t, "")
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// 1. presign 在 local 模式下应返回 strategy="server"
	payload := []byte("HELLO-PNG-DATA")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	presignBody, _ := json.Marshal(map[string]any{
		"sha256":   hexSum,
		"filename": "hello.png",
		"size":     len(payload),
	})
	pResp, err := http.Post(ts.URL+"/api/blobs/presign", "application/json", bytes.NewReader(presignBody))
	if err != nil || pResp.StatusCode != http.StatusOK {
		t.Fatalf("presign failed: err=%v resp=%v", err, pResp)
	}
	var pOut presignResponse
	_ = json.NewDecoder(pResp.Body).Decode(&pOut)
	_ = pResp.Body.Close()
	if pOut.Strategy != "server" {
		t.Fatalf("expected local strategy=server, got %+v", pOut)
	}

	// 2. 上传单文件到 /api/blobs
	uResp, err := http.Post(ts.URL+"/api/blobs?kind=file&filename=hello.png", "image/png", bytes.NewReader(payload))
	if err != nil || uResp.StatusCode != http.StatusCreated {
		t.Fatalf("blob upload failed: err=%v resp=%v", err, uResp)
	}
	var meta blob.Meta
	_ = json.NewDecoder(uResp.Body).Decode(&meta)
	_ = uResp.Body.Close()
	if meta.ID == "" {
		t.Fatalf("expected non-empty blob id, got %+v", meta)
	}

	// 3. 再次 presign 同一文件应触发秒传去重 strategy="exists"
	pResp2, err := http.Post(ts.URL+"/api/blobs/presign", "application/json", bytes.NewReader(presignBody))
	if err != nil || pResp2.StatusCode != http.StatusOK {
		t.Fatalf("second presign failed: err=%v resp=%v", err, pResp2)
	}
	var pOut2 presignResponse
	_ = json.NewDecoder(pResp2.Body).Decode(&pOut2)
	_ = pResp2.Body.Close()
	if pOut2.Strategy != "exists" || pOut2.BlobID != meta.ID {
		t.Fatalf("expected dedup strategy=exists id=%s, got %+v", meta.ID, pOut2)
	}

	// 4. 受控读取 /api/blobs/{id}
	gResp, err := http.Get(ts.URL + "/api/blobs/" + meta.ID)
	if err != nil || gResp.StatusCode != http.StatusOK {
		t.Fatalf("get blob failed: err=%v resp=%v", err, gResp)
	}
	gotBytes, _ := io.ReadAll(gResp.Body)
	_ = gResp.Body.Close()
	if string(gotBytes) != string(payload) {
		t.Fatalf("blob content mismatch: got %q", string(gotBytes))
	}

	// 5. HTML 目录归档上传与子路径访问
	protoDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(protoDir, "index.html"), []byte("<h1>Uploaded Proto</h1>"), 0o644)
	_ = os.WriteFile(filepath.Join(protoDir, "app.js"), []byte("window.uploaded=true;"), 0o644)
	var tarBuf bytes.Buffer
	if _, _, err := blob.PackDirectoryTarGz(protoDir, &tarBuf, 1024*1024); err != nil {
		t.Fatalf("PackDirectoryTarGz failed: %v", err)
	}
	aResp, err := http.Post(ts.URL+"/api/blobs?kind=archive&filename=proto", "application/gzip", &tarBuf)
	if err != nil || aResp.StatusCode != http.StatusCreated {
		t.Fatalf("archive upload failed: err=%v resp=%v", err, aResp)
	}
	var archMeta blob.Meta
	_ = json.NewDecoder(aResp.Body).Decode(&archMeta)
	_ = aResp.Body.Close()

	subResp, err := http.Get(ts.URL + "/api/blobs/" + archMeta.ID + "/app.js")
	if err != nil || subResp.StatusCode != http.StatusOK {
		t.Fatalf("get archive subfile failed: err=%v resp=%v", err, subResp)
	}
	subBytes, _ := io.ReadAll(subResp.Body)
	_ = subResp.Body.Close()
	if !strings.Contains(string(subBytes), "window.uploaded=true") {
		t.Fatalf("unexpected subfile content: %q", string(subBytes))
	}

	// 6. 创建带 host 与 blob 的条目并验证 ?q= 全文搜索与 ?host= 过滤
	createPayload := `{"kind":"visual","title":"移动端暗房主题验收","host":"workstation-a","candidates":[{"id":"c1","label":"方案1","ref_type":"blob","ref":"` + meta.ID + `"}]}`
	cResp, err := http.Post(ts.URL+"/api/items", "application/json", strings.NewReader(createPayload))
	if err != nil || cResp.StatusCode != http.StatusCreated {
		t.Fatalf("create blob item failed: err=%v resp=%v", err, cResp)
	}
	_ = cResp.Body.Close()

	sResp, err := http.Get(ts.URL + "/api/items?status=all&q=" + "暗房主题" + "&host=workstation-a")
	if err != nil || sResp.StatusCode != http.StatusOK {
		t.Fatalf("search items failed: err=%v resp=%v", err, sResp)
	}
	var sOut struct {
		Count int `json:"count"`
	}
	_ = json.NewDecoder(sResp.Body).Decode(&sOut)
	_ = sResp.Body.Close()
	if sOut.Count != 1 {
		t.Fatalf("expected 1 search result, got %d", sOut.Count)
	}
}

func TestWorkspaceObserverEndpointsAndSecurity(t *testing.T) {
	t.Parallel()
	wsRoot := t.TempDir()
	_ = os.MkdirAll(filepath.Join(wsRoot, ".fernflow", "tasks", "12-19-demo"), 0o755)
	_ = os.WriteFile(filepath.Join(wsRoot, ".fernflow", "tasks", "12-19-demo", "task.json"),
		[]byte(`{"id":"demo","title":"观测测试任务","status":"in_progress","priority":"P1"}`), 0o600)
	_ = os.WriteFile(filepath.Join(wsRoot, ".fernflow", "tasks", "12-19-demo", "prd.md"),
		[]byte("# 观测测试 PRD\n\n内容正文。\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(wsRoot, ".fernflow", ".runtime"), 0o755)
	_ = os.WriteFile(filepath.Join(wsRoot, ".fernflow", ".runtime", "events-2026-12.jsonl"),
		[]byte(`{"schema_version":1,"event_id":"e1","ts":"2026-12-19T10:00:00Z","action":"validate","duration_ms":10,"ok":true,"exit_code":0,"host":"claude"}`+"\n"), 0o600)

	dataDir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := New(Options{
		Store:      store,
		Workspaces: workspace.NewRegistry([]core.WorkspaceMount{{Name: "my-ws", Path: wsRoot}}),
		Version:    "test",
	})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// 1. /api/health 报告 workspace_count=1
	hResp, err := http.Get(ts.URL + "/api/health")
	if err != nil || hResp.StatusCode != http.StatusOK {
		t.Fatalf("health failed: err=%v resp=%v", err, hResp)
	}
	var hData map[string]any
	_ = json.NewDecoder(hResp.Body).Decode(&hData)
	_ = hResp.Body.Close()
	if hData["workspace_count"] != float64(1) {
		t.Fatalf("expected workspace_count=1, got %+v", hData["workspace_count"])
	}

	// 2. /api/workspaces 列出工作区
	lResp, err := http.Get(ts.URL + "/api/workspaces")
	if err != nil || lResp.StatusCode != http.StatusOK {
		t.Fatalf("list workspaces failed: err=%v resp=%v", err, lResp)
	}
	var lData struct {
		Count      int                          `json:"count"`
		Workspaces []workspace.WorkspaceSummary `json:"workspaces"`
	}
	_ = json.NewDecoder(lResp.Body).Decode(&lData)
	_ = lResp.Body.Close()
	if lData.Count != 1 || lData.Workspaces[0].ID != "my-ws" {
		t.Fatalf("unexpected workspaces list: %+v", lData)
	}

	// 3. /api/workspaces/{id}/overview 返回任务与遥测
	ovResp, err := http.Get(ts.URL + "/api/workspaces/my-ws/overview?days=90")
	if err != nil || ovResp.StatusCode != http.StatusOK {
		t.Fatalf("overview failed: err=%v resp=%v", err, ovResp)
	}
	var ov workspace.Overview
	_ = json.NewDecoder(ovResp.Body).Decode(&ov)
	_ = ovResp.Body.Close()
	if ov.TaskStats.Active != 1 || ov.Telemetry.TotalEvents != 1 {
		t.Fatalf("unexpected overview: %+v", ov)
	}

	// 4. /api/workspaces/{id}/events 返回事件列表
	evResp, err := http.Get(ts.URL + "/api/workspaces/my-ws/events?days=90&limit=10")
	if err != nil || evResp.StatusCode != http.StatusOK {
		t.Fatalf("events failed: err=%v resp=%v", err, evResp)
	}
	var evData struct {
		Total int `json:"total"`
	}
	_ = json.NewDecoder(evResp.Body).Decode(&evData)
	_ = evResp.Body.Close()
	if evData.Total != 1 {
		t.Fatalf("expected 1 event, got %d", evData.Total)
	}

	// 5. /api/workspaces/{id}/doc 正常读取任务文档，拒绝路径穿越返回 403
	docResp, err := http.Get(ts.URL + "/api/workspaces/my-ws/doc?kind=task&path=12-19-demo/prd.md")
	if err != nil || docResp.StatusCode != http.StatusOK {
		t.Fatalf("doc read failed: err=%v resp=%v", err, docResp)
	}
	var doc workspace.DocResponse
	_ = json.NewDecoder(docResp.Body).Decode(&doc)
	_ = docResp.Body.Close()
	if doc.Title != "观测测试 PRD" {
		t.Fatalf("unexpected doc title: %+v", doc)
	}

	badResp, err := http.Get(ts.URL + "/api/workspaces/my-ws/doc?kind=task&path=../.runtime/events-2026-12.jsonl")
	if err != nil {
		t.Fatalf("bad doc request error: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for traversal doc path, got %d", badResp.StatusCode)
	}

	// 6. POST /api/workspaces/sync 触发本地增量同步 & GET /api/workspaces/{id}/hashes 返回内容指纹
	syncResp, err := http.Post(ts.URL+"/api/workspaces/sync", "application/json", strings.NewReader("{}"))
	if err != nil || syncResp.StatusCode != http.StatusOK {
		t.Fatalf("local sync failed: err=%v resp=%v", err, syncResp)
	}
	_ = syncResp.Body.Close()

	hashResp, err := http.Get(ts.URL + "/api/workspaces/my-ws/hashes")
	if err != nil || hashResp.StatusCode != http.StatusOK {
		t.Fatalf("hashes failed: err=%v resp=%v", err, hashResp)
	}
	var hashes workspace.WorkspaceHashes
	_ = json.NewDecoder(hashResp.Body).Decode(&hashes)
	_ = hashResp.Body.Close()
	if len(hashes.Hashes) == 0 {
		t.Fatalf("expected non-empty workspace hashes, got %+v", hashes)
	}

	// 7. GET /api/workspaces/{id}/tasks 支持全文正文检索
	tasksResp, err := http.Get(ts.URL + "/api/workspaces/my-ws/tasks?archived=0&q=%E5%86%85%E5%AE%B9%E6%AD%A3%E6%96%87")
	if err != nil || tasksResp.StatusCode != http.StatusOK {
		t.Fatalf("workspace tasks search failed: err=%v resp=%v", err, tasksResp)
	}
	var taskList workspace.TaskListResult
	_ = json.NewDecoder(tasksResp.Body).Decode(&taskList)
	_ = tasksResp.Body.Close()
	if taskList.Total != 1 || len(taskList.Tasks) != 1 || taskList.Tasks[0].ID != "demo" {
		t.Fatalf("expected content search hit demo, got %+v", taskList)
	}
}

func TestWorkspaceSyncBroadcastsSSEOnlyOnChange(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	reg := workspace.NewRegistry(nil)
	t.Cleanup(func() { _ = reg.Close() })

	srv := New(Options{
		Store:      store,
		Workspaces: reg,
		Version:    "test",
	})
	ts := httptest.NewServer(srv)
	t.Cleanup(func() {
		ts.CloseClientConnections()
		ts.Close()
	})

	// 订阅 SSE 事件流
	evResp, err := http.Get(ts.URL + "/api/events")
	if err != nil {
		t.Fatalf("GET /api/events failed: %v", err)
	}
	defer evResp.Body.Close()

	eventsCh := make(chan core.Event, 16)
	go func() {
		scanner := bufio.NewScanner(evResp.Body)
		var eventName string
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "event: ") {
				eventName = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
			} else if strings.HasPrefix(line, "data: ") && eventName == string(core.EventWorkspaceUpdated) {
				raw := strings.TrimPrefix(line, "data: ")
				var ev core.Event
				if json.Unmarshal([]byte(raw), &ev) == nil {
					eventsCh <- ev
				}
				eventName = ""
			}
		}
	}()

	// 等待 SSE 握手就绪
	time.Sleep(50 * time.Millisecond)

	postSync := func(payload workspace.SyncPayload) {
		t.Helper()
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.Post(ts.URL+"/api/workspaces/sync", "application/json", bytes.NewReader(b))
		if err != nil {
			t.Fatalf("POST /api/workspaces/sync error: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("POST /api/workspaces/sync status %d: %s", resp.StatusCode, string(body))
		}
	}

	// 1. 首次跨机推送携带任务 -> 应收到 workspace.updated
	postSync(workspace.SyncPayload{
		Workspace: workspace.SyncWorkspaceMeta{
			ID:          "demo-repo",
			Name:        "demo-repo",
			RepoKey:     "git.example.com/team/demo-repo",
			Kind:        workspace.FrameworkFernFlow,
			DataDirName: ".fernflow",
			SourceHost:  "host-a",
		},
		UpsertTasks: []workspace.SyncTaskRecord{
			{
				Task: workspace.TaskNode{
					DirName: "12-20-live", RelDir: "12-20-live",
					ID: "12-20-live", Name: "12-20-live", Title: "Live Task", Status: "in_progress",
				},
				ContentHash: "h1", MtimeNs: 1000,
			},
		},
		UpsertFileStates: []workspace.FileStateEntry{
			{FileKind: "task_json", RelPath: "12-20-live", ContentHash: "h1", MtimeNs: 1000},
		},
	})

	select {
	case ev := <-eventsCh:
		if ev.Type != core.EventWorkspaceUpdated || ev.Workspace == nil {
			t.Fatalf("unexpected SSE event: %+v", ev)
		}
		if len(ev.Workspace.WorkspaceIDs) != 1 || ev.Workspace.WorkspaceIDs[0] != "demo-repo" || ev.Workspace.TasksUpserted != 1 {
			t.Fatalf("unexpected workspace update payload: %+v", ev.Workspace)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for workspace.updated SSE event")
	}

	// 2. 空同步（无变更）-> 不应广播 workspace.updated
	postSync(workspace.SyncPayload{
		Workspace: workspace.SyncWorkspaceMeta{
			ID:          "demo-repo",
			Name:        "demo-repo",
			RepoKey:     "git.example.com/team/demo-repo",
			Kind:        workspace.FrameworkFernFlow,
			DataDirName: ".fernflow",
			SourceHost:  "host-a",
		},
	})

	select {
	case ev := <-eventsCh:
		t.Fatalf("expected no SSE broadcast on no-op sync, got %+v", ev)
	case <-time.After(180 * time.Millisecond):
	}

	// 3. 验证 GET /api/workspaces/{other}/hashes?repo_key=... 可解析到已合并的 demo-repo
	hResp, err := http.Get(ts.URL + "/api/workspaces/other-folder/hashes?repo_key=git.example.com/team/demo-repo")
	if err != nil || hResp.StatusCode != http.StatusOK {
		t.Fatalf("hashes with repo_key failed: err=%v resp=%v", err, hResp)
	}
	var wh workspace.WorkspaceHashes
	_ = json.NewDecoder(hResp.Body).Decode(&wh)
	_ = hResp.Body.Close()
	if !wh.Exists || wh.WorkspaceID != "demo-repo" || wh.Hashes["task_json:12-20-live"] != "h1" {
		t.Fatalf("expected merged hashes for demo-repo, got %+v", wh)
	}
}

func TestNoticesAPIAndSSEBroadcast(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := New(Options{Store: store, Version: "test"})
	ts := httptest.NewServer(srv)
	defer func() {
		ts.CloseClientConnections()
		ts.Close()
	}()

	ch, unsub := store.Bus().Subscribe(8)
	defer unsub()

	resp, err := http.Post(ts.URL+"/api/notices", "application/json", strings.NewReader(`{
		"title": "构建完成",
		"body": "Windows 桌面壳编译成功",
		"level": "success",
		"project": "askify",
		"url": "https://example.com/build/1"
	}`))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/notices failed: err=%v resp=%v", err, resp)
	}
	var created core.Notice
	_ = json.NewDecoder(resp.Body).Decode(&created)
	_ = resp.Body.Close()
	if created.ID == "" || created.Level != core.NoticeSuccess {
		t.Fatalf("unexpected created notice: %+v", created)
	}

	// 1. 应通过 SSE 广播 notice.created
	select {
	case ev := <-ch:
		if ev.Type != core.EventNoticeCreated || ev.Notice == nil || ev.Notice.ID != created.ID {
			t.Fatalf("unexpected notice event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for notice.created event")
	}

	// 2. 不得污染审阅 pending_count
	hResp, err := http.Get(ts.URL + "/api/health")
	if err != nil || hResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/health failed: err=%v", err)
	}
	var health struct {
		PendingCount int `json:"pending_count"`
	}
	_ = json.NewDecoder(hResp.Body).Decode(&health)
	_ = hResp.Body.Close()
	if health.PendingCount != 0 {
		t.Fatalf("expected pending_count=0 after notice, got %d", health.PendingCount)
	}

	// 3. GET /api/notices 返回倒序列表
	lResp, err := http.Get(ts.URL + "/api/notices?limit=5")
	if err != nil || lResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/notices failed: err=%v", err)
	}
	var listed struct {
		Notices []*core.Notice `json:"notices"`
		Count   int            `json:"count"`
	}
	_ = json.NewDecoder(lResp.Body).Decode(&listed)
	_ = lResp.Body.Close()
	if listed.Count != 1 || listed.Notices[0].Title != "构建完成" {
		t.Fatalf("unexpected listed notices: %+v", listed)
	}
}

func TestPreferencesHTTPAPIAndSSE(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	defer func() { _ = store.Close() }()

	srv := New(Options{Store: store, Version: "test"})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// 1. 首次 GET 返回 exists=false
	resp, err := http.Get(ts.URL + "/api/preferences")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/preferences failed: err=%v status=%v", err, resp)
	}
	var initRec core.UserPreferencesRecord
	if err := json.NewDecoder(resp.Body).Decode(&initRec); err != nil {
		t.Fatalf("decode GET /api/preferences: %v", err)
	}
	_ = resp.Body.Close()
	if initRec.Exists || initRec.UserID != core.DefaultUserID {
		t.Fatalf("expected empty default preferences, got %+v", initRec)
	}

	// 2. PUT 支持包装体 {"preferences": {...}}
	putReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/preferences", strings.NewReader(`{"preferences":{"appearance":{"themeMode":"sepia"},"sound":{"volume":0.75,"onStepDone":true}}}`))
	putReq.Header.Set("Content-Type", "application/json")
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil || putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/preferences failed: err=%v resp=%v", err, putResp)
	}
	var putRec core.UserPreferencesRecord
	_ = json.NewDecoder(putResp.Body).Decode(&putRec)
	_ = putResp.Body.Close()
	if !putRec.Exists || putRec.Version != 1 {
		t.Fatalf("unexpected PUT response: %+v", putRec)
	}

	// 3. PATCH 支持直接顶层对象并保留已有嵌套字段
	patchReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/preferences", strings.NewReader(`{"sound":{"volume":0.9},"submitShortcut":"enter"}`))
	patchReq.Header.Set("Content-Type", "application/json")
	patchResp, err := http.DefaultClient.Do(patchReq)
	if err != nil || patchResp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /api/preferences failed: err=%v resp=%v", err, patchResp)
	}
	var patchRec core.UserPreferencesRecord
	_ = json.NewDecoder(patchResp.Body).Decode(&patchRec)
	_ = patchResp.Body.Close()
	if patchRec.Version != 2 || !strings.Contains(string(patchRec.Preferences), `"onStepDone":true`) || !strings.Contains(string(patchRec.Preferences), `"sepia"`) {
		t.Fatalf("unexpected PATCH merged preferences: %+v raw=%s", patchRec, string(patchRec.Preferences))
	}

	// 4. 非 JSON object 请求体返回 400
	badReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/preferences", strings.NewReader(`["bad"]`))
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatalf("bad PUT request failed: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-object preferences body, got %d", badResp.StatusCode)
	}
}

func TestRichAskPauseTimeoutDraftAndMCP(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	defer func() { _ = store.Close() }()

	srv := New(Options{Store: store, Version: "test"})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// 1. 通过 MCP 创建带连问与异步超时的 Ask 条目
	mcpBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"askify_ask","arguments":{"title":"架构确认","wait":false,"timeout_seconds":120,"on_timeout":"auto_recommended","questions":[{"id":"q1","header":"认证","question":"用哪种认证？","options":[{"key":"jwt","label":"JWT","recommended":true},{"key":"session","label":"Session"}]},{"id":"q2","header":"缓存","question":"是否开启缓存？","options":[{"key":"on","label":"开启","recommended":true},{"key":"off","label":"关闭"}]}]}}}`
	mcpReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(mcpBody))
	mcpReq.Header.Set("Content-Type", "application/json")
	mcpReq.Header.Set("Accept", "application/json, text/event-stream")
	mcpResp, err := http.DefaultClient.Do(mcpReq)
	if err != nil || mcpResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /mcp failed: err=%v resp=%v", err, mcpResp)
	}
	var rpcOut struct {
		Result struct {
			StructuredContent core.Item `json:"structuredContent"`
			IsError           bool      `json:"isError"`
		} `json:"result"`
	}
	_ = json.NewDecoder(mcpResp.Body).Decode(&rpcOut)
	_ = mcpResp.Body.Close()
	if rpcOut.Result.IsError || rpcOut.Result.StructuredContent.ID == "" {
		t.Fatalf("unexpected MCP ask result: %+v", rpcOut)
	}
	itemID := rpcOut.Result.StructuredContent.ID
	if rpcOut.Result.StructuredContent.Ask == nil || rpcOut.Result.StructuredContent.Ask.AutoDecideAt == nil {
		t.Fatalf("expected AutoDecideAt set on MCP rich ask: %+v", rpcOut.Result.StructuredContent.Ask)
	}

	// 2. PUT /api/items/{id}/draft 保存弹窗草稿并自动暂停超时
	draftReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/items/"+itemID+"/draft", strings.NewReader(`{"current_index":1,"answers":{"q1":{"selected":["jwt"],"note":"Access Token 15m"}}}`))
	draftReq.Header.Set("Content-Type", "application/json")
	draftResp, err := http.DefaultClient.Do(draftReq)
	if err != nil || draftResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /draft failed: err=%v resp=%v", err, draftResp)
	}
	var drafted core.Item
	_ = json.NewDecoder(draftResp.Body).Decode(&drafted)
	_ = draftResp.Body.Close()
	if drafted.Draft == nil || drafted.Draft.CurrentIndex != 1 || drafted.Draft.Answers["q1"].Note != "Access Token 15m" {
		t.Fatalf("unexpected draft response: %+v", drafted.Draft)
	}
	if !drafted.Ask.TimeoutPaused || drafted.Ask.AutoDecideAt != nil {
		t.Fatalf("expected draft save to pause timeout, got %+v", drafted.Ask)
	}

	// 3. POST /api/items/{id}/pause-timeout 幂等返回 200
	pauseResp, err := http.Post(ts.URL+"/api/items/"+itemID+"/pause-timeout", "application/json", strings.NewReader(`{}`))
	if err != nil || pauseResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /pause-timeout failed: err=%v resp=%v", err, pauseResp)
	}
	_ = pauseResp.Body.Close()

	// 4. 提交 discuss 终态回执（回到对话聊聊）
	fbResp, err := http.Post(ts.URL+"/api/items/"+itemID+"/feedback", "application/json", strings.NewReader(`{"decision":"discuss","comment":"回对话聊一下前提"}`))
	if err != nil || fbResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /feedback discuss failed: err=%v resp=%v", err, fbResp)
	}
	var finished core.Item
	_ = json.NewDecoder(fbResp.Body).Decode(&finished)
	_ = fbResp.Body.Close()
	if finished.Status != core.StatusDiscuss || finished.Draft != nil {
		t.Fatalf("expected discuss terminal status and nil draft, got %+v", finished)
	}
}
