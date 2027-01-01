package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/server"
)

func TestSessionBindingZeroArgWaitAndCollect(t *testing.T) {
	t.Parallel()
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

	srv := server.New(server.Options{
		Store:   store,
		Blobs:   blobs,
		Version: "0.1.0-test",
	})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	run := func(args ...string) (string, error) {
		var outBuf, errBuf bytes.Buffer
		full := append(args, "--server", ts.URL)
		callErr := runCLI(full, cliIO{in: strings.NewReader(""), out: &outBuf, err: &errBuf})
		return outBuf.String(), callErr
	}

	// 会话 A 连续推送 2 条不阻塞（不记任何 ID），同时会话 B 推送 1 条干扰项验证不串台
	if _, err := run("ask", "会话 A 问题 1", "--no-wait", "--no-session", "--session-key", "claude:sess-A"); err != nil {
		t.Fatalf("ask A1 failed: %v", err)
	}
	if _, err := run("ask", "会话 A 问题 2", "--no-wait", "--no-session", "--session-key", "claude:sess-A"); err != nil {
		t.Fatalf("ask A2 failed: %v", err)
	}
	if _, err := run("ask", "会话 B 干扰项", "--no-wait", "--no-session", "--session-key", "codex:sess-B", "--batch", "batch-b"); err != nil {
		t.Fatalf("ask B1 failed: %v", err)
	}

	// 1. 零参数 askify wait（仅限定 --session-key claude:sess-A），不应被会话 B 阻塞
	waitDone := make(chan struct {
		out string
		err error
	}, 1)
	go func() {
		out, wErr := run("wait", "--session-key", "claude:sess-A", "--timeout", "5s")
		waitDone <- struct {
			out string
			err error
		}{out: out, err: wErr}
	}()

	time.Sleep(40 * time.Millisecond)
	aPending := store.ListItems(core.ListFilter{Status: "pending", SessionKey: "claude:sess-A"})
	if len(aPending) != 2 {
		t.Fatalf("expected 2 pending items for sess-A, got %d", len(aPending))
	}
	for _, it := range aPending {
		if _, err := run("reply", it.ID, "--decision", "answered", "-m", "答复 "+it.Title); err != nil {
			t.Fatalf("reply %s failed: %v", it.ID, err)
		}
	}

	res := <-waitDone
	if res.err != nil {
		t.Fatalf("zero-arg wait for sess-A failed: %v", res.err)
	}
	var waited []*core.Item
	if err := json.Unmarshal([]byte(res.out), &waited); err != nil {
		t.Fatalf("decode zero-arg wait output failed: %v (raw=%q)", err, res.out)
	}
	if len(waited) != 2 {
		t.Fatalf("expected 2 items from zero-arg wait, got %d", len(waited))
	}

	// 零参数 wait 已顺手推进已读游标，后续 collect 不应重复返回会话 A 历史
	colAgain, err := run("collect", "--session-key", "claude:sess-A")
	if err != nil {
		t.Fatalf("collect sess-A failed: %v", err)
	}
	var colAgainOut struct {
		Count int `json:"count"`
	}
	_ = json.Unmarshal([]byte(colAgain), &colAgainOut)
	if colAgainOut.Count != 0 {
		t.Fatalf("expected 0 uncollected items for sess-A after wait, got %d", colAgainOut.Count)
	}

	// 2. 会话 B 回复后，先 --peek 只读不消费，再正式 collect 一次消费清空
	bPending := store.ListItems(core.ListFilter{Status: "pending", Batch: "batch-b"})
	if len(bPending) != 1 {
		t.Fatalf("expected 1 pending item in batch-b, got %d", len(bPending))
	}
	if _, err := run("reply", bPending[0].ID, "--decision", "answered", "-m", "B 批复"); err != nil {
		t.Fatalf("reply B failed: %v", err)
	}

	peekOut, err := run("collect", "--batch", "batch-b", "--peek")
	if err != nil || !strings.Contains(peekOut, "B 批复") {
		t.Fatalf("collect --peek failed: err=%v out=%s", err, peekOut)
	}
	consumeOut, err := run("collect", "--batch", "batch-b")
	if err != nil || !strings.Contains(consumeOut, "B 批复") {
		t.Fatalf("collect consume failed: err=%v out=%s", err, consumeOut)
	}
	emptyOut, err := run("collect", "--batch", "batch-b")
	if err != nil {
		t.Fatalf("second collect failed: %v", err)
	}
	var emptyParsed struct {
		Count int `json:"count"`
	}
	_ = json.Unmarshal([]byte(emptyOut), &emptyParsed)
	if emptyParsed.Count != 0 {
		t.Fatalf("expected 0 uncollected items after collect, got %d", emptyParsed.Count)
	}
}

