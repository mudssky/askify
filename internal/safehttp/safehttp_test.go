// Synced from modules/modules/safehttp/go; edit upstream and re-sync.

package safehttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestPermittedIPPolicy(t *testing.T) {
	c := New(Config{})
	allowedPublic := []string{"93.184.216.34", "2606:2800:220:1:248:1893:25c8:1946"}
	for _, raw := range allowedPublic {
		ip := netip.MustParseAddr(raw)
		if !c.PermittedIP(ip, false) {
			t.Errorf("expected public IP %s allowed over HTTPS", raw)
		}
		if c.PermittedIP(ip, true) {
			t.Errorf("expected public IP %s blocked over plain HTTP by default", raw)
		}
	}

	blockedDefault := []string{
		"127.0.0.1",
		"::1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"0.0.0.1",
		"198.18.0.1",
		"64:ff9b::a9fe:a9fe", // NAT64 -> 169.254.169.254
		"2002:7f00:0001::1",  // 6to4 -> 127.0.0.1
		"2001::1",            // Teredo
		"fec0::1",            // site-local
		"::ffff:127.0.0.1",   // IPv4-mapped loopback
	}
	for _, raw := range blockedDefault {
		ip := netip.MustParseAddr(raw)
		if c.PermittedIP(ip, false) {
			t.Errorf("expected %s to be blocked by default", raw)
		}
	}

	// 硬拒绝（Denied）必须优先于全放行（Allowed），并覆盖 NAT64 嵌入式 IPv4
	strict := New(Config{
		Allowed: AllNetworks(),
		Denied:  CloudMetadataDenied(),
	})
	for _, meta := range []string{"169.254.169.254", "fe80::1", "fd00:ec2::254", "100.100.100.200", "64:ff9b::a9fe:a9fe"} {
		ip := netip.MustParseAddr(meta)
		if strict.PermittedIP(ip, false) {
			t.Errorf("expected cloud metadata/link-local %s denied even when AllNetworks allowed", meta)
		}
	}
	if !strict.PermittedIP(netip.MustParseAddr("10.0.0.8"), true) {
		t.Error("expected private IP allowed when AllNetworks configured and not in Denied")
	}
}

func TestValidateURL(t *testing.T) {
	c := New(Config{})
	if host, err := c.ValidateURL("https://example.com/hook?ok=1"); err != nil || host != "example.com" {
		t.Fatalf("unexpected valid URL result: host=%q err=%v", host, err)
	}
	badCases := []string{
		"http://example.com/plain",
		"https://user:pass@example.com/secret",
		"https://example.com/path#frag",
		"ftp://example.com/file",
		"https://127.0.0.1/admin",
		"https://example.com:99999/",
	}
	for _, raw := range badCases {
		if _, err := c.ValidateURL(raw); err == nil {
			t.Errorf("expected %q to fail validation", raw)
		}
	}
}

func TestGetBoundedAndSanitizedErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte("hello"))
		case "/large":
			_, _ = w.Write([]byte("1234567890"))
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/ratelimit":
			w.Header().Set("Retry-After", "999999")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("secret-upstream-detail"))
		default:
			w.WriteHeader(http.StatusGone)
		}
	}))
	defer srv.Close()

	// 1. 默认策略拦截回环地址，且错误信息不泄露 URL 里的 token
	defaultClient := New(Config{})
	_, err := defaultClient.Get(context.Background(), srv.URL+"/ok?token=super-secret-value", nil, 64)
	if err == nil || !IsBlocked(err) {
		t.Fatalf("expected loopback blocked, got %v", err)
	}
	if strings.Contains(err.Error(), "super-secret-value") {
		t.Fatalf("error leaked URL token: %v", err)
	}

	// 2. 放行 127.0.0.1/32 后验证有界读取、超限拒绝、禁止重定向、429 有界 Retry-After
	loopbackClient := New(Config{Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}})
	defer loopbackClient.CloseIdleConnections()

	resp, err := loopbackClient.Get(context.Background(), srv.URL+"/ok", nil, 5)
	if err != nil || string(resp.Body) != "hello" || resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected ok response: resp=%+v err=%v", resp, err)
	}

	_, err = loopbackClient.Get(context.Background(), srv.URL+"/large", nil, 5)
	var se *Error
	if !errors.As(err, &se) || se.Category != "too_large" {
		t.Fatalf("expected too_large error, got %v", err)
	}

	_, err = loopbackClient.Get(context.Background(), srv.URL+"/redirect", nil, 64)
	if !errors.As(err, &se) || se.Category != "redirect" || se.StatusCode != http.StatusFound {
		t.Fatalf("expected redirect error, got %v", err)
	}

	_, err = loopbackClient.Get(context.Background(), srv.URL+"/ratelimit", nil, 64)
	if !errors.As(err, &se) || !se.Retryable || se.RetryAfter != MaxRetryAfterDuration {
		t.Fatalf("expected capped 429 retryable error, got %+v (%v)", se, err)
	}
	if strings.Contains(err.Error(), "secret-upstream-detail") {
		t.Fatalf("error leaked failure body: %v", err)
	}
}

func TestStripAndUnwrapURLError(t *testing.T) {
	inner := errors.New("connection refused")
	uerr := &url.Error{Op: "Get", URL: "https://api.example.com/v1?sig=SECRET123", Err: inner}
	if got := UnwrapURLError(uerr); !errors.Is(got, inner) {
		t.Fatalf("UnwrapURLError = %v, want %v", got, inner)
	}
	stripped := StripURLError("api.example.com", uerr)
	if strings.Contains(stripped.Error(), "SECRET123") || !strings.Contains(stripped.Error(), "api.example.com") {
		t.Fatalf("StripURLError leaked or missed host: %v", stripped)
	}
	if !errors.Is(stripped, inner) {
		t.Fatalf("StripURLError lost error chain: %v", stripped)
	}
}

func TestControlHookPreventsRealDial(t *testing.T) {
	reached := errors.New("reached-control")
	c := New(Config{
		Timeout: 2 * time.Second,
		ControlHook: func(_, _ string) error {
			return reached
		},
	})
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://93.184.216.34/test", nil)
	_, err := c.HTTPClient().Do(req)
	if !errors.Is(err, reached) {
		t.Fatalf("expected ControlHook error, got %v", err)
	}
}
