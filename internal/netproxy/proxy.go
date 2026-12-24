package netproxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultSystemCacheTTL = 15 * time.Second

	SourceDirect = "direct"
	SourceFlag   = "flag"
	SourceEnv    = "env"
	SourceSystem = "system"

	schemeHTTP   = "http"
	schemeHTTPS  = "https"
	schemeSOCKS5 = "socks5"
)

// SystemConfig 描述从操作系统读取到的系统代理配置（HTTP / HTTPS / SOCKS 与绕过规则）。
type SystemConfig struct {
	Enabled    bool
	HTTPProxy  string
	HTTPSProxy string
	SOCKSProxy string
	Bypass     []string
}

// Options 控制代理解析器与 HTTP Transport 的构造行为。
type Options struct {
	ExplicitProxy string
	Getenv        func(string) string
	SystemLoader  func() SystemConfig
	CacheTTL      time.Duration
	Now           func() time.Time
}

// Option 是配置 Options 的函数选项。
type Option func(*Options)

// WithExplicitProxy 指定最高优先级的显式代理 URL（如 CLI --proxy）。
func WithExplicitProxy(rawURL string) Option {
	return func(o *Options) {
		o.ExplicitProxy = strings.TrimSpace(rawURL)
	}
}

// WithGetenv 注入环境变量读取函数（测试用）。
func WithGetenv(fn func(string) string) Option {
	return func(o *Options) {
		o.Getenv = fn
	}
}

// WithSystemLoader 注入系统代理读取函数（测试用）。
func WithSystemLoader(fn func() SystemConfig) Option {
	return func(o *Options) {
		o.SystemLoader = fn
	}
}

// WithCacheTTL 配置系统代理查询的内存缓存 TTL。
func WithCacheTTL(ttl time.Duration) Option {
	return func(o *Options) {
		o.CacheTTL = ttl
	}
}

// Resolver 按「回环直连 > 显式代理 > 环境变量 > 操作系统系统代理」优先级解析请求代理。
type Resolver struct {
	explicitProxy string
	getenv        func(string) string
	systemLoader  func() SystemConfig
	cacheTTL      time.Duration
	nowFn         func() time.Time

	mu        sync.Mutex
	cached    SystemConfig
	cachedAt  time.Time
	hasCached bool
}