func TestEphemeralServeAssetsSupportsRangeAndAutoCloses(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	srv := server.New(server.Options{Store: store, Version: "0.1.0-test"})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	assetDir := t.TempDir()
	modelPath := filepath.Join(assetDir, "hero.glb")
	modelData := []byte("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ-GLB-PAYLOAD")
	if err := os.WriteFile(modelPath, modelData, 0o644); err != nil {
		t.Fatalf("write model failed: %v", err)
	}

	pushDone := make(chan struct {
		out string
		err error
	}, 1)
	go func() {
		var outBuf, errBuf bytes.Buffer
		callErr := runCLI([]string{
			"push",
			"--server", ts.URL,
			"--title", "3D 模型大文件临时托管测试",
			"--file", modelPath,
			"--serve-assets",
			"--serve-host", "127.0.0.1",
			"--timeout", "5s",
		}, cliIO{in: strings.NewReader(""), out: &outBuf, err: &errBuf})
		pushDone <- struct {
			out string
			err error
		}{out: outBuf.String(), err: callErr}
	}()

	var pushed *core.Item
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		items := store.ListItems(core.ListFilter{Status: "pending"})
		if len(items) == 1 {
			pushed = items[0]
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pushed == nil || len(pushed.Candidates) != 1 || pushed.Candidates[0].RefType != core.RefURL {
		t.Fatalf("expected ephemeral URL candidate, got %+v", pushed)
	}

	tempURL := pushed.Candidates[0].Ref

	// 1. 验证 HTTP Range 分片读取与 CORS 头
	req, _ := http.NewRequest(http.MethodGet, tempURL, nil)
	req.Header.Set("Range", "bytes=10-19")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("range request to ephemeral asset server failed: %v", err)
	}
	partial, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(partial) != "ABCDEFGHIJ" {
		t.Fatalf("expected 206 Partial Content ABCDEFGHIJ, got status=%d body=%q", resp.StatusCode, string(partial))
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected CORS header *, got %q", resp.Header.Get("Access-Control-Allow-Origin"))
	}

	// 2. 错误 Token 必须被 403 拒绝
	badURL := strings.Replace(tempURL, "/a/", "/a/deadbeef", 1)
	badResp, err := http.Get(badURL)
	if err != nil {
		t.Fatalf("bad token request failed: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on wrong ephemeral token, got %d", badResp.StatusCode)
	}

	// 3. 提交回执后 CLI 立刻收到结果并自动关闭临时文件服务
	if _, err := store.SubmitFeedback(pushed.ID, core.Feedback{
		Decision: core.StatusApproved,
		Comment:  "模型材质没问题",
	}); err != nil {
		t.Fatalf("submit feedback failed: %v", err)
	}

	res := <-pushDone
	if res.err != nil {
		t.Fatalf("push --serve-assets failed: %v", res.err)
	}
	if !strings.Contains(res.out, "模型材质没问题") {
		t.Fatalf("unexpected push result: %s", res.out)
	}

	// 临时服务应当已关闭
	time.Sleep(30 * time.Millisecond)
	if afterResp, afterErr := http.Get(tempURL); afterErr == nil {
		_ = afterResp.Body.Close()
		t.Fatalf("expected ephemeral asset server to shut down after review, got status %d", afterResp.StatusCode)
	}
}

func TestStorageCheckWithMockRustFSDirectUpload(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	objects := map[string][]byte{}
	directPutSeen := false

	mockS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isHeaderSigned := strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=probe-ak/")
		isQuerySigned := r.URL.Query().Get("X-Amz-Algorithm") == "AWS4-HMAC-SHA256" &&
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
			if isQuerySigned {
				directPutSeen = true
			}
			body, _ := io.ReadAll(r.Body)
			objects[key] = body
			w.WriteHeader(http.StatusOK)
		case http.MethodHead:
			if _, ok := objects[key]; !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer mockS3.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfg := core.DefaultConfig()
	cfg.Storage.Driver = "s3"
	cfg.Storage.S3.Endpoint = mockS3.URL
	cfg.Storage.S3.Bucket = "bench-probe"
	cfg.Storage.S3.AccessKey = "probe-ak"
	cfg.Storage.S3.SecretKey = "probe-sk"
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}

	var outBuf, errBuf bytes.Buffer
	if err := runCLI([]string{"storage", "check", "--config", cfgPath, "--json"}, cliIO{
		in:  strings.NewReader(""),
		out: &outBuf,
		err: &errBuf,
	}); err != nil {
		t.Fatalf("askify storage check failed: %v (stderr=%s)", err, errBuf.String())
	}

	if !directPutSeen {
		t.Fatal("expected storage check to exercise S3 presigned direct PUT")
	}
	if !strings.Contains(outBuf.String(), `"probe_mode": "s3-direct-presigned-put"`) {
		t.Fatalf("unexpected storage check output: %s", outBuf.String())
	}
}
