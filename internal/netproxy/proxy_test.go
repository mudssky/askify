package netproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseWindowsProxyServer(t *testing.T) {
	t.Parallel()

	single := ParseWindowsProxyServer("127.0.0.1:7897", "localhost;127.*;10.*;<local>")
	if !single.Enabled || single.HTTPProxy != "127.0.0.1:7897" || single.HTTPSProxy != "127.0.0.1:7897" {
		t.Fatalf("unexpected single proxy config: %+v", single)
	}
	if len(single.Bypass) != 4 {
		t.Fatalf("expected 4 bypass rules, got %v", single.Bypass)
	}

	perScheme := ParseWindowsProxyServer(
		"http=127.0.0.1:7890;https=127.0.0.1:7891;socks=127.0.0.1:7892",
		"*.example.local;<local>",
	)
	if !perScheme.Enabled || perScheme.HTTPProxy != "127.0.0.1:7890" || perScheme.HTTPSProxy != "127.0.0.1:7891" || perScheme.SOCKSProxy != "127.0.0.1:7892" {
		t.Fatalf("unexpected per-scheme proxy config: %+v", perScheme)
	}

	empty := ParseWindowsProxyServer("", "")
	if empty.Enabled {
		t.Fatalf("expected empty proxy server to be disabled")
	}
}

func TestParseScutilProxyOutput(t *testing.T) {
	t.Parallel()

	sample := `
<dictionary> {
  ExceptionsList : <array> {
    0 : *.local
    1 : 169.254/16
    2 : 127.0.0.1
    3 : localhost
  }
  FTPPassive : 1
  HTTPEnable : 1
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7890
  HTTPSProxy : 127.0.0.1
  SOCKSEnable : 1
  SOCKSPort : 7891
  SOCKSProxy : 127.0.0.1
}
`
	cfg := ParseScutilProxyOutput(sample)
	if !cfg.Enabled {
		t.Fatalf("expected scutil proxy enabled")
	}
	if cfg.HTTPProxy != "http://127.0.0.1:7890" || cfg.HTTPSProxy != "http://127.0.0.1:7890" || cfg.SOCKSProxy != "socks5://127.0.0.1:7891" {
		t.Fatalf("unexpected scutil parsed proxies: %+v", cfg)
	}
	if len(cfg.Bypass) != 4 || cfg.Bypass[0] != "*.local" || cfg.Bypass[1] != "169.254/16" {
		t.Fatalf("unexpected scutil bypass list: %v", cfg.Bypass)
	}

	disabled := ParseScutilProxyOutput("<dictionary> {\n  HTTPEnable : 0\n  HTTPSEnable : 0\n  SOCKSEnable : 0\n}\n")
	if disabled.Enabled {
		t.Fatalf("expected disabled scutil config, got %+v", disabled)
	}
}