// NewResolver 创建代理解析器实例。
func NewResolver(opts ...Option) *Resolver {
	cfg := Options{
		Getenv:       os.Getenv,
		SystemLoader: loadSystemProxyConfig,
		CacheTTL:     defaultSystemCacheTTL,
		Now:          time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.Getenv == nil {
		cfg.Getenv = os.Getenv
	}
	if cfg.SystemLoader == nil {
		cfg.SystemLoader = loadSystemProxyConfig
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = defaultSystemCacheTTL
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Resolver{
		explicitProxy: strings.TrimSpace(cfg.ExplicitProxy),
		getenv:        cfg.Getenv,
		systemLoader:  cfg.SystemLoader,
		cacheTTL:      cfg.CacheTTL,
		nowFn:         cfg.Now,
	}
}

// NewTransport 构造支持系统代理自动感知的 *http.Transport（基于 http.DefaultTransport 克隆，保留连接池与 TLS 默认安全参数）。
func NewTransport(opts ...Option) *http.Transport {
	resolver := NewResolver(opts...)
	base, ok := http.DefaultTransport.(*http.Transport)
	var tr *http.Transport
	if ok && base != nil {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	tr.Proxy = resolver.Proxy
	return tr
}

// NewHTTPClient 构造带指定超时和系统代理自动感知的 *http.Client。
func NewHTTPClient(timeout time.Duration, opts ...Option) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: NewTransport(opts...),
	}
}

// Proxy 实现 http.Transport.Proxy 回调签名。
func (r *Resolver) Proxy(req *http.Request) (*url.URL, error) {
	u, _, err := r.Resolve(req)
	return u, err
}

// Resolve 解析目标请求最终使用的代理 URL 与来源标识（direct / flag / env / system）。
func (r *Resolver) Resolve(req *http.Request) (*url.URL, string, error) {
	if req == nil || req.URL == nil {
		return nil, SourceDirect, nil
	}
	targetHost := req.URL.Hostname()
	if isLoopbackHost(targetHost) {
		return nil, SourceDirect, nil
	}

	envNoProxy := splitBypassList(firstEnv(r.getenv, "NO_PROXY", "no_proxy"))

	// 1. 显式指定的代理（如 CLI --proxy）
	if r.explicitProxy != "" {
		if ShouldBypass(targetHost, envNoProxy) {
			return nil, SourceDirect, nil
		}
		u, err := ParseProxyURL(r.explicitProxy, schemeHTTP)
		if err != nil {
			return nil, SourceFlag, err
		}
		return u, SourceFlag, nil
	}

	// 2. 标准环境变量（HTTPS_PROXY / HTTP_PROXY / ALL_PROXY + NO_PROXY）
	if rawEnvProxy, hasEnv := resolveEnvProxy(req.URL.Scheme, r.getenv); hasEnv {
		if ShouldBypass(targetHost, envNoProxy) {
			return nil, SourceDirect, nil
		}
		u, err := ParseProxyURL(rawEnvProxy, schemeHTTP)
		if err != nil {
			return nil, SourceEnv, err
		}
		return u, SourceEnv, nil
	}

	// 3. 操作系统系统代理兜底（Windows 注册表 / macOS scutil）
	sys := r.loadSystemCached()
	if !sys.Enabled {
		return nil, SourceDirect, nil
	}
	if ShouldBypass(targetHost, envNoProxy) || ShouldBypass(targetHost, sys.Bypass) {
		return nil, SourceDirect, nil
	}
	rawSysProxy, defaultScheme := selectSystemProxy(req.URL.Scheme, sys)
	if rawSysProxy == "" {
		return nil, SourceDirect, nil
	}
	if u, parseErr := ParseProxyURL(rawSysProxy, defaultScheme); parseErr == nil {
		return u, SourceSystem, nil
	}
	// 系统注册表/配置异常时静默降级直连，绝不阻断或 panic。
	return nil, SourceDirect, nil
}

// DescribeTarget 返回目标 URL 解析后的脱敏代理描述（例如 "system (http://127.0.0.1:7897)"），直连时返回空字符串。
func (r *Resolver) DescribeTarget(rawTargetURL string) string {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, strings.TrimSpace(rawTargetURL), http.NoBody)
	if err != nil {
		return ""
	}
	proxyURL, source, err := r.Resolve(req)
	if err != nil || proxyURL == nil || source == SourceDirect {
		return ""
	}
	return fmt.Sprintf("%s (%s)", source, RedactProxyURL(proxyURL))
}

func (r *Resolver) loadSystemCached() SystemConfig {
	now := r.nowFn()
	r.mu.Lock()
	if r.hasCached && now.Sub(r.cachedAt) >= 0 && now.Sub(r.cachedAt) < r.cacheTTL {
		cfg := r.cached
		r.mu.Unlock()
		return cfg
	}
	r.mu.Unlock()

	cfg := r.systemLoader()

	r.mu.Lock()
	r.cached = cfg
	r.cachedAt = now
	r.hasCached = true
	r.mu.Unlock()
	return cfg
}

// ParseProxyURL 校验并归一化代理 URL（仅允许 http / https / socks5 / socks5h，缺失协议时补齐 defaultScheme）。
func ParseProxyURL(raw, defaultScheme string) (*url.URL, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("empty proxy url")
	}
	if strings.ContainsAny(s, "\r\n\x00") {
		return nil, errors.New("proxy url contains control characters")
	}
	if !strings.Contains(s, "://") {
		scheme := strings.ToLower(strings.TrimSpace(defaultScheme))
		if scheme == "" {
			scheme = schemeHTTP
		}
		s = scheme + "://" + s
	}
	parsed, err := url.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("invalid proxy url: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	switch scheme {
	case schemeHTTP, schemeHTTPS, schemeSOCKS5, "socks5h":
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q", parsed.Scheme)
	}
	if strings.TrimSpace(parsed.Host) == "" {
		return nil, errors.New("proxy url missing host")
	}
	parsed.Scheme = scheme
	return parsed, nil
}

