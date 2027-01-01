package core

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDeliverOutboundDingTalkWebhookAndNtfy(t *testing.T) {
	t.Parallel()
	// 1. 钉钉自定义机器人（带加签 Secret 与 errcode 校验）
	var gotTimestamp, gotSign string
	var dtBody map[string]any
	dtSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTimestamp = r.URL.Query().Get("timestamp")
		gotSign = r.URL.Query().Get("sign")
		_ = json.NewDecoder(r.Body).Decode(&dtBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer dtSrv.Close()

	dtRes := DeliverOutbound(context.Background(), dtSrv.Client(), OutboundChannelConfig{
		ID:      "out-dt",
		Name:    "研发群",
		Type:    OutboundTypeDingTalk,
		Enabled: true,
		URL:     dtSrv.URL + "/robot/send?access_token=demo",
		Secret:  "SECtestsecret",
	}, OutboundMessage{
		Event:    OutboundEventNoticeCreated,
		Title:    "部署完成",
		Body:     "v0.4 已上线",
		Level:    NoticeSuccess,
		Project:  "askify",
		ClickURL: "http://askify.example.com",
	})
	if !dtRes.OK {
		t.Fatalf("expected dingtalk delivery ok, got: %+v", dtRes)
	}
	if gotTimestamp == "" || gotSign == "" {
		t.Fatalf("expected signed timestamp & sign, got ts=%q sign=%q", gotTimestamp, gotSign)
	}
	mac := hmac.New(sha256.New, []byte("SECtestsecret"))
	_, _ = mac.Write([]byte(gotTimestamp + "\nSECtestsecret"))
	wantSign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if gotSign != wantSign {
		t.Fatalf("dingtalk sign mismatch: got=%q want=%q", gotSign, wantSign)
	}
	if dtBody["msgtype"] != "markdown" {
		t.Fatalf("expected markdown msgtype, got %+v", dtBody)
	}

	// 2. 通用 JSON Webhook（含自定义 Header 与 HMAC-SHA256 签名）
	var gotSig, gotCustomHeader string
	var rawWebhookBody []byte
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-Askify-Signature")
		gotCustomHeader = r.Header.Get("X-Custom-Tag")
		rawWebhookBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer whSrv.Close()

	whRes := DeliverOutbound(context.Background(), whSrv.Client(), OutboundChannelConfig{
		ID:      "out-wh",
		Name:    "Custom Hook",
		Type:    OutboundTypeWebhook,
		Enabled: true,
		URL:     whSrv.URL,
		Secret:  "hmac-secret",
		Headers: map[string]string{"X-Custom-Tag": "ops"},
	}, OutboundMessage{
		Event: OutboundEventItemCreated,
		Title: "需要人工确认",
		Level: NoticeWarn,
	})
	if !whRes.OK || whRes.StatusCode != http.StatusAccepted || gotCustomHeader != "ops" {
		t.Fatalf("unexpected webhook result: %+v header=%q", whRes, gotCustomHeader)
	}
	whMac := hmac.New(sha256.New, []byte("hmac-secret"))
	_, _ = whMac.Write(rawWebhookBody)
	if gotSig != "sha256="+hex.EncodeToString(whMac.Sum(nil)) {
		t.Fatalf("unexpected webhook signature: %q", gotSig)
	}

	// 3. ntfy 渠道
	var ntfyTitle, ntfyPriority, ntfyAuth, ntfyClick string
	ntfySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ntfyTitle = r.Header.Get("Title")
		ntfyPriority = r.Header.Get("Priority")
		ntfyAuth = r.Header.Get("Authorization")
		ntfyClick = r.Header.Get("Click")
		w.WriteHeader(http.StatusOK)
	}))
	defer ntfySrv.Close()

	ntfyRes := DeliverOutbound(context.Background(), ntfySrv.Client(), OutboundChannelConfig{
		ID:      "out-ntfy",
		Name:    "Ntfy Debug",
		Type:    OutboundTypeNtfy,
		Enabled: true,
		URL:     ntfySrv.URL + "/askify",
		Secret:  "tok-123",
	}, OutboundMessage{
		Event:    OutboundEventNoticeCreated,
		Title:    "服务异常",
		Body:     "exit code 1",
		Level:    NoticeError,
		ClickURL: "http://askify.example.com",
	})
	if !ntfyRes.OK || ntfyTitle != "服务异常" || ntfyPriority != "5" || ntfyAuth != "Bearer tok-123" || ntfyClick != "http://askify.example.com" {
		t.Fatalf("unexpected ntfy delivery: res=%+v title=%q prio=%q auth=%q click=%q", ntfyRes, ntfyTitle, ntfyPriority, ntfyAuth, ntfyClick)
	}
}

func TestQuietDigestMessageAndRedactedViews(t *testing.T) {
	t.Parallel()
	msg := BuildQuietDigestOutboundMessage([]*Notice{
		{ID: "nt-1", Title: "私密标题不应出现在汇总正文", Body: "敏感验证码 123456", Level: NoticeInfo},
		{ID: "nt-2", Title: "另一个告警", Body: "详细堆栈", Level: NoticeWarn},
	}, "http://askify.example.com/", time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC))

	if strings.Contains(msg.Body, "123456") || strings.Contains(msg.Body, "私密标题") {
		t.Fatalf("quiet digest must not leak sensitive notice body or title: %q", msg.Body)
	}
	if !strings.Contains(msg.Body, "2 条未读通知") || msg.ClickURL != "http://askify.example.com" {
		t.Fatalf("unexpected quiet digest payload: %+v", msg)
	}

	tok, err := GenerateWebhookToken()
	if err != nil || !strings.HasPrefix(tok, "whk_") || len(tok) < 20 {
		t.Fatalf("unexpected generated webhook token: %q err=%v", tok, err)
	}
	view := (InboundWebhookToken{ID: "in-1", Name: "Gatus", Enabled: true, Token: tok}).RedactedView()
	if !view.HasToken || view.TokenPreview == tok || !strings.Contains(view.TokenPreview, "••••") {
		t.Fatalf("unexpected redacted token view: %+v", view)
	}
}
