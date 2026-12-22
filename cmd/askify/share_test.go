package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/server"
)

func TestCLIShareWorkflowAndGuideShare(t *testing.T) {
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := server.New(server.Options{Store: store, Version: "test"})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	// 1. askify guide share 输出 ELI5 与拍板风格卡
	var guideOut, guideErr bytes.Buffer
	if err := runCLI([]string{"guide", "share"}, cliIO{in: strings.NewReader(""), out: &guideOut, err: &guideErr}); err != nil {
		t.Fatalf("guide share failed: %v", err)
	}
	if !strings.Contains(guideOut.String(), "eli5") || !strings.Contains(guideOut.String(), "askify share create") {
		t.Fatalf("guide share output missing expected sections: %s", guideOut.String())
	}

	// 2. 一步 askify ask --share signoff --no-wait 生成 Ask + 免密一次性拍板链接
	var askOut, askErr bytes.Buffer
	err = runCLI([]string{
		"ask", "首页风格确认",
		"-o", "s1:暖纸版（推荐）",
		"-o", "s2:极简版",
		"--share", "signoff",
		"--share-label", "产品确认",
		"--share-passcode", "auto",
		"--no-wait",
		"--no-session",
		"--server", ts.URL,
	}, cliIO{in: strings.NewReader(""), out: &askOut, err: &askErr})
	if err != nil {
		t.Fatalf("ask --share failed: %v (stderr=%s)", err, askErr.String())
	}
	var askRes struct {
		Item  core.Item        `json:"item"`
		Share cliShareLinkResp `json:"share"`
	}
	if err := json.Unmarshal(askOut.Bytes(), &askRes); err != nil {
		t.Fatalf("decode ask --share json: %v (out=%s)", err, askOut.String())
	}
	if askRes.Item.ID == "" || askRes.Share.ID == "" || len(askRes.Share.Passcode) != 4 || !strings.Contains(askRes.Share.DirectURL, "#code=") {
		t.Fatalf("unexpected ask --share result: %+v", askRes)
	}

	// 3. share list & share votes & share revoke
	var listOut, listErr bytes.Buffer
	if err := runCLI([]string{"share", "list", "--item", askRes.Item.ID, "--server", ts.URL}, cliIO{in: strings.NewReader(""), out: &listOut, err: &listErr}); err != nil {
		t.Fatalf("share list failed: %v", err)
	}
	if !strings.Contains(listOut.String(), askRes.Share.ID) {
		t.Fatalf("share list missing created share %s: %s", askRes.Share.ID, listOut.String())
	}

	var revokeOut, revokeErr bytes.Buffer
	if err := runCLI([]string{"share", "revoke", askRes.Share.ID, "--server", ts.URL}, cliIO{in: strings.NewReader(""), out: &revokeOut, err: &revokeErr}); err != nil {
		t.Fatalf("share revoke failed: %v", err)
	}
	if !strings.Contains(revokeOut.String(), "revoked "+askRes.Share.ID) {
		t.Fatalf("unexpected share revoke output: %s", revokeOut.String())
	}
}