// RedactProxyURL 剥离代理 URL 中的用户名与密码，防止敏感凭据进入日志或错误提示。
func RedactProxyURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	cp := *u
	cp.User = nil
	return cp.String()
}

func firstEnv(getenv func(string) string, keys ...string) string {
	if getenv == nil {
		return ""
	}
	for _, k := range keys {
		if v := strings.TrimSpace(getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func resolveEnvProxy(scheme string, getenv func(string) string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case schemeHTTPS:
		if v := firstEnv(getenv, "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy"); v != "" {
			return v, true
		}
	case schemeHTTP:
		if v := firstEnv(getenv, "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"); v != "" {
			return v, true
		}
	default:
		if v := firstEnv(getenv, "ALL_PROXY", "all_proxy"); v != "" {
			return v, true
		}
	}
	return "", false
}

func selectSystemProxy(scheme string, sys SystemConfig) (string, string) {
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case schemeHTTPS:
		if strings.TrimSpace(sys.HTTPSProxy) != "" {
			return sys.HTTPSProxy, schemeHTTP
		}
		if strings.TrimSpace(sys.HTTPProxy) != "" {
			return sys.HTTPProxy, schemeHTTP
		}
		if strings.TrimSpace(sys.SOCKSProxy) != "" {
			return sys.SOCKSProxy, schemeSOCKS5
		}
	default:
		if strings.TrimSpace(sys.HTTPProxy) != "" {
			return sys.HTTPProxy, schemeHTTP
		}
		if strings.TrimSpace(sys.HTTPSProxy) != "" {
			return sys.HTTPSProxy, schemeHTTP
		}
		if strings.TrimSpace(sys.SOCKSProxy) != "" {
			return sys.SOCKSProxy, schemeSOCKS5
		}
	}
	return "", ""
}

// ParseWindowsProxyServer 解析 Windows 注册表 Internet Settings 的 ProxyServer 与 ProxyOverride 字段。
// 支持单值形式（如 "127.0.0.1:7897"）及分协议形式（如 "http=127.0.0.1:7897;https=127.0.0.1:7897;socks=127.0.0.1:7898"）。
func ParseWindowsProxyServer(proxyServer, proxyOverride string) SystemConfig {
	raw := strings.TrimSpace(proxyServer)
	if raw == "" {
		return SystemConfig{}
	}
	cfg := SystemConfig{
		Enabled: true,
		Bypass:  splitBypassList(proxyOverride),
	}
	if !strings.Contains(raw, "=") {
		cfg.HTTPProxy = raw
		cfg.HTTPSProxy = raw
		return cfg
	}
	for entry := range strings.SplitSeq(raw, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case schemeHTTP:
			cfg.HTTPProxy = v
		case schemeHTTPS:
			cfg.HTTPSProxy = v
		case "socks", schemeSOCKS5:
			cfg.SOCKSProxy = v
		}
	}
	if cfg.HTTPProxy == "" && cfg.HTTPSProxy == "" && cfg.SOCKSProxy == "" {
		cfg.Enabled = false
	}
	return cfg
}

// ParseScutilProxyOutput 解析 macOS `scutil --proxy` 输出。
func ParseScutilProxyOutput(raw string) SystemConfig {
	var (
		httpEnable, httpsEnable, socksEnable bool
		httpHost, httpsHost, socksHost       string
		httpPort, httpsPort, socksPort       string
		bypass                               []string
		inExceptions                         bool
	)

	for line := range strings.SplitSeq(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if inExceptions {
			if trimmed == "}" {
				inExceptions = false
				continue
			}
			if _, val, ok := strings.Cut(trimmed, ":"); ok {
				if item := strings.TrimSpace(val); item != "" {
					bypass = append(bypass, item)
				}
			}
			continue
		}
		if strings.HasPrefix(trimmed, "ExceptionsList") && strings.Contains(trimmed, "{") {
			inExceptions = true
			continue
		}
		k, v, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		switch key {
		case "HTTPEnable":
			httpEnable = val == "1"
		case "HTTPProxy":
			httpHost = val
		case "HTTPPort":
			httpPort = val
		case "HTTPSEnable":
			httpsEnable = val == "1"
		case "HTTPSProxy":
			httpsHost = val
		case "HTTPSPort":
			httpsPort = val
		case "SOCKSEnable":
			socksEnable = val == "1"
		case "SOCKSProxy":
			socksHost = val
		case "SOCKSPort":
			socksPort = val
		}
	}

	cfg := SystemConfig{
		Bypass: bypass,
	}
	if httpEnable && httpHost != "" {
		cfg.HTTPProxy = formatHostPort(schemeHTTP, httpHost, httpPort)
	}
	if httpsEnable && httpsHost != "" {
		cfg.HTTPSProxy = formatHostPort(schemeHTTP, httpsHost, httpsPort)
	}
	if socksEnable && socksHost != "" {
		cfg.SOCKSProxy = formatHostPort(schemeSOCKS5, socksHost, socksPort)
	}
	cfg.Enabled = cfg.HTTPProxy != "" || cfg.HTTPSProxy != "" || cfg.SOCKSProxy != ""
	return cfg
}

