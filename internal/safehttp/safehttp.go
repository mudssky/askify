// Synced from modules/modules/safehttp/go; edit upstream and re-sync.

// Package safehttp 提供零第三方依赖的防 SSRF 逐连接 IP 校验、有界读取与脱敏错误分类（Spec v1）。
//
// 约束：仅依赖 Go 标准库，支持 Copy-and-Sync 整目录复制与 package 名重写。
package safehttp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// DefaultTimeout 是默认的单次出站请求总超时。
	DefaultTimeout = 10 * time.Second
	// DefaultIdleConnTimeout 短于 Node.js 等常见服务 5s 的 keep-alive 超时，
	// 避免本端复用连接发出非幂等 POST 时恰好撞上对端关闭空闲连接。
	DefaultIdleConnTimeout = 4 * time.Second
	// MaxRetryAfterDuration 限制外部 Retry-After 提示上限，防止恶意极大值拖垮调度。
	MaxRetryAfterDuration = 8 * time.Hour

	// FailureBlockedAddress 表示目标地址或 URL 未通过出站安全校验。
	FailureBlockedAddress = "blocked_address"
	// FailureTooLarge 表示响应正文超过上限。
	FailureTooLarge = "too_large"
)

var (
	// ErrBlocked 表示目标地址或 URL 未通过出站安全策略校验。
	ErrBlocked = errors.New("outbound address blocked")
	// ErrTooLarge 表示响应正文超出了调用方声明的字节上限。
	ErrTooLarge = errors.New("response body too large")

	nat64WellKnownPrefix = netip.MustParsePrefix("64:ff9b::/96")

	// transitionAndReservedPrefixes 覆盖虽满足 IsGlobalUnicast() 但可嵌入 IPv4 或在隧道环境通达内网的前缀。
	transitionAndReservedPrefixes = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("64:ff9b::/96"),
		netip.MustParsePrefix("64:ff9b:1::/48"),
		netip.MustParsePrefix("::/96"),
		netip.MustParsePrefix("fec0::/10"),
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("2001::/32"),
		netip.MustParsePrefix("100::/64"),
	}
)

// CloudMetadataDenied 返回在任何部署配置下都应拒绝的链路本地与常见云元数据地址前缀。
func CloudMetadataDenied() []netip.Prefix {
	return []netip.Prefix{
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("fe80::/10"),
		netip.MustParsePrefix("fd00:ec2::254/128"),
		netip.MustParsePrefix("100.100.100.200/32"),
	}
}

// PrivateNetworks 返回常见内网与回环前缀（RFC1918、回环、ULA、CGNAT/tailnet），
// 供部署方在需要访问受控内网服务时显式加入 Config.Allowed。
func PrivateNetworks() []netip.Prefix {
	return []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("::1/128"),
		netip.MustParsePrefix("fc00::/7"),
		netip.MustParsePrefix("100.64.0.0/10"),
	}
}

// AllNetworks 返回全网放行前缀（仍受 Config.Denied 硬拒绝前缀约束）。
func AllNetworks() []netip.Prefix {
	return []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/0"),
		netip.MustParsePrefix("::/0"),
	}
}

// Config 定义安全出站客户端的不可变策略。
type Config struct {
	// Allowed 是显式放行的目标 IP 前缀（允许走 HTTP 与 HTTPS，但不越过 Denied）。
	Allowed []netip.Prefix
	// Denied 是最高优先级硬拒绝前缀，先于 Allowed 检查，并覆盖 NAT64 嵌入式 IPv4。
	Denied []netip.Prefix
	// AllowHTTP 允许对公网目标使用明文 HTTP（默认仅允许 HTTPS，除非命中 Allowed）。
	AllowHTTP bool
	// Timeout 是整次请求超时；为 0 时使用 DefaultTimeout，为负值时由请求 ctx 控制总超时（流式场景）。
	Timeout time.Duration
	// HeaderTimeout 是等待响应头超时；为 0 时跟随 Timeout（若仍 <=0 则用 DefaultTimeout）。
	HeaderTimeout time.Duration
	// IdleConnTimeout 是空闲连接保留时长；为 0 时使用 DefaultIdleConnTimeout。
	IdleConnTimeout time.Duration
	// DisableKeepAlives 关闭连接复用。
	DisableKeepAlives bool
	// MaxRedirects 允许的最大重定向跳数；默认 0 表示完全禁止跟随重定向。
	MaxRedirects int
	// Resolver 可选自定义 DNS 解析器（生产留 nil，测试可注入）。
	Resolver *net.Resolver
	// ControlHook 在逐连接 IP 安全校验通过后触发，可用于离线单测在 connect 前中止连接。
	ControlHook func(network, address string) error
}

