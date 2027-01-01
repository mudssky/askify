package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/server"
)

func TestCLIAskPushReplyModeAndMCPBridge(t *testing.T) {
	t.Setenv("ASKIFY_CONFIG_DIR", t.TempDir())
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
	const secret = "cli-secret-token"
	srv := server.New(server.Options{
		Store:   store,
		Blobs:   blobs,
		Token:   secret,
		Version: "0.1.0-test",
	})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	run := func(stdin string, args ...string) (string, string, error) {
		var outBuf, errBuf bytes.Buffer
		fullArgs := append(args, "--server", ts.URL, "--token", secret)
		err := runCLI(fullArgs, cliIO{
			in:  strings.NewReader(stdin),
			out: &outBuf,
			err: &errBuf,
		})
		return outBuf.String(), errBuf.String(), err
	}

	// 1. 测试 askify ask 支持位置参数写在选项之前，且阻塞等待后能输出纯净 JSON
	askDone := make(chan struct {
		out string
		err error
	}, 1)
	go func() {
		out, _, callErr := run("",
			"ask", "跨 Tailscale 访问用哪种鉴权？",
			"-o", "cookie:首次链接自动种 Cookie（推荐）",
			"-o", "token:手动粘贴 Token",
			"--project", "askify",
			"--no-session",
			"--timeout", "5s",
		)
		askDone <- struct {
			out string
			err error
		}{out: out, err: callErr}
	}()

	// 轮询等待 pending 条目出现
	var pendingID string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		items := store.ListItems(core.ListFilter{Status: "pending"})
		if len(items) == 1 {
			pendingID = items[0].ID
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pendingID == "" {
		t.Fatal("ask item did not appear in store")
	}

	// 2. 通过 askify reply 代答唤醒 ask
	replyOut, _, err := run("", "reply", pendingID, "--decision", "answered", "--option", "cookie", "-m", "按推荐方案执行", "--by", "agent:supervisor")
	if err != nil {
		t.Fatalf("askify reply failed: %v", err)
	}
	if !strings.Contains(replyOut, `"answered_by": "agent:supervisor"`) {
		t.Fatalf("unexpected reply output: %s", replyOut)
	}

	askRes := <-askDone
	if askRes.err != nil {
		t.Fatalf("askify ask failed: %v", askRes.err)
	}
	var askItem core.Item
	if err := json.Unmarshal([]byte(askRes.out), &askItem); err != nil {
		t.Fatalf("ask stdout must be pure JSON, got %q: %v", askRes.out, err)
	}
	if askItem.Status != core.StatusAnswered || askItem.Feedback == nil || len(askItem.Feedback.Answers["q1"].Selected) != 1 || askItem.Feedback.Answers["q1"].Selected[0] != "cookie" {
		t.Fatalf("unexpected ask result: %+v", askItem)
	}

	// 3. 测试 askify push（默认客户端上传模式，转换为 RefBlob 以便离机回看 + --priority）
	tmpDir := t.TempDir()
	beforeImg := filepath.Join(tmpDir, "before.png")
	afterImg := filepath.Join(tmpDir, "after.png")
	_ = os.WriteFile(beforeImg, []byte("PNG-BEFORE"), 0o644)
	_ = os.WriteFile(afterImg, []byte("PNG-AFTER"), 0o644)

	pushOut, _, err := run("", "push", "--title", "首页改前改后", "--before", beforeImg, "--after", afterImg, "--priority", "urgent", "--host", "dev-linux")
	if err != nil {
		t.Fatalf("askify push failed: %v", err)
	}
	var pushed core.Item
	if err := json.Unmarshal([]byte(pushOut), &pushed); err != nil {
		t.Fatalf("decode pushed json failed: %v", err)
	}
	if pushed.Kind != core.KindVisual || pushed.Priority != core.PriorityUrgent || pushed.Host != "dev-linux" || len(pushed.Candidates) != 2 {
		t.Fatalf("unexpected pushed item: %+v", pushed)
	}
	if pushed.Candidates[0].RefType != core.RefBlob || pushed.Candidates[1].RefType != core.RefBlob {
		t.Fatalf("expected default upload mode to convert candidates to RefBlob, got %+v", pushed.Candidates)
	}
	// 删除原工作机临时文件后，blob 依然存在于服务端可回看
	_ = os.Remove(beforeImg)
	if _, statErr := blobs.Stat(t.Context(), pushed.Candidates[0].Ref); statErr != nil {
		t.Fatalf("uploaded blob should persist after local file removed: %v", statErr)
	}

	// 4. 测试 askify mode 切换路由模式与队列配置
	modeOut, _, err := run("", "mode", "auto", "--queue-order", "priority_lifo", "--auto-advance", "false", "--project-priority", "melo=high")
	if err != nil {
		t.Fatalf("askify mode failed: %v", err)
	}
	var modeCfg core.ModeConfig
	if err := json.Unmarshal([]byte(modeOut), &modeCfg); err != nil {
		t.Fatalf("decode mode json failed: %v", err)
	}
	if modeCfg.DefaultMode != core.ModeAuto || modeCfg.Queue.Order != core.QueuePriorityLIFO || modeCfg.Queue.AutoAdvance || modeCfg.Queue.ProjectPriorities["melo"] != core.PriorityHigh {
		t.Fatalf("unexpected mode config: %+v", modeCfg)
	}

	// 5. 测试 askify mcp stdio 桥接
	mcpInput := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"cli-test","version":"1.0.0"}}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}` + "\n"
	mcpOut, _, err := run(mcpInput, "mcp")
	if err != nil {
		t.Fatalf("askify mcp bridge failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(mcpOut), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "askify") || !strings.Contains(lines[1], "askify_ask") {
		t.Fatalf("unexpected mcp bridge output: %q", mcpOut)
	}

	// 6. 测试 askify wait 批量并发等待多个 ID 并输出 JSON 数组
	if _, _, err := run("", "mode", "manual"); err != nil {
		t.Fatalf("reset mode to manual failed: %v", err)
	}
	b1Out, _, err := run("", "ask", "批量问题 1", "--no-wait", "--no-session")
	if err != nil {
		t.Fatalf("create b1 failed: %v", err)
	}
	b2Out, _, err := run("", "ask", "批量问题 2", "--no-wait", "--no-session")
	if err != nil {
		t.Fatalf("create b2 failed: %v", err)
	}
	var b1, b2 core.Item
	_ = json.Unmarshal([]byte(b1Out), &b1)
	_ = json.Unmarshal([]byte(b2Out), &b2)

	batchDone := make(chan struct {
		out string
		err error
	}, 1)
	go func() {
		out, _, wErr := run("", "wait", b1.ID, b2.ID, "--timeout", "5s")
		batchDone <- struct {
			out string
			err error
		}{out: out, err: wErr}
	}()

	time.Sleep(30 * time.Millisecond)
	_, _, _ = run("", "reply", b2.ID, "--decision", "answered", "-m", "答复 2")
	_, _, _ = run("", "reply", b1.ID, "--decision", "answered", "-m", "答复 1")

	res := <-batchDone
	if res.err != nil {
		t.Fatalf("batch wait failed: %v", res.err)
	}
	var waitedBatch []core.Item
	if err := json.Unmarshal([]byte(res.out), &waitedBatch); err != nil {
		t.Fatalf("batch wait output must be JSON array, got %q: %v", res.out, err)
	}
	if len(waitedBatch) != 2 || waitedBatch[0].ID != b1.ID || waitedBatch[1].ID != b2.ID {
		t.Fatalf("unexpected batch wait order/results: %+v", waitedBatch)
	}

	// 8. 验证 askify healthcheck 子命令与默认监听地址解析
	if got, want := defaultHealthcheckURL("0.0.0.0:4173"), "http://127.0.0.1:4173/api/health"; got != want {
		t.Fatalf("defaultHealthcheckURL mismatch: got %q want %q", got, want)
	}
	if got, want := defaultHealthcheckURL(":9090"), "http://127.0.0.1:9090/api/health"; got != want {
		t.Fatalf("defaultHealthcheckURL port-only mismatch: got %q want %q", got, want)
	}
	var hcOut, hcErr bytes.Buffer
	if err := runCLI([]string{"healthcheck", "--url", ts.URL + "/api/health", "--timeout", "2s"}, cliIO{
		in:  strings.NewReader(""),
		out: &hcOut,
		err: &hcErr,
	}); err != nil {
		t.Fatalf("askify healthcheck failed: %v (stderr=%s)", err, hcErr.String())
	}
	if strings.TrimSpace(hcOut.String()) != "ok" {
		t.Fatalf("unexpected healthcheck stdout: %q", hcOut.String())
	}

	// 9. 验证 askify guide 按需自述各主题及非法主题拒绝
	for _, tc := range []struct {
		args    []string
		wantSub string
	}{
		{[]string{"guide"}, "askify ask"},
		{[]string{"guide", "ask"}, "--require-human"},
		{[]string{"guide", "push"}, "--serve-assets"},
		{[]string{"guide", "wait"}, "askify collect"},
		{[]string{"guide", "snippet"}, "askify guide"},
	} {
		var gOut, gErr bytes.Buffer
		if err := runCLI(tc.args, cliIO{in: strings.NewReader(""), out: &gOut, err: &gErr}); err != nil {
			t.Fatalf("runCLI(%v) failed: %v", tc.args, err)
		}
		if !strings.Contains(gOut.String(), tc.wantSub) {
			t.Fatalf("runCLI(%v) missing %q in %q", tc.args, tc.wantSub, gOut.String())
		}
	}
	var badOut, badErr bytes.Buffer
	if err := runCLI([]string{"guide", "nonexistent"}, cliIO{in: strings.NewReader(""), out: &badOut, err: &badErr}); err == nil {
		t.Fatal("expected unknown guide topic to fail")
	}
}

func TestCLIWorkspaceSyncIncremental(t *testing.T) {
	t.Setenv("ASKIFY_CONFIG_DIR", t.TempDir())
	dataDir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	wsReg, err := workspace.NewRegistryWithDB(filepath.Join(dataDir, "workspaces.db"), nil)
	if err != nil {
		t.Fatalf("NewRegistryWithDB failed: %v", err)
	}
	t.Cleanup(func() { _ = wsReg.Close() })

	const secret = "ws-sync-secret"
	srv := server.New(server.Options{
		Store:      store,
		Workspaces: wsReg,
		Token:      secret,
		Version:    "test",
	})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// 准备一个本机待同步工作区（含活跃任务、老 Trellis 归档与 Spec）
	localWS := t.TempDir()
	_ = os.MkdirAll(filepath.Join(localWS, ".trellis", "tasks", "12-19-live"), 0o755)
	_ = os.WriteFile(filepath.Join(localWS, ".trellis", "tasks", "12-19-live", "task.json"),
		[]byte(`{"id":"live-1","title":"看板测试任务","status":"in_progress","priority":"P1"}`), 0o600)
	_ = os.WriteFile(filepath.Join(localWS, ".trellis", "tasks", "12-19-live", "prd.md"),
		[]byte("# 看板测试\n\n跨机正文同步。\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(localWS, ".trellis", "tasks", "archive", "2026-11", "11-02-old"), 0o755)
	_ = os.WriteFile(filepath.Join(localWS, ".trellis", "tasks", "archive", "2026-11", "11-02-old", "task.json"),
		[]byte(`{"id":"old-1","title":"归档老任务","status":"completed"}`), 0o600)

	runSync := func() workspace.SyncResult {
		var outBuf, errBuf bytes.Buffer
		err := runCLI([]string{
			"workspace", "sync", localWS,
			"--name", "mac-repo",
			"--no-sub",
			"--server", ts.URL,
			"--token", secret,
			"--json",
		}, cliIO{in: strings.NewReader(""), out: &outBuf, err: &errBuf})
		if err != nil {
			t.Fatalf("askify workspace sync failed: %v (stderr=%s)", err, errBuf.String())
		}
		var res workspace.SyncResult
		if err := json.Unmarshal(outBuf.Bytes(), &res); err != nil {
			t.Fatalf("decode sync result failed: %v (out=%s)", err, outBuf.String())
		}
		return res
	}

	// 1. 首次同步应写入 2 条任务与 1 篇文档
	first := runSync()
	if first.WorkspacesSynced != 1 || first.TasksUpserted != 2 || first.DocsUpserted != 1 {
		t.Fatalf("unexpected first cli sync result: %+v", first)
	}
	doc, err := wsReg.ReadDocument("mac-repo", "task", "12-19-live/prd.md")
	if err != nil || !strings.Contains(doc.Content, "跨机正文同步") {
		t.Fatalf("expected synced doc in server sqlite, got doc=%+v err=%v", doc, err)
	}

	// 2. 二次无变更同步应命中服务端哈希跳过（0 upsert）
	second := runSync()
	if second.TasksUpserted != 0 || second.DocsUpserted != 0 || second.SpecsUpserted != 0 {
		t.Fatalf("expected 0 upserts on unchanged second cli sync, got %+v", second)
	}
}

func TestCLIWorkspaceLiveTrackingFeatures(t *testing.T) {
	t.Setenv("ASKIFY_CONFIG_DIR", t.TempDir())
	dataDir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	wsReg, err := workspace.NewRegistryWithDB(filepath.Join(dataDir, "workspaces.db"), nil)
	if err != nil {
		t.Fatalf("NewRegistryWithDB failed: %v", err)
	}
	t.Cleanup(func() { _ = wsReg.Close() })

	srv := server.New(server.Options{
		Store:      store,
		Workspaces: wsReg,
		Version:    "test",
	})

	var postSyncCount atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/workspaces/sync" {
			postSyncCount.Add(1)
		}
		srv.ServeHTTP(w, r)
	}))
	defer ts.Close()

	// 1. 构建工作区及其深层子目录
	wsRoot := t.TempDir()
	taskDir := filepath.Join(wsRoot, ".fernflow", "tasks", "12-20-live")
	subDir := filepath.Join(wsRoot, "apps", "web", "src")
	_ = os.MkdirAll(taskDir, 0o755)
	_ = os.MkdirAll(subDir, 0o755)
	_ = os.WriteFile(filepath.Join(taskDir, "task.json"),
		[]byte(`{"id":"12-20-live","title":"Live Sync","status":"in_progress"}`), 0o600)

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(subDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	// 省略 PATH 从子目录执行 + 显式 --id + --quiet
	var out1, err1 bytes.Buffer
	if err := runCLI([]string{
		"workspace", "sync",
		"--id", "explicit-team-ws",
		"--no-sub",
		"--quiet",
		"--server", ts.URL,
	}, cliIO{in: strings.NewReader(""), out: &out1, err: &err1}); err != nil {
		t.Fatalf("first quiet sync failed: %v (stderr=%s)", err, err1.String())
	}
	if out1.Len() != 0 {
		t.Fatalf("expected 0 stdout with --quiet, got %q", out1.String())
	}
	if postSyncCount.Load() != 1 {
		t.Fatalf("expected 1 POST /api/workspaces/sync on first sync, got %d", postSyncCount.Load())
	}
	if _, err := wsReg.Overview("explicit-team-ws", 7); err != nil {
		t.Fatalf("expected workspace registered under explicit-team-ws, err=%v", err)
	}

	// 2. 无变更二次执行 --quiet：应 0 POST、0 stdout
	var out2, err2 bytes.Buffer
	if err := runCLI([]string{
		"workspace", "sync",
		"--id", "explicit-team-ws",
		"--no-sub",
		"--quiet",
		"--server", ts.URL,
	}, cliIO{in: strings.NewReader(""), out: &out2, err: &err2}); err != nil {
		t.Fatalf("second quiet sync failed: %v (stderr=%s)", err, err2.String())
	}
	if out2.Len() != 0 {
		t.Fatalf("expected 0 stdout on unchanged --quiet sync, got %q", out2.String())
	}
	if postSyncCount.Load() != 1 {
		t.Fatalf("expected 0 additional POST on unchanged sync (total 1), got %d", postSyncCount.Load())
	}

	// 3. hook-snippet 输出 Agent 与 Git 非阻塞模板
	var snippetOut, snippetErr bytes.Buffer
	if err := runCLI([]string{"workspace", "hook-snippet"}, cliIO{
		in: strings.NewReader(""), out: &snippetOut, err: &snippetErr,
	}); err != nil {
		t.Fatalf("hook-snippet failed: %v", err)
	}
	snippetText := snippetOut.String()
	if !strings.Contains(snippetText, "PostToolUse") ||
		!strings.Contains(snippetText, "post-commit") ||
		!strings.Contains(snippetText, "askify workspace sync --no-sub --quiet") {
		t.Fatalf("unexpected hook-snippet output:\n%s", snippetText)
	}

	// 4. 开启 ASKIFY_SYNC_ON_PUSH=true 时，askify ask --no-wait 顺手增量同步当前工作区
	t.Setenv("ASKIFY_SYNC_ON_PUSH", "true")
	_ = os.WriteFile(filepath.Join(taskDir, "task.json"),
		[]byte(`{"id":"12-20-live","title":"Live Sync","status":"completed"}`), 0o600)
	beforePosts := postSyncCount.Load()
	var askOut, askErr bytes.Buffer
	if err := runCLI([]string{
		"ask", "sync on push check?",
		"--no-wait", "--no-session",
		"--server", ts.URL,
	}, cliIO{in: strings.NewReader(""), out: &askOut, err: &askErr}); err != nil {
		t.Fatalf("ask with ASKIFY_SYNC_ON_PUSH failed: %v (stderr=%s)", err, askErr.String())
	}
	if postSyncCount.Load() != beforePosts+1 {
		t.Fatalf("expected ASKIFY_SYNC_ON_PUSH to trigger 1 workspace sync POST, before=%d after=%d",
			beforePosts, postSyncCount.Load())
	}
}

func TestCLIWaitChunkedLongPollAndNotify(t *testing.T) {
	t.Setenv("ASKIFY_CONFIG_DIR", t.TempDir())

	// 1. 验证 waitItem 25s 分段长轮询在连续遇到 408 / 502 / 504 后无缝续接并在 200 时立刻返回
	var attempts atomic.Int32
	mockTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/items/missing/wait" {
			attempts.Add(1)
			http.Error(w, `{"error":"item not found"}`, http.StatusNotFound)
			return
		}
		if r.URL.Path == "/api/items/proxy-restarting/wait" {
			n := attempts.Add(1)
			if n <= 2 {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(core.Item{
				ID:     "proxy-restarting",
				Status: core.StatusApproved,
			})
			return
		}
		if r.URL.Path == "/api/items/proxy-gone/wait" {
			attempts.Add(1)
			http.NotFound(w, r)
			return
		}
		n := attempts.Add(1)
		switch n {
		case 1:
			w.WriteHeader(http.StatusRequestTimeout)
		case 2:
			w.WriteHeader(http.StatusBadGateway)
		case 3:
			w.WriteHeader(http.StatusGatewayTimeout)
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(core.Item{
				ID:     "ask-chunked-1",
				Status: core.StatusAnswered,
				Feedback: &core.Feedback{
					Decision: core.StatusAnswered,
					Answers: map[string]core.QuestionAnswer{
						"q1": {Selected: []string{"opt-a"}},
					},
				},
			})
		}
	}))
	defer mockTS.Close()

	client := &apiClient{
		baseURL:       mockTS.URL,
		waitSlice:     30 * time.Millisecond,
		waitRetryBase: 10 * time.Millisecond,
		http:          &http.Client{},
	}
	got, err := client.waitItem(t.Context(), "ask-chunked-1", 2*time.Second)
	if err != nil {
		t.Fatalf("chunked waitItem failed: %v", err)
	}
	if got.ID != "ask-chunked-1" || got.Status != core.StatusAnswered || attempts.Load() != 4 {
		t.Fatalf("unexpected chunked wait result: item=%+v attempts=%d", got, attempts.Load())
	}

	// 确定性 JSON 404 应立即失败，不重试
	attempts.Store(0)
	if _, err := client.waitItem(t.Context(), "missing", 2*time.Second); err == nil {
		t.Fatal("expected 404 to fail immediately")
	}
	if attempts.Load() != 1 {
		t.Fatalf("expected 1 attempt on JSON 404 without retry, got %d", attempts.Load())
	}

	// 反代重启瞬间的纯文本 "404 page not found" 应退避重试并在恢复后成功返回
	attempts.Store(0)
	recovered, err := client.waitItem(t.Context(), "proxy-restarting", 2*time.Second)
	if err != nil {
		t.Fatalf("expected transient proxy 404 to recover, got error: %v", err)
	}
	if recovered.ID != "proxy-restarting" || recovered.Status != core.StatusApproved || attempts.Load() != 3 {
		t.Fatalf("unexpected recovered wait result: item=%+v attempts=%d", recovered, attempts.Load())
	}

	// 持续纯文本 404 应在有限次重试上限后终止，不无限死循环
	attempts.Store(0)
	if _, err := client.waitItem(t.Context(), "proxy-gone", 2*time.Second); err == nil {
		t.Fatal("expected persistent proxy 404 to fail after retry cap")
	}
	if gotAttempts := attempts.Load(); gotAttempts != 7 {
		t.Fatalf("expected 7 attempts (1 + 6 retries) on persistent proxy 404, got %d", gotAttempts)
	}

	// 2. 验证 askify notify 端到端推送且不增加 pending 计数
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	srv := server.New(server.Options{Store: store, Version: "test"})
	realTS := httptest.NewServer(srv)
	defer realTS.Close()

	var outBuf, errBuf bytes.Buffer
	if err := runCLI([]string{
		"notify", "Windows 构建就绪",
		"-m", "请直接测试置顶浮窗",
		"--level", "success",
		"--project", "askify",
		"--server", realTS.URL,
		"--json",
	}, cliIO{in: strings.NewReader(""), out: &outBuf, err: &errBuf}); err != nil {
		t.Fatalf("askify notify failed: %v (stderr=%s)", err, errBuf.String())
	}
	var notice core.Notice
	if err := json.Unmarshal(outBuf.Bytes(), &notice); err != nil {
		t.Fatalf("decode notify json failed: %v (out=%s)", err, outBuf.String())
	}
	if notice.Title != "Windows 构建就绪" || notice.Level != core.NoticeSuccess {
		t.Fatalf("unexpected notice: %+v", notice)
	}
	if pending := len(store.ListItems(core.ListFilter{Status: string(core.StatusPending)})); pending != 0 {
		t.Fatalf("expected 0 pending items after notify, got %d", pending)
	}
}

func TestCLIAskJSONRichMediaAndTimeout(t *testing.T) {
	t.Setenv("ASKIFY_CONFIG_DIR", t.TempDir())

	dataDir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{
		DataDir:        dataDir,
		AskTimeoutUnit: 40 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	blobs, err := blob.NewLocalStore(filepath.Join(dataDir, "blobs"))
	if err != nil {
		t.Fatalf("NewLocalStore failed: %v", err)
	}
	srv := server.New(server.Options{
		Store:   store,
		Blobs:   blobs,
		Version: "test",
	})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	workDir := t.TempDir()
	imgPath := filepath.Join(workDir, "option-a.png")
	if err := os.WriteFile(imgPath, []byte("\x89PNG\r\n\x1a\nfake-png"), 0o600); err != nil {
		t.Fatalf("write fake png: %v", err)
	}
	htmlDir := filepath.Join(workDir, "proto-b")
	if err := os.MkdirAll(htmlDir, 0o700); err != nil {
		t.Fatalf("mkdir proto-b: %v", err)
	}
	if err := os.WriteFile(filepath.Join(htmlDir, "index.html"), []byte("<h1>Prototype B</h1>"), 0o600); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	mdPath := filepath.Join(workDir, "summary.md")
	if err := os.WriteFile(mdPath, []byte("# Report\n\nLooks good."), 0o600); err != nil {
		t.Fatalf("write summary.md: %v", err)
	}

	// 1. 通过 --json -（heredoc stdin）推送多题连问 + 异构本地媒体（图片 + HTML 目录 + Markdown）+ 1s 异步超时
	payload := fmt.Sprintf(`{
  "title": "登录页与认证方案确认",
  "project": "askify",
  "timeout_seconds": 1,
  "on_timeout": "auto_recommended",
  "attachments": [%q],
  "questions": [
    {
      "id": "auth",
      "header": "认证方式",
      "question": "优先使用哪种认证？",
      "options": [
        { "key": "jwt", "label": "JWT", "recommended": true },
        { "key": "session", "label": "Session" }
      ]
    },
    {
      "id": "ui",
      "header": "界面布局",
      "question": "视觉采用哪一版？",
      "options": [
        { "key": "a", "label": "卡片图", "preview": { "file": %q } },
        { "key": "b", "label": "分栏原型", "recommended": true, "preview": { "file": %q } }
      ]
    }
  ]
}`, mdPath, imgPath, htmlDir)

	var outBuf, errBuf bytes.Buffer
	if err := runCLI([]string{
		"ask",
		"--json", "-",
		"--no-session",
		"--server", ts.URL,
	}, cliIO{in: strings.NewReader(payload), out: &outBuf, err: &errBuf}); err != nil {
		t.Fatalf("askify ask --json failed: %v (stderr=%s)", err, errBuf.String())
	}

	var done core.Item
	if err := json.Unmarshal(outBuf.Bytes(), &done); err != nil {
		t.Fatalf("decode ask result failed: %v (out=%s)", err, outBuf.String())
	}
	if done.Status != core.StatusTimeoutAuto || done.Feedback == nil || done.Feedback.AnsweredBy != "timeout" {
		t.Fatalf("expected timeout_auto completion, got status=%s fb=%+v", done.Status, done.Feedback)
	}
	if len(done.Ask.Attachments) != 1 || done.Ask.Attachments[0].RefType != core.RefBlob || done.Ask.Attachments[0].Kind != "markdown" {
		t.Fatalf("expected auto-uploaded markdown blob attachment, got %+v", done.Ask.Attachments)
	}
	optA := done.Ask.Questions[1].Options[0].Preview
	optB := done.Ask.Questions[1].Options[1].Preview
	if optA == nil || optA.RefType != core.RefBlob || optA.Kind != "image" {
		t.Fatalf("expected auto-uploaded image blob preview, got %+v", optA)
	}
	if optB == nil || optB.RefType != core.RefBlob || optB.Kind != "html" {
		t.Fatalf("expected auto-uploaded html dir blob preview, got %+v", optB)
	}
	if got := done.Feedback.Answers["ui"].Selected; len(got) != 1 || got[0] != "b" {
		t.Fatalf("expected recommended option b selected by timeout, got %+v", got)
	}

	// 2. 通过 --before / --after 快捷参数直接走 askify ask 发起视觉对比验收
	outBuf.Reset()
	errBuf.Reset()
	if err := runCLI([]string{
		"ask", "导航栏修复验收",
		"--before", imgPath,
		"--after", imgPath,
		"--no-wait",
		"--no-session",
		"--server", ts.URL,
	}, cliIO{in: strings.NewReader(""), out: &outBuf, err: &errBuf}); err != nil {
		t.Fatalf("askify ask --before/--after failed: %v (stderr=%s)", err, errBuf.String())
	}
	var cmpItem core.Item
	if err := json.Unmarshal(outBuf.Bytes(), &cmpItem); err != nil {
		t.Fatalf("decode compare ask item failed: %v", err)
	}
	if cmpItem.Ask == nil || cmpItem.Ask.Compare == nil || cmpItem.Ask.Compare.Before.RefType != core.RefBlob {
		t.Fatalf("expected compare before/after uploaded to blob, got %+v", cmpItem.Ask)
	}
	if len(cmpItem.Ask.Options) != 2 || cmpItem.Ask.Options[0].Key != "approved" {
		t.Fatalf("expected auto acceptance options on compare ask, got %+v", cmpItem.Ask.Options)
	}
}

func TestCLIVersionCommand(t *testing.T) {
	orig := version
	version = "0.4.0-test"
	t.Cleanup(func() { version = orig })

	for _, flagArg := range []string{"-v", "--version", "version"} {
		var outBuf, errBuf bytes.Buffer
		if err := runCLI([]string{flagArg}, cliIO{in: strings.NewReader(""), out: &outBuf, err: &errBuf}); err != nil {
			t.Fatalf("runCLI(%q) failed: %v", flagArg, err)
		}
		if got := strings.TrimSpace(outBuf.String()); got != "askify 0.4.0-test" {
			t.Fatalf("runCLI(%q) = %q, want %q", flagArg, got, "askify 0.4.0-test")
		}
	}
}