func formatHostPort(scheme, host, port string) string {
	h := strings.TrimSpace(host)
	p := strings.TrimSpace(port)
	if p != "" && p != "0" {
		if _, err := strconv.Atoi(p); err == nil {
			return scheme + "://" + net.JoinHostPort(h, p)
		}
	}
	return scheme + "://" + h
}

func splitBypassList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, token := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r'
	}) {
		if s := strings.TrimSpace(token); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

// ShouldBypass 判断目标主机名或 IP 是否命中 NO_PROXY / Windows ProxyOverride / macOS ExceptionsList 绕过规则。
func ShouldBypass(targetHost string, rules []string) bool {
	host := strings.ToLower(strings.TrimSpace(targetHost))
	if host == "" || len(rules) == 0 {
		return false
	}
	if isLoopbackHost(host) {
		return true
	}
	targetIP := net.ParseIP(host)
	for _, rawRule := range rules {
		if matchBypassRule(host, targetIP, rawRule) {
			return true
		}
	}
	return false
}

func matchBypassRule(host string, targetIP net.IP, rawRule string) bool {
	rule := strings.ToLower(strings.TrimSpace(rawRule))
	if rule == "" {
		return false
	}
	if rule == "*" {
		return true
	}
	if rule == "<local>" {
		return targetIP == nil && !strings.Contains(host, ".")
	}
	// 兼容带端口的绕过项（如 example.com:8443）
	if !strings.Contains(rule, "/") {
		if h, _, err := net.SplitHostPort(rule); err == nil && h != "" {
			rule = h
		}
	}
	if strings.Contains(rule, "/") {
		return targetIP != nil && cidrMatches(targetIP, rule)
	}
	if strings.Contains(rule, "*") {
		return wildcardMatch(rule, host)
	}
	if bare, ok := strings.CutPrefix(rule, "."); ok {
		return host == bare || strings.HasSuffix(host, rule)
	}
	return host == rule || strings.HasSuffix(host, "."+rule)
}

func cidrMatches(ip net.IP, rawCIDR string) bool {
	if _, ipNet, err := net.ParseCIDR(rawCIDR); err == nil {
		return ipNet.Contains(ip)
	}
	// 兼容 macOS scutil 常见的短 IPv4 CIDR（如 169.254/16 -> 169.254.0.0/16）
	addrPart, maskPart, ok := strings.Cut(rawCIDR, "/")
	if !ok {
		return false
	}
	octets := strings.Split(addrPart, ".")
	if len(octets) >= 1 && len(octets) < 4 {
		for len(octets) < 4 {
			octets = append(octets, "0")
		}
		expanded := strings.Join(octets, ".") + "/" + maskPart
		if _, ipNet, err := net.ParseCIDR(expanded); err == nil {
			return ipNet.Contains(ip)
		}
	}
	return false
}

func wildcardMatch(pattern, value string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == value
	}
	if !strings.HasPrefix(value, parts[0]) {
		return false
	}
	rest := value[len(parts[0]):]
	for i := 1; i < len(parts)-1; i++ {
		idx := strings.Index(rest, parts[i])
		if idx < 0 {
			return false
		}
		rest = rest[idx+len(parts[i]):]
	}
	return strings.HasSuffix(rest, parts[len(parts)-1])
}