// Result 只暴露稳定失败类别，不携带可能包含凭据的原始 URL 或底层错误文本。
type Result struct {
	StatusCode int
	Failure    string
	Retryable  bool
	Gone       bool
	RetryAfter time.Duration
}

// Response 表示有界 GET 成功结果；失败正文从不透出。
type Response struct {
	StatusCode int
	Body       []byte
	RetryAfter time.Duration
}

// Error 是可安全记录与透出的脱敏出站错误。
type Error struct {
	Category   string
	StatusCode int
	Retryable  bool
	RetryAfter time.Duration
}

// Error 返回稳定失败类别，不解包敏感底层错误链。
func (e *Error) Error() string {
	return "outbound failed: " + e.Category
}

// Client 按 scheme 分离传输层，对每次拨号执行逐连接 IP 校验。
type Client struct {
	allowed      []netip.Prefix
	denied       []netip.Prefix
	allowHTTP    bool
	maxRedirects int
	httpClient   *http.Client
	transport    schemeTransport
}

// New 根据策略创建安全出站客户端。
func New(cfg Config) *Client {
	c := &Client{
		allowed:      normalizePrefixes(cfg.Allowed),
		denied:       normalizePrefixes(cfg.Denied),
		allowHTTP:    cfg.AllowHTTP,
		maxRedirects: cfg.MaxRedirects,
	}

	reqTimeout := cfg.Timeout
	if reqTimeout == 0 {
		reqTimeout = DefaultTimeout
	}
	headerTimeout := cfg.HeaderTimeout
	if headerTimeout <= 0 {
		if reqTimeout > 0 {
			headerTimeout = reqTimeout
		} else {
			headerTimeout = DefaultTimeout
		}
	}
	dialTimeout := min(DefaultTimeout, headerTimeout)
	idleTimeout := cfg.IdleConnTimeout
	if idleTimeout <= 0 {
		idleTimeout = DefaultIdleConnTimeout
	}

	buildTransport := func(plain bool) *http.Transport {
		control := c.control(plain, cfg.ControlHook)
		dialer := &net.Dialer{
			Timeout:  dialTimeout,
			Resolver: cfg.Resolver,
			Control:  control,
		}
		tr := &http.Transport{
			Proxy:                 nil,
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   dialTimeout,
			ResponseHeaderTimeout: headerTimeout,
			DisableKeepAlives:     cfg.DisableKeepAlives,
		}
		if !cfg.DisableKeepAlives {
			tr.MaxIdleConns = 32
			tr.MaxIdleConnsPerHost = 2
			tr.IdleConnTimeout = idleTimeout
		}
		return tr
	}

	c.transport = schemeTransport{
		https: buildTransport(false),
		http:  buildTransport(true),
	}

	clientTimeout := max(reqTimeout, 0)
	c.httpClient = &http.Client{
		Timeout:   clientTimeout,
		Transport: c.transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if c.maxRedirects <= 0 {
				return http.ErrUseLastResponse
			}
			if len(via) > c.maxRedirects {
				return ErrBlocked
			}
			if _, err := c.ValidateURL(req.URL.String()); err != nil {
				return ErrBlocked
			}
			return nil
		},
	}
	return c
}

// HTTPClient 返回绑定本策略的标准 *http.Client（按 scheme 分离拨号校验、禁用代理）。
func (c *Client) HTTPClient() *http.Client {
	return c.httpClient
}

// CloseIdleConnections 关闭 HTTP 与 HTTPS 两个底层传输的空闲连接。
func (c *Client) CloseIdleConnections() {
	c.transport.CloseIdleConnections()
}

// PermittedIP 判断目标 IP 在当前策略与明文标志下是否允许连接。
func (c *Client) PermittedIP(ip netip.Addr, plain bool) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.Zone() != "" {
		return false
	}
	if c.deniedAddr(ip) {
		return false
	}
	for _, p := range c.allowed {
		if p.Contains(ip) {
			return true
		}
	}
	if (plain && !c.allowHTTP) || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, prefix := range transitionAndReservedPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// ValidateURL 校验 URL 语法与字面 IP 地址；返回小写主机名，错误信息不包含原 URL。
