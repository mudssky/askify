package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mudssky/askify/internal/core"
)

type testJSONRPCResponse struct {
	JSONRPC string            `json:"jsonrpc"`
	ID      json.RawMessage   `json:"id,omitempty"`
	Result  any               `json:"result,omitempty"`
	Error   *testJSONRPCError `json:"error,omitempty"`
}

type testJSONRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func doMCPRequest(t *testing.T, srv *Server, path string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var body []byte
	switch v := payload.(type) {
	case string:
		body = []byte(v)
	case []byte:
		body = v
	default:
		var err error
		body, err = json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal mcp payload: %v", err)
		}
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestMCPToolGroupsFilteringAndQueryOverride(t *testing.T) {
	t.Parallel()
	srv, _ := newTestServer(t, "")

	listToolNames := func(path string) map[string]bool {
		t.Helper()
		rec := doMCPRequest(t, srv, path, map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/list",
			"params":  map[string]any{},
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("POST %s status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		var resp struct {
			Result struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode tools/list: %v (body=%s)", err, rec.Body.String())
		}
		names := make(map[string]bool, len(resp.Result.Tools))
		for _, tool := range resp.Result.Tools {
			names[tool.Name] = true
		}
		return names
	}

	// 1. 默认全开：core + artifacts + tasks 共 17 个工具
	allTools := listToolNames("/mcp")
	if len(allTools) != 17 {
		t.Fatalf("expected 17 default MCP tools, got %d: %+v", len(allTools), allTools)
	}
	if !allTools["askify_ask"] || !allTools["askify_push_artifact"] || !allTools["askify_task_create"] {
		t.Fatalf("expected tools from all 3 groups, got %+v", allTools)
	}

	// 2. 客户端通过 ?groups=core 仅订阅核心组（6 个工具）
	coreOnly := listToolNames("/mcp?groups=core")
	if len(coreOnly) != 6 || !coreOnly["askify_ask"] || !coreOnly["askify_notify"] || coreOnly["askify_push_artifact"] || coreOnly["askify_task_list"] {
		t.Fatalf("unexpected core-only tool set: %+v", coreOnly)
	}

	// 3. 客户端通过 ?groups=core,artifacts 订阅 8 个工具
	coreAndArtifacts := listToolNames("/mcp?groups=core,artifacts")
	if len(coreAndArtifacts) != 8 || !coreAndArtifacts["askify_list_artifacts"] || coreAndArtifacts["askify_task_list"] {
		t.Fatalf("unexpected core+artifacts tool set: %+v", coreAndArtifacts)
	}

	// 4. 持久化修改 ModeConfig.MCPToolGroups（仅开启 core），默认 /mcp 动态收敛生效
	mode := srv.store.GetMode()
	mode.MCPToolGroups = &core.MCPToolGroupsConfig{
		Core:      true,
		Artifacts: false,
		Tasks:     false,
	}
	if _, err := srv.store.SetMode(mode); err != nil {
		t.Fatalf("SetMode: %v", err)
	}

	afterMode := listToolNames("/mcp")
	if len(afterMode) != 6 || afterMode["askify_push_artifact"] || afterMode["askify_task_create"] {
		t.Fatalf("expected persisted core-only MCP tools, got %+v", afterMode)
	}

	// 5. 即使服务端默认收敛，客户端仍可用 ?groups=all 显式覆盖
	overrideAll := listToolNames("/mcp?groups=all")
	if len(overrideAll) != 17 {
		t.Fatalf("expected ?groups=all override to restore all 17 tools, got %d", len(overrideAll))
	}
}
