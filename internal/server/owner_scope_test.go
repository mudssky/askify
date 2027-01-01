package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mudssky/askify/internal/core"
)

func TestOwnerScopedOperations(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	auth := store.Auth()
	createUser := func(name string, role core.UserRole) string {
		t.Helper()
		u, err := auth.CreateUser(t.Context(), core.CreateUserInput{Username: name, Password: strings.Repeat(name, 4), Role: role})
		if err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	alice := createUser("alice", core.UserRoleAdmin)
	bob := createUser("bob", core.UserRoleMember)
	pat, err := auth.CreatePersonalToken(t.Context(), bob, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Options{Store: store, Auth: core.AuthConfig{Mode: core.AuthModeMultiUser}})
	request := func(t *testing.T, method, path, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+pat.Plaintext)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	t.Run("MCP and HTTP share the same owner scope", func(t *testing.T) {
		call := func(name, args string, wantErr bool) string {
			t.Helper()
			raw := request(t, http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`, http.StatusOK)
			var resp struct {
				Result *struct {
					IsError           bool
					StructuredContent json.RawMessage
				}
			}
			if err := json.Unmarshal([]byte(raw), &resp); err != nil || resp.Result == nil || resp.Result.IsError != wantErr {
				t.Fatalf("MCP result: %s", raw)
			}
			return string(resp.Result.StructuredContent)
		}
		a, err := store.CreateItem(core.CreateItemRequest{OwnerUserID: alice, Kind: core.KindAsk, Title: "Alice"})
		if err != nil {
			t.Fatal(err)
		}
		b, err := store.CreateItem(core.CreateItemRequest{OwnerUserID: bob, Kind: core.KindAsk, Title: "Bob"})
		if err != nil {
			t.Fatal(err)
		}
		call("askify_reply", `{"id":"`+a.ID+`","escalate":true}`, true)
		call("askify_reply", `{"id":"`+a.ID+`","decision":"answered"}`, true)
		if item, _ := store.GetItem(a.ID); item.Escalated || item.Status != core.StatusPending {
			t.Fatal("foreign item changed")
		}
		if _, err := store.SubmitFeedback(a.ID, core.Feedback{Decision: core.StatusAnswered}); err != nil {
			t.Fatal(err)
		}
		call("askify_reply", `{"id":"`+b.ID+`","decision":"answered"}`, false)
		for _, result := range []string{
			request(t, http.MethodPost, "/api/items/collect", `{"peek":true}`, http.StatusOK),
			call("askify_collect", "{}", false),
		} {
			if strings.Contains(result, a.ID) || !strings.Contains(result, b.ID) {
				t.Fatalf("unexpected receipts: %s", result)
			}
		}
		if item, _ := store.GetItem(a.ID); item.CollectedAt != nil {
			t.Fatal("foreign receipt consumed")
		}
		if item, _ := store.GetItem(b.ID); item.CollectedAt == nil {
			t.Fatal("own receipt not consumed")
		}
	})
	t.Run("shared blob metadata stays scoped", func(t *testing.T) {
		create := func(owner, title string) *core.StandaloneArtifact {
			t.Helper()
			art, err := store.CreateArtifact(core.CreateArtifactRequest{OwnerUserID: owner, Title: title, RefType: core.RefBlob, Ref: "f-1234567890abcdef1234567890abcdef", Tags: []string{title}})
			if err != nil {
				t.Fatal(err)
			}
			return art
		}
		b := create(bob, "bob-public")
		create(alice, "alice-private")
		link, err := store.CreateShareLink(core.CreateShareLinkRequest{OwnerUserID: bob, TargetKind: core.ShareTargetArtifact, TargetID: b.ID})
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/api/share/" + link.Link.ShortCode, "/api/artifacts/" + b.ID} {
			body := request(t, http.MethodGet, path, "", http.StatusOK)
			if !strings.Contains(body, "bob-public") || strings.Contains(body, "alice-private") {
				t.Fatalf("unexpected metadata: %s", body)
			}
		}
		legacy, err := store.CreateShareLink(core.CreateShareLinkRequest{TargetKind: core.ShareTargetArtifact, TargetID: b.ID})
		if err != nil {
			t.Fatal(err)
		}
		request(t, http.MethodGet, "/api/share/"+legacy.Link.ShortCode, "", http.StatusNotFound)
	})
	t.Run("artifact and share ownership", func(t *testing.T) {
		create := func(owner string) *core.StandaloneArtifact {
			t.Helper()
			a, err := store.CreateArtifact(core.CreateArtifactRequest{OwnerUserID: owner, Title: "note", RefType: core.RefInline, Content: "text"})
			if err != nil {
				t.Fatal(err)
			}
			return a
		}
		share := func(a *core.StandaloneArtifact) *core.ShareLink {
			t.Helper()
			res, err := store.CreateShareLink(core.CreateShareLinkRequest{OwnerUserID: a.OwnerUserID, TargetID: a.ID, TargetKind: core.ShareTargetArtifact})
			if err != nil {
				t.Fatal(err)
			}
			return res.Link
		}
		a, b := create(alice), create(bob)
		sa, sb := share(a), share(b)
		request(t, http.MethodGet, "/api/artifacts/"+a.ID+"/download", "", http.StatusNotFound)
		request(t, http.MethodGet, "/api/artifacts/"+b.ID+"/download", "", http.StatusOK)
		request(t, http.MethodPost, "/api/shares", `{"target_kind":"artifact","target_id":"`+a.ID+`"}`, http.StatusNotFound)
		request(t, http.MethodPost, "/api/shares", `{"target_kind":"compare","compare_artifact_ids":["`+a.ID+`","`+b.ID+`"]}`, http.StatusNotFound)
		request(t, http.MethodGet, "/api/shares/"+sa.ID+"/analytics", "", http.StatusNotFound)
		request(t, http.MethodPost, "/api/shares/"+sa.ID+"/renew", "{}", http.StatusNotFound)
		request(t, http.MethodPost, "/api/shares/batch-revoke", `{"ids":["`+sb.ID+`","`+sa.ID+`"]}`, http.StatusNotFound)
		for _, id := range []string{sa.ID, sb.ID} {
			if link, _ := store.GetShareLinkByID(id); link.RevokedAt != nil || link.ExpiresAt != nil {
				t.Fatal("share changed after rejected request")
			}
		}
		request(t, http.MethodGet, "/api/shares/"+sb.ID+"/analytics", "", http.StatusOK)
		for range 500 {
			create(bob)
		}
		request(t, http.MethodGet, "/api/artifacts/"+b.ID, "", http.StatusOK)
		request(t, http.MethodGet, "/api/artifacts/"+a.ID, "", http.StatusNotFound)
	})
}