func (c *Client) ValidateURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2000 || u == nil || u.Hostname() == "" || len(u.Hostname()) > 255 ||
		u.User != nil || u.Fragment != "" || strings.Contains(raw, "#") || u.Opaque != "" ||
		(u.Scheme != "https" && u.Scheme != "http") {
		return "", errors.New("must be an absolute HTTP(S) URL without credentials or fragment, at most 2000 bytes")
	}
	if u.Scheme == "http" && !c.allowHTTP && len(c.allowed) == 0 {
		return "", errors.New("HTTP requires an explicitly allowed network")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New("port must be between 1 and 65535")
		}
	}
	host := strings.ToLower(u.Hostname())
	if ip, err := netip.ParseAddr(host); err == nil {
		if !c.PermittedIP(ip, u.Scheme == "http") {
			return "", ErrBlocked
		}
	} else if strings.ContainsAny(host, ":%\\ \t\r\n") {
		return "", errors.New("invalid hostname")
	}
	return host, nil
}

// Do 发送请求并最多丢弃读取 4 KiB 响应正文，只返回脱敏后的稳定分类结果。
func (c *Client) Do(ctx context.Context, req *http.Request) Result {
	resp, result := c.send(ctx, req)
	if resp == nil {
		return result
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return result
}

// Get 经相同安全策略读取最多 maxBody 字节响应；超出一字节即拒绝整份结果。
func (c *Client) Get(ctx context.Context, rawURL string, headers map[string]string, maxBody int64) (Response, error) {
	if maxBody < 1 || maxBody == math.MaxInt64 {
		return Response{}, newError(Result{Failure: FailureTooLarge})
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return Response{}, newError(Result{Failure: FailureBlockedAddress})
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, result := c.send(ctx, req)
	return ReadGetResponse(resp, result, maxBody)
}

// ReadBounded 从 r 读取不超过 maxBytes 字节；若流超出 1 字节则返回 ErrTooLarge。
func ReadBounded(r io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes < 1 || maxBytes == math.MaxInt64 {
		return nil, ErrTooLarge
	}
	body, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, ErrTooLarge
	}
	return body, nil
}

// ReadGetResponse 消费一次 HTTP 响应并按 maxBody 边界返回脱敏结果。
func ReadGetResponse(resp *http.Response, result Result, maxBody int64) (Response, error) {
	out := Response{StatusCode: result.StatusCode, RetryAfter: result.RetryAfter}
	if resp == nil {
		return out, newError(result)
	}
	defer resp.Body.Close()
	if result.Failure != "" {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return out, newError(result)
	}
	body, err := ReadBounded(resp.Body, maxBody)
	if err != nil {
		if errors.Is(err, ErrTooLarge) {
			return out, newError(Result{StatusCode: resp.StatusCode, Failure: FailureTooLarge})
		}
		r := ClassifyError(err)
		r.StatusCode = resp.StatusCode
		return out, newError(r)
	}
	out.Body = body
	return out, nil
}

// ClassifyError 丢弃底层错误文本，将拨号/TLS/超时/拦截归类为稳定字符串。
func ClassifyError(err error) Result {
	err = UnwrapURLError(err)
	failure := "network"
	var (
		ne net.Error
		cv *tls.CertificateVerificationError
		rh tls.RecordHeaderError
		ca x509.UnknownAuthorityError
		ci x509.CertificateInvalidError
		ch x509.HostnameError
	)
	switch {
	case errors.Is(err, ErrBlocked):
		failure = FailureBlockedAddress
	case errors.As(err, &ne) && ne.Timeout():
		failure = "timeout"
	case errors.As(err, &cv), errors.As(err, &rh), errors.As(err, &ca), errors.As(err, &ci), errors.As(err, &ch),
		(err != nil && strings.Contains(err.Error(), "tls:")):
		failure = "tls"
	}
	return Result{Failure: failure, Retryable: failure != FailureBlockedAddress}
}

// ClassifyStatus 将 HTTP 状态码分类为稳定结果，并解析有界 Retry-After（<= 8h）。
func ClassifyStatus(resp *http.Response) Result {
	r := Result{StatusCode: resp.StatusCode}
	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		return r
	}
	r.Failure = "http_status"
	if resp.StatusCode >= http.StatusMultipleChoices && resp.StatusCode < http.StatusBadRequest {
		r.Failure = "redirect"
	}
	r.Gone = resp.StatusCode == http.StatusGone
	r.Retryable = resp.StatusCode == http.StatusRequestTimeout ||
		resp.StatusCode == http.StatusTooManyRequests ||
		resp.StatusCode >= http.StatusInternalServerError
	if resp.StatusCode == http.StatusTooManyRequests {
		if seconds, err := strconv.ParseInt(resp.Header.Get("Retry-After"), 10, 32); err == nil && seconds > 0 {
			r.RetryAfter = min(time.Duration(seconds)*time.Second, MaxRetryAfterDuration)
		} else if date, err := http.ParseTime(resp.Header.Get("Retry-After")); err == nil {
			r.RetryAfter = min(max(time.Until(date), 0), MaxRetryAfterDuration)
		}
	}
	return r
}

