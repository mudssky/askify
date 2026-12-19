package session

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveClaudeByEnvSessionID(t *testing.T) {
	home := t.TempDir()
	cwd := filepath.Join(home, "work", "demo")
	encoded := encodeCWDVariants(cwd)[0]
	projDir := filepath.Join(home, ".claude", "projects", encoded)
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}

	sessID := "11111111-2222-3333-4444-555555555555"
	jsonl := `{"type":"mode","mode":"normal","sessionId":"` + sessID + `"}` + "\n" +
		`{"type":"user","timestamp":"2026-12-19T12:00:00Z","cwd":"` + cwd + `","message":{"role":"user","content":"帮我评估鉴权方案"}}` + "\n" +
		`{"type":"assistant","timestamp":"2026-12-19T12:00:05Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"internal"},{"type":"text","text":"建议采用 Cookie + Bearer 双轨鉴权。"}]}}` + "\n"
	if err := os.WriteFile(filepath.Join(projDir, sessID+".jsonl"), []byte(jsonl), 0o600); err != nil {
		t.Fatalf("write claude session failed: %v", err)
	}

	sc := Resolve(context.Background(), Options{
		HomeDir: home,
		CWD:     cwd,
		Env: func(k string) string {
			if k == "CLAUDE_CODE_SESSION_ID" {
				return sessID
			}
			return ""
		},
	})
	if sc == nil {
		t.Fatal("expected resolved claude session, got nil")
	}
	if sc.Agent != "claude" || sc.SessionID != sessID || sc.MatchedBy != "env:CLAUDE_CODE_SESSION_ID" {
		t.Fatalf("unexpected session metadata: %+v", sc)
	}
	if len(sc.Turns) != 2 || sc.Turns[0].Role != "user" || sc.Turns[1].Text != "建议采用 Cookie + Bearer 双轨鉴权。" {
		t.Fatalf("unexpected parsed turns: %+v", sc.Turns)
	}
}

func TestResolveCodexAndOmpPiAndZcode(t *testing.T) {
	// 1. Codex by CWD + session_meta
	home := t.TempDir()
	cwd := filepath.Join(home, "repo-a")
	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "19")
	_ = os.MkdirAll(codexDir, 0o755)
	codexBody := `{"timestamp":"2026-12-19T10:00:00Z","type":"session_meta","payload":{"id":"codex-001","cwd":"` + cwd + `"}}` + "\n" +
		`{"timestamp":"2026-12-19T10:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"检查并发队列排序"}]}}` + "\n" +
		`{"timestamp":"2026-12-19T10:00:04Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"默认使用 priority_fifo，升级项自动置顶。"}]}}` + "\n"
	_ = os.WriteFile(filepath.Join(codexDir, "rollout-1.jsonl"), []byte(codexBody), 0o600)

	codexRes := Resolve(context.Background(), Options{
		HomeDir:   home,
		CWD:       cwd,
		AgentHint: "codex",
		Env:       func(string) string { return "" },
	})
	if codexRes == nil || codexRes.Agent != "codex" || len(codexRes.Turns) != 2 {
		t.Fatalf("codex resolve failed: %+v", codexRes)
	}

	// 2. omp / pi 格式解析
	ompHome := t.TempDir()
	ompCWD := filepath.Join(ompHome, "projects", "demo")
	ompDir := filepath.Join(ompHome, ".omp", "agent", "sessions", encodeCWDVariants(ompCWD)[0])
	_ = os.MkdirAll(ompDir, 0o755)
	ompBody := `{"type":"session","version":3,"id":"omp-abc","cwd":"` + ompCWD + `"}` + "\n" +
		`{"type":"message","timestamp":"2026-12-19T11:00:00Z","message":{"role":"user","content":"对比两版原型"}}` + "\n" +
		`{"type":"message","timestamp":"2026-12-19T11:00:03Z","message":{"role":"assistant","content":[{"type":"text","text":"已推送两版原型供挑选"}]}}` + "\n"
	_ = os.WriteFile(filepath.Join(ompDir, "2026-12-19_omp-abc.jsonl"), []byte(ompBody), 0o600)

	ompRes := Resolve(context.Background(), Options{
		HomeDir:   ompHome,
		CWD:       ompCWD,
		AgentHint: "omp",
		Env:       func(string) string { return "" },
	})
	if ompRes == nil || ompRes.Agent != "omp" || ompRes.SessionID != "omp-abc" || len(ompRes.Turns) != 2 {
		t.Fatalf("omp resolve failed: %+v", ompRes)
	}

	// 3. zcode rollout 格式解析
	zHome := t.TempDir()
	zDir := filepath.Join(zHome, ".zcode", "cli", "rollout")
	_ = os.MkdirAll(zDir, 0o755)
	zBody := `{"type":"model_io","completedAt":"2026-12-19T12:00:00Z","request":{"messages":[{"role":"user","content":"请重构路由层"}]},"response":{"text":"我先确认是否需要兼容旧 URL。"}}` + "\n"
	_ = os.WriteFile(filepath.Join(zDir, "model-io-sess_z123.jsonl"), []byte(zBody), 0o600)

	zRes := Resolve(context.Background(), Options{
		HomeDir:   zHome,
		CWD:       filepath.Join(zHome, "any"),
		AgentHint: "zcode",
		Env:       func(string) string { return "" },
	})
	if zRes == nil || zRes.Agent != "zcode" || len(zRes.Turns) != 2 {
		t.Fatalf("zcode resolve failed: %+v", zRes)
	}
}

func TestResolveAgentsViewHTTPFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/sessions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sessions": []map[string]any{
					{"id": "av-sess-1", "agent": "cursor"},
				},
			})
		case "/api/v1/sessions/av-sess-1/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"messages": []map[string]any{
					{"role": "user", "content": "请检查接口文档", "timestamp": "2026-12-19T12:10:00Z"},
					{"role": "assistant", "content": "发现两处字段命名不一致", "timestamp": "2026-12-19T12:10:04Z"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	sc := Resolve(context.Background(), Options{
		HomeDir:       t.TempDir(),
		CWD:           "/tmp/unmatched-project",
		AgentsViewURL: srv.URL,
		Env:           func(string) string { return "" },
	})
	if sc == nil || sc.MatchedBy != "agentsview" || sc.Agent != "cursor" || len(sc.Turns) != 2 {
		t.Fatalf("agentsview fallback failed: %+v", sc)
	}
}
