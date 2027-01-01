package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mudssky/askify/internal/core"
)

func TestNoticeInboxCRUDAndMCPNotifyTool(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	srv := New(Options{Store: store})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// 1. 通过 MCP tools/call 调用 askify_notify 创建与折叠通知
	mcpReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "askify_notify",
			"arguments": map[string]any{
				"title":      "部署完成",
				"body":       "v0.4.0 已上线",
				"level":      "success",
				"project":    "askify",
				"dedupe_key": "deploy:askify",
			},
		},
	}
	rawMCP, _ := json.Marshal(mcpReq)
	httpReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", bytes.NewReader(rawMCP))
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		t.Fatalf("POST /mcp: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected MCP status %d", resp.StatusCode)
	}
	var rpcResp struct {
		Result struct {
			IsError           bool        `json:"isError"`
			StructuredContent core.Notice `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rpcResp); err != nil {
		t.Fatalf("decode MCP response: %v", err)
	}
	if rpcResp.Result.IsError || rpcResp.Result.StructuredContent.ID == "" || rpcResp.Result.StructuredContent.Source != "mcp" {
		t.Fatalf("unexpected MCP notify result: %+v", rpcResp.Result)
	}
	noticeID := rpcResp.Result.StructuredContent.ID

	// 2. 再发一条同 dedupe_key，应折叠为 occurrence_count=2
	resp2, err := http.Post(ts.URL+"/api/notices", "application/json", bytes.NewBufferString(`{
		"title": "部署完成",
		"body": "v0.4.1 已上线",
		"level": "success",
		"project": "askify",
		"dedupe_key": "deploy:askify"
	}`))
	if err != nil {
		t.Fatalf("POST /api/notices: %v", err)
	}
	defer resp2.Body.Close()
	var folded core.Notice
	if err := json.NewDecoder(resp2.Body).Decode(&folded); err != nil {
		t.Fatalf("decode folded notice: %v", err)
	}
	if folded.ID != noticeID || folded.OccurrenceCount != 2 {
		t.Fatalf("expected folded notice %s count=2, got %+v", noticeID, folded)
	}

	// 再发一条 error 通知用于筛选与全部已读测试
	respErr, err := http.Post(ts.URL+"/api/notices", "application/json", bytes.NewBufferString(`{
		"title": "数据库告警",
		"level": "error",
		"project": "ops"
	}`))
	if err != nil {
		t.Fatalf("POST /api/notices error: %v", err)
	}
	_ = respErr.Body.Close()

	// 3. GET /api/notices 过滤与未读数校验
	listResp, err := http.Get(ts.URL + "/api/notices?unread=true&level=error")
	if err != nil {
		t.Fatalf("GET /api/notices: %v", err)
	}
	defer listResp.Body.Close()
	var listData core.NoticeListResult
	if err := json.NewDecoder(listResp.Body).Decode(&listData); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if listData.Total != 1 || listData.UnreadCount != 2 || len(listData.Notices) != 1 {
		t.Fatalf("unexpected filtered list: %+v", listData)
	}

	// 4. 标单条已读
	readResp, err := http.Post(ts.URL+"/api/notices/"+noticeID+"/read", "application/json", bytes.NewBufferString(`{"read":true}`))
	if err != nil {
		t.Fatalf("POST read: %v", err)
	}
	defer readResp.Body.Close()
	var readPayload struct {
		Notice      core.Notice `json:"notice"`
		UnreadCount int         `json:"unread_count"`
	}
	if err := json.NewDecoder(readResp.Body).Decode(&readPayload); err != nil {
		t.Fatalf("decode read: %v", err)
	}
	if !readPayload.Notice.Read || readPayload.UnreadCount != 1 {
		t.Fatalf("unexpected read payload: %+v", readPayload)
	}

	// 5. 一键全部已读
	allResp, err := http.Post(ts.URL+"/api/notices/read-all", "application/json", nil)
	if err != nil {
		t.Fatalf("POST read-all: %v", err)
	}
	defer allResp.Body.Close()
	var allPayload struct {
		Updated     int `json:"updated"`
		UnreadCount int `json:"unread_count"`
	}
	if err := json.NewDecoder(allResp.Body).Decode(&allPayload); err != nil {
		t.Fatalf("decode read-all: %v", err)
	}
	if allPayload.Updated != 1 || allPayload.UnreadCount != 0 {
		t.Fatalf("unexpected read-all payload: %+v", allPayload)
	}

	// 6. 仅清空已读通知
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/notices?read_only=true", nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE /api/notices: %v", err)
	}
	defer delResp.Body.Close()
	var delPayload struct {
		Removed     int  `json:"removed"`
		ReadOnly    bool `json:"read_only"`
		UnreadCount int  `json:"unread_count"`
	}
	if err := json.NewDecoder(delResp.Body).Decode(&delPayload); err != nil {
		t.Fatalf("decode delete: %v", err)
	}
	if delPayload.Removed != 2 || !delPayload.ReadOnly || delPayload.UnreadCount != 0 {
		t.Fatalf("unexpected clear payload: %+v", delPayload)
	}
}