// IsBlocked 判断错误是否由安全出站地址校验拒绝触发（同时兼容底层错误与脱敏 *Error）。
func IsBlocked(err error) bool {
	if err == nil {
		return false
	}
	var se *Error
	if errors.As(err, &se) { //nolint:modernize // 保持 Go 1.24 兼容性
		return se.Category == FailureBlockedAddress
	}
	return ClassifyError(err).Failure == FailureBlockedAddress
}

// UnwrapURLError 剥离错误链上的 *url.Error，避免完整 URL（含签名参数或凭据）进入上层日志。
func UnwrapURLError(err error) error {
	for {
		var ue *url.Error
		if !errors.As(err, &ue) || ue.Err == nil {
			return err
		}
		err = ue.Err
	}
}

// StripURLError 将错误链上的 *url.Error 替换为仅含 Op 与 host 的安全错误，避免完整 URL 泄露。
func StripURLError(host string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return fmt.Errorf("%s %q: %w", ue.Op, host, UnwrapURLError(ue.Err))
	}
	return err
}

func (c *Client) send(ctx context.Context, req *http.Request) (*http.Response, Result) {
	if req == nil || req.URL == nil {
		return nil, Result{Failure: FailureBlockedAddress}
	}
	if _, err := c.ValidateURL(req.URL.String()); err != nil {
		return nil, Result{Failure: FailureBlockedAddress}
	}
	//nolint:gosec // G704: 请求已通过 ValidateURL 与 net.Dialer.Control 逐连接 SSRF 校验
	resp, err := c.httpClient.Do(req.Clone(ctx))
	if err != nil {
		return nil, ClassifyError(err)
	}
	return resp, ClassifyStatus(resp)
}

func (c *Client) control(plain bool, hook func(network, address string) error) func(string, string, syscall.RawConn) error {
	return func(network, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return ErrBlocked
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || !c.PermittedIP(ip, plain) {
			return ErrBlocked
		}
		if hook != nil {
			return hook(network, address)
		}
		return nil
	}
}

func (c *Client) deniedAddr(ip netip.Addr) bool {
	addrs := []netip.Addr{ip}
	if nat64WellKnownPrefix.Contains(ip) {
		b := ip.As16()
		addrs = append(addrs, netip.AddrFrom4([4]byte(b[12:])))
	}
	for _, p := range c.denied {
		if slices.ContainsFunc(addrs, p.Contains) {
			return true
		}
	}
	return false
}

func normalizePrefixes(in []netip.Prefix) []netip.Prefix {
	if len(in) == 0 {
		return nil
	}
	out := make([]netip.Prefix, len(in))
	for i, p := range in {
		if p.Addr().Is4In6() && p.Bits() >= 96 {
			p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
		}
		out[i] = p.Masked()
	}
	return out
}

func newError(r Result) error {
	return &Error{
		Category:   r.Failure,
		StatusCode: r.StatusCode,
		Retryable:  r.Retryable,
		RetryAfter: r.RetryAfter,
	}
}

type schemeTransport struct {
	https *http.Transport
	http  *http.Transport
}

func (t schemeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme == "http" {
		return t.http.RoundTrip(r)
	}
	return t.https.RoundTrip(r)
}

func (t schemeTransport) CloseIdleConnections() {
	t.https.CloseIdleConnections()
	t.http.CloseIdleConnections()
}

// HTTPSTransport 返回底层 HTTPS Transport，便于测试夹具配置自签名 TLS 等场景。
func (t schemeTransport) HTTPSTransport() *http.Transport {
	return t.https
}

// HTTPTransport 返回底层 HTTP Transport，便于白盒单测核验代理与空闲连接策略。
func (t schemeTransport) HTTPTransport() *http.Transport {
	return t.http
}