func TestShouldBypassRules(t *testing.T) {
	t.Parallel()

	rules := []string{"<local>", "*.example.local", ".corp.test", "10.0.*", "169.254/16", "10.20.0.0/16"}
	cases := []struct {
		host string
		want bool
	}{
		{"localhost", true},
		{"127.0.0.1", true},
		{"::1", true},
		{"intranet", true},
		{"app.example.local", true},
		{"hub.corp.test", true},
		{"10.0.5.12", true},
		{"169.254.10.2", true},
		{"10.20.3.4", true},
		{"github.com", false},
		{"api.github.com", false},
		{"10.30.1.2", false},
	}
	for _, tc := range cases {
		if got := ShouldBypass(tc.host, rules); got != tc.want {
			t.Errorf("ShouldBypass(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}

func TestResolverPriorityLoopbackAndRedaction(t *testing.T) {
	t.Parallel()

	sysCfg := ParseWindowsProxyServer("127.0.0.1:7897", "*.example.local;<local>")
	var loaderCalls atomic.Int32
	loader := func() SystemConfig {
		loaderCalls.Add(1)
		return sysCfg
	}

	// 1. No env -> falls back to system proxy for github.com, bypasses loopback & *.example.local.
	res := NewResolver(
		WithGetenv(func(string) string { return "" }),
		WithSystemLoader(loader),
		WithCacheTTL(30*time.Second),
	)

	ghReq, _ := http.NewRequest(http.MethodGet, "https://api.github.com/repos/mudssky/askify/releases/latest", http.NoBody)
	u, src, err := res.Resolve(ghReq)
	if err != nil || src != SourceSystem || u == nil || u.String() != "http://127.0.0.1:7897" {
		t.Fatalf("expected system proxy, got u=%v src=%q err=%v", u, src, err)
	}
	// Second call hits cache.
	if _, _, err := res.Resolve(ghReq); err != nil {
		t.Fatalf("second resolve failed: %v", err)
	}
	if loaderCalls.Load() != 1 {
		t.Fatalf("expected cached system proxy (1 call), got %d", loaderCalls.Load())
	}

	loopReq, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:4173/api/health", http.NoBody)
	if u, src, err := res.Resolve(loopReq); err != nil || u != nil || src != SourceDirect {
		t.Fatalf("loopback must always bypass proxy, got u=%v src=%q err=%v", u, src, err)
	}

	lanReq, _ := http.NewRequest(http.MethodGet, "http://hub.example.local/api/desktop/release", http.NoBody)
	if u, src, err := res.Resolve(lanReq); err != nil || u != nil || src != SourceDirect {
		t.Fatalf("bypass rule should skip proxy, got u=%v src=%q err=%v", u, src, err)
	}

	// 2. Env overrides system proxy.
	envRes := NewResolver(
		WithGetenv(func(k string) string {
			if k == "HTTPS_PROXY" {
				return "http://127.0.0.1:8888"
			}
			return ""
		}),
		WithSystemLoader(loader),
	)
	u, src, err = envRes.Resolve(ghReq)
	if err != nil || src != SourceEnv || u == nil || u.String() != "http://127.0.0.1:8888" {
		t.Fatalf("expected env proxy override, got u=%v src=%q err=%v", u, src, err)
	}

	// 3. Explicit flag overrides both env and system proxy, and DescribeTarget redacts credentials.
	credToken := strings.Repeat("x", 8)
	authProxy := (&url.URL{
		Scheme: "http",
		User:   url.UserPassword("alice", credToken),
		Host:   "127.0.0.1:9999",
	}).String()
	flagRes := NewResolver(
		WithExplicitProxy(authProxy),
		WithGetenv(func(k string) string {
			if k == "HTTPS_PROXY" {
				return "http://127.0.0.1:8888"
			}
			return ""
		}),
		WithSystemLoader(loader),
	)
	u, src, err = flagRes.Resolve(ghReq)
	if err != nil || src != SourceFlag || u == nil || u.Host != "127.0.0.1:9999" {
		t.Fatalf("expected flag proxy override, got u=%v src=%q err=%v", u, src, err)
	}
	desc := flagRes.DescribeTarget("https://api.github.com/repos/mudssky/askify/releases/latest")
	if strings.Contains(desc, "alice") || strings.Contains(desc, credToken) || !strings.Contains(desc, "flag (http://127.0.0.1:9999)") {
		t.Fatalf("expected redacted proxy description, got %q", desc)
	}
}

func TestNewHTTPClientRoutesThroughSystemProxy(t *testing.T) {
	t.Parallel()

	var proxyHits atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "via-proxy:"+r.Host)
	}))
	t.Cleanup(proxySrv.Close)

	client := NewHTTPClient(
		5*time.Second,
		WithGetenv(func(string) string { return "" }),
		WithSystemLoader(func() SystemConfig {
			return SystemConfig{
				Enabled:   true,
				HTTPProxy: proxySrv.URL,
			}
		}),
	)
	req, _ := http.NewRequest(http.MethodGet, "http://releases.example.invalid/SHA256SUMS.txt", http.NoBody)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("client.Do via system proxy failed: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if proxyHits.Load() != 1 || string(body) != "via-proxy:releases.example.invalid" {
		t.Fatalf("expected request routed via mock system proxy, hits=%d body=%q", proxyHits.Load(), string(body))
	}
}
