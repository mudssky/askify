package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mudssky/askify/internal/core"
)

func TestArtifactFoldersHTTPCRUDAndFiltering(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	srv := New(Options{Store: store})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	doJSON := func(method, path string, body any) *http.Response {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatalf("encode body: %v", err)
			}
		}
		req, err := http.NewRequest(method, ts.URL+path, &buf)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do %s %s: %v", method, path, err)
		}
		return resp
	}

	// 1. POST /api/artifact-folders 创建空目录
	resp := doJSON(http.MethodPost, "/api/artifact-folders", map[string]string{"path": "prototypes/homepage"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST folder status = %d, want 201", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// 2. POST /api/artifacts 带 folder_path
	resp = doJSON(http.MethodPost, "/api/artifacts", map[string]any{
		"title":       "Hero Prototype",
		"kind":        "html",
		"ref_type":    "inline",
		"content":     "<div>hero</div>",
		"folder_path": "prototypes/homepage",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST artifact status = %d, want 201", resp.StatusCode)
	}
	var created struct {
		ID         string `json:"id"`
		FolderPath string `json:"folder_path"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	_ = resp.Body.Close()
	if created.FolderPath != "prototypes/homepage" {
		t.Fatalf("created.FolderPath = %q, want prototypes/homepage", created.FolderPath)
	}

	// 3. GET /api/artifacts?folder=prototypes&folder_exact=0 vs 1
	resp = doJSON(http.MethodGet, "/api/artifacts?folder=prototypes", nil)
	var listRec core.ArtifactListResult
	if err := json.NewDecoder(resp.Body).Decode(&listRec); err != nil {
		t.Fatalf("decode listRec: %v", err)
	}
	_ = resp.Body.Close()
	if listRec.Total != 1 {
		t.Fatalf("recursive folder list total = %d, want 1", listRec.Total)
	}

	resp = doJSON(http.MethodGet, "/api/artifacts?folder=prototypes&folder_exact=1", nil)
	var listExact core.ArtifactListResult
	if err := json.NewDecoder(resp.Body).Decode(&listExact); err != nil {
		t.Fatalf("decode listExact: %v", err)
	}
	_ = resp.Body.Close()
	if listExact.Total != 0 {
		t.Fatalf("exact folder list total = %d, want 0", listExact.Total)
	}

	// 4. PATCH /api/artifact-folders 重命名
	resp = doJSON(http.MethodPatch, "/api/artifact-folders", map[string]string{
		"from": "prototypes",
		"to":   "ui-drafts",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH folder status = %d, want 200", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// 5. PATCH /api/artifacts/{id} 移动到新目录
	resp = doJSON(http.MethodPatch, "/api/artifacts/"+created.ID, map[string]any{
		"folder_path": "specs/v0.5",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH artifact folder_path status = %d, want 200", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// 6. DELETE /api/artifact-folders?path=specs 安全移除目录不删产物
	resp = doJSON(http.MethodDelete, "/api/artifact-folders?path=specs", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE folder status = %d, want 200", resp.StatusCode)
	}
	_ = resp.Body.Close()

	resp = doJSON(http.MethodGet, "/api/artifacts?folder=__unfiled__", nil)
	var listUnfiled core.ArtifactListResult
	if err := json.NewDecoder(resp.Body).Decode(&listUnfiled); err != nil {
		t.Fatalf("decode listUnfiled: %v", err)
	}
	_ = resp.Body.Close()
	if listUnfiled.Total != 1 || listUnfiled.Artifacts[0].ID != created.ID {
		t.Fatalf("expected artifact moved safely to unfiled, got %+v", listUnfiled.Artifacts)
	}
}
