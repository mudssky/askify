package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

func TestPublicShareDomainIsolationAndVotingFlow(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	blobs, err := blob.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}
	sharedMeta, err := blobs.PutFile(t.Context(), "proto.html", "text/html; charset=utf-8", strings.NewReader("<h1>Shared Prototype</h1>"), 1024*1024)
	if err != nil {
		t.Fatalf("PutFile shared: %v", err)
	}
	secretMeta, err := blobs.PutFile(t.Context(), "secret.txt", "text/plain", strings.NewReader("TOP_SECRET_UNSHARED"), 1024*1024)
	if err != nil {
		t.Fatalf("PutFile secret: %v", err)
	}

	it, err := store.CreateItem(core.CreateItemRequest{
		Kind:    core.KindAsk,
		Title:   "官网首屏选型",
		Summary: "请选出最舒服的版本",
		Host:    "private-dev-host",
		Project: "internal-secret-project",
		Session: &core.SessionContext{
			Agent: "claude",
			CWD:   "/private/secret/path",
			Turns: []core.SessionTurn{{Role: "user", Text: "PRIVATE_CONVERSATION_MUST_NOT_LEAK"}},
		},
		Ask: &core.AskSpec{
			Options: []core.AskOption{
				{
					Key:     "s1",
					Label:   "方案 S1",
					Preview: &core.MediaAsset{Kind: "html", RefType: core.RefBlob, Ref: sharedMeta.ID, AssetID: sharedMeta.ID, Label: "s1.html"},
				},
				{Key: "s2", Label: "方案 S2"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	webFS := fstest.MapFS{
		"index.html":            {Data: []byte(`<!doctype html><html><body>main-workbench</body></html>`)},
		"share.html":            {Data: []byte(`<!doctype html><html><body>public-share-app</body></html>`)},
		"assets/share-chunk.js": {Data: []byte(`console.log("share")`)},
	}

	const adminToken = "super-secret-admin-token"
	srv := New(Options{
		Store:   store,
		Blobs:   blobs,
		Token:   adminToken,
		Version: "test",
		WebFS:   webFS,
	})

	// 1. 管理端创建分享链接必须校验主 Token
	unauthCreate := httptest.NewRecorder()
	srv.ServeHTTP(unauthCreate, httptest.NewRequest(http.MethodPost, "/api/shares", strings.NewReader(`{"target_id":"`+it.ID+`"}`)))
	if unauthCreate.Code != http.StatusUnauthorized {
		t.Fatalf("POST /api/shares without token expected 401, got %d", unauthCreate.Code)
	}

	// 带主 Token 创建带自动提取码的投票链接
	createBody := `{"target_kind":"ask","target_id":"` + it.ID + `","mode":"vote","auto_passcode":true,"max_visits":10}`
	createReq := httptest.NewRequest(http.MethodPost, "/api/shares", strings.NewReader(createBody))
	createReq.Header.Set("Authorization", "Bearer "+adminToken)
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/shares expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		ID        string `json:"id"`
		ShortCode string `json:"short_code"`
		Passcode  string `json:"passcode"`
		DirectURL string `json:"direct_url"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create share response: %v", err)
	}
	if created.ShortCode == "" || len(created.Passcode) != 4 || !strings.Contains(created.DirectURL, "#code=") {
		t.Fatalf("unexpected created share payload: %+v", created)
	}

	// 2. 公开分享域免主 Token 可访问 /s/{code} 和静态 /assets/*，但主工作台和私有 API 严格 401
	for _, pubPath := range []string{"/s/" + created.ShortCode, "/assets/share-chunk.js"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, pubPath, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("public route %s expected 200 without admin token, got %d", pubPath, rec.Code)
		}
	}
	for _, privPath := range []string{"/", "/api/items", "/api/shares", "/api/blobs/" + sharedMeta.ID, "/api/blobs/" + secretMeta.ID} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, privPath, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("private route %s expected 401 without admin token, got %d", privPath, rec.Code)
		}
	}

	// 3. 未输安全码前：GET /api/share/{code} 不暴露 item 正文，媒体代理返回 403
	lockedRec := httptest.NewRecorder()
	srv.ServeHTTP(lockedRec, httptest.NewRequest(http.MethodGet, "/api/share/"+created.ShortCode, nil))
	if lockedRec.Code != http.StatusOK {
		t.Fatalf("GET locked share expected 200, got %d", lockedRec.Code)
	}
	if strings.Contains(lockedRec.Body.String(), "官网首屏选型") {
		t.Fatalf("locked share must NOT leak item title before passcode unlock: %s", lockedRec.Body.String())
	}
	lockedMedia := httptest.NewRecorder()
	srv.ServeHTTP(lockedMedia, httptest.NewRequest(http.MethodGet, "/api/share/"+created.ShortCode+"/media/"+sharedMeta.ID, nil))
	if lockedMedia.Code != http.StatusForbidden {
		t.Fatalf("locked media proxy expected 403, got %d", lockedMedia.Code)
	}

	// 4. 错误安全码拒绝，正确安全码签发限定 Path=/api/share/{code} 的 Cookie
	badUnlock := httptest.NewRecorder()
	srv.ServeHTTP(badUnlock, httptest.NewRequest(http.MethodPost, "/api/share/"+created.ShortCode+"/unlock", strings.NewReader(`{"passcode":"wrong"}`)))
	if badUnlock.Code != http.StatusForbidden {
		t.Fatalf("wrong passcode expected 403, got %d", badUnlock.Code)
	}

	okUnlock := httptest.NewRecorder()
	srv.ServeHTTP(okUnlock, httptest.NewRequest(http.MethodPost, "/api/share/"+created.ShortCode+"/unlock", strings.NewReader(`{"passcode":"`+created.Passcode+`"}`)))
	if okUnlock.Code != http.StatusOK {
		t.Fatalf("valid passcode expected 200, got %d: %s", okUnlock.Code, okUnlock.Body.String())
	}
	passCookies := okUnlock.Result().Cookies()
	if len(passCookies) == 0 || passCookies[0].Path != "/api/share/"+created.ShortCode {
		t.Fatalf("expected scoped pass cookie Path=/api/share/%s, got %+v", created.ShortCode, passCookies)
	}

	// 5. 解锁后读取公开详情：验证敏感字段（host/session/project）被物理剥离
	openReq := httptest.NewRequest(http.MethodGet, "/api/share/"+created.ShortCode, nil)
	openReq.AddCookie(passCookies[0])
	openRec := httptest.NewRecorder()
	srv.ServeHTTP(openRec, openReq)
	if openRec.Code != http.StatusOK {
		t.Fatalf("unlocked GET share expected 200, got %d", openRec.Code)
	}
	openBody := openRec.Body.String()
	for _, forbidden := range []string{"private-dev-host", "PRIVATE_CONVERSATION_MUST_NOT_LEAK", "internal-secret-project", "/private/secret/path"} {
		if strings.Contains(openBody, forbidden) {
			t.Fatalf("public share DTO leaked sensitive string %q: %s", forbidden, openBody)
		}
	}
	if !strings.Contains(openBody, "官网首屏选型") {
		t.Fatalf("unlocked public share missing item title: %s", openBody)
	}

	// 6. 公开媒体代理：可读取绑定资产，严禁越权读取未分享的 secretMeta
	okMediaReq := httptest.NewRequest(http.MethodGet, "/api/share/"+created.ShortCode+"/media/"+sharedMeta.ID, nil)
	okMediaReq.AddCookie(passCookies[0])
	okMediaRec := httptest.NewRecorder()
	srv.ServeHTTP(okMediaRec, okMediaReq)
	if okMediaRec.Code != http.StatusOK || !strings.Contains(okMediaRec.Body.String(), "Shared Prototype") {
		t.Fatalf("shared media proxy failed: code=%d body=%q", okMediaRec.Code, okMediaRec.Body.String())
	}

	badMediaReq := httptest.NewRequest(http.MethodGet, "/api/share/"+created.ShortCode+"/media/"+secretMeta.ID, nil)
	badMediaReq.AddCookie(passCookies[0])
	badMediaRec := httptest.NewRecorder()
	srv.ServeHTTP(badMediaRec, badMediaReq)
	if badMediaRec.Code != http.StatusNotFound {
		t.Fatalf("unshared blob MUST be rejected with 404, got %d body=%q", badMediaRec.Code, badMediaRec.Body.String())
	}

	// 7. 访客投票 + 所有者查看全员明细 + 标记设备别名
	votePayload := bytes.NewBufferString(`{"option_key":"s1","voter_label":"林同学","note":"暖纸真舒服","device_fp":"fp-guest-1"}`)
	voteReq := httptest.NewRequest(http.MethodPost, "/api/share/"+created.ShortCode+"/vote", votePayload)
	voteReq.AddCookie(passCookies[0])
	voteRec := httptest.NewRecorder()
	srv.ServeHTTP(voteRec, voteReq)
	if voteRec.Code != http.StatusOK {
		t.Fatalf("POST vote expected 200, got %d: %s", voteRec.Code, voteRec.Body.String())
	}

	// 所有者查明细并标记设备
	detailReq := httptest.NewRequest(http.MethodGet, "/api/items/"+it.ID+"/share-votes", nil)
	detailReq.Header.Set("Authorization", "Bearer "+adminToken)
	detailRec := httptest.NewRecorder()
	srv.ServeHTTP(detailRec, detailReq)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("GET share-votes expected 200, got %d", detailRec.Code)
	}
	var detail struct {
		Votes []core.ShareVote `json:"votes"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &detail); err != nil || len(detail.Votes) != 1 {
		t.Fatalf("expected 1 vote in detail, got err=%v votes=%+v", err, detail.Votes)
	}

	aliasReq := httptest.NewRequest(http.MethodPut, "/api/share-devices/"+detail.Votes[0].DeviceFPHash, strings.NewReader(`{"alias":"林设计 · Mac"}`))
	aliasReq.Header.Set("Authorization", "Bearer "+adminToken)
	aliasRec := httptest.NewRecorder()
	srv.ServeHTTP(aliasRec, aliasReq)
	if aliasRec.Code != http.StatusOK {
		t.Fatalf("PUT share-devices expected 200, got %d: %s", aliasRec.Code, aliasRec.Body.String())
	}

	// 8. 暴力撞安全码触发滑动窗口 429 限流
	got429 := false
	for range shareMaxUnlockAttemptsMin + 3 {
		req := httptest.NewRequest(http.MethodPost, "/api/share/"+created.ShortCode+"/unlock", strings.NewReader(`{"passcode":"nope"}`))
		req.RemoteAddr = "198.51.100.42:12345"
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("expected unlock brute-force attempts to hit 429 rate limit")
	}
}

func TestLastShareVisitCanFinish(t *testing.T) {
	t.Parallel()
	srv, store, blobs, _ := newReadonlyShareTestServer(t)
	meta, err := blobs.PutFile(t.Context(), "doc.txt", "text/plain", strings.NewReader("note"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	item, err := store.CreateItem(core.CreateItemRequest{Kind: core.KindAsk, Title: "review", Ask: &core.AskSpec{
		Attachments: []core.MediaAsset{{RefType: core.RefBlob, Ref: meta.ID, AssetID: meta.ID, Kind: "file"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	link, err := store.CreateShareLink(core.CreateShareLinkRequest{TargetID: item.ID, Mode: core.ShareModeVote, MaxVisits: 1})
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/share/" + link.Link.ShortCode
	request := func(path string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		method := http.MethodGet
		if path == "/vote" {
			method = http.MethodPost
		}
		req := httptest.NewRequest(method, base+path, strings.NewReader(`{"option_key":"approved"}`))
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s: got %d want %d: %s", path, rec.Code, status, rec.Body.String())
		}
		return rec
	}
	first := request("", nil, http.StatusOK)
	response := first.Result()
	defer response.Body.Close()
	cookies := response.Cookies()
	if len(cookies) != 1 || cookies[0].Name != shareVoterCookieName {
		t.Fatal("missing visitor cookie")
	}
	visitor := cookies[0]
	media := "/media/" + meta.ID
	request(media, nil, http.StatusGone)
	request("/vote", nil, http.StatusGone)
	request(media, visitor, http.StatusOK)
	request("/vote", visitor, http.StatusOK)
	if followup := request("?count=0", visitor, http.StatusOK); !strings.Contains(followup.Body.String(), `"my_vote"`) {
		t.Fatal("lost vote on result refresh")
	}
	if other := request("", nil, http.StatusOK); strings.Contains(other.Body.String(), `"item"`) {
		t.Fatal("unexpected new visit")
	}
	if _, err := store.RevokeShareLink(link.Link.ID); err != nil {
		t.Fatal(err)
	}
	request(media, visitor, http.StatusGone)
	request("/vote", visitor, http.StatusGone)
}
