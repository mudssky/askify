package server

import (
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/mudssky/askify/internal/core"
)

const authCookieName = core.AuthCookieName

// IsLoopbackListen 判断监听地址是否仅绑定本机回环接口（127.0.0.1 / ::1 / localhost）。
// 安全约定：仅 loopback 时默认免鉴权；绑定非 loopback（如 0.0.0.0 或 Tailscale IP）时必须开启 Token 鉴权。
func IsLoopbackListen(addr string) bool {
	host := strings.TrimSpace(addr)
	if host == "" {
		return true
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		// 如 ":4173" 等价于监听所有网卡，不属于 loopback。
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// requireTokenMiddleware 保护主工作台 Token 域（/api/*、/mcp、SPA 主页面）：
// 1. 当 token 为空（仅 loopback）时直接放行；
// 2. 浏览器首次带 ?token=... 访问时，校验通过后写入 HttpOnly + SameSite=Lax Cookie 并 302 重定向剥离 URL 中的 token；
// 3. CLI 与 /mcp 使用 Authorization: Bearer <token>（或 X-Askify-Token）认证；
// 4. 公开分享域、Webhook 独立令牌域、/api/health 与只读静态资产由 routes.go 中的独立 chi 路由组物理隔离，不再依赖手工路径前缀白名单。
func requireTokenMiddleware(token string) func(http.Handler) http.Handler {
	expected := strings.TrimSpace(token)
	if expected == "" {
		return func(next http.Handler) http.Handler { return next }
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// 浏览器首次通过带 ?token=... 的链接打开：种 Cookie 并 302 清掉 URL 参数，防止凭据残留在地址栏或 Referer。
			if qToken := r.URL.Query().Get("token"); qToken != "" {
				if tokenEqual(qToken, expected) {
					//nolint:gosec // G124: Secure 动态跟随 TLS / X-Forwarded-Proto 以兼容局域网 HTTP 与反代 HTTPS
					http.SetCookie(w, &http.Cookie{
						Name:     authCookieName,
						Value:    expected,
						Path:     "/",
						HttpOnly: true,
						SameSite: http.SameSiteLaxMode,
						Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
						MaxAge:   30 * 24 * 3600,
					})
					cleanURL := stripTokenQuery(r.URL)
					//nolint:gosec // G710: stripTokenQuery 强制返回单斜杠同源相对路径，不接受外部主机跳转
					http.Redirect(w, r, cleanURL, http.StatusFound)
					return
				}
				writeUnauthorized(w, r)
				return
			}

			if hasValidCredentials(r, expected) {
				next.ServeHTTP(w, r)
				return
			}

			writeUnauthorized(w, r)
		})
	}
}

func hasValidCredentials(r *http.Request, expected string) bool {
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		const prefix = "Bearer "
		if len(auth) > len(prefix) && strings.EqualFold(auth[:len(prefix)], prefix) {
			if tokenEqual(strings.TrimSpace(auth[len(prefix):]), expected) {
				return true
			}
		}
	}
	if headerToken := strings.TrimSpace(r.Header.Get(core.AuthHeaderName)); headerToken != "" {
		if tokenEqual(headerToken, expected) {
			return true
		}
	}
	if c, err := r.Cookie(authCookieName); err == nil && tokenEqual(c.Value, expected) {
		return true
	}
	return false
}

func tokenEqual(got, expected string) bool {
	if len(got) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

func stripTokenQuery(u *url.URL) string {
	cleanPath := u.Path
	if cleanPath == "" || !strings.HasPrefix(cleanPath, "/") || strings.HasPrefix(cleanPath, "//") {
		cleanPath = "/"
	}
	q := u.Query()
	q.Del("token")
	if encoded := q.Encode(); encoded != "" {
		return cleanPath + "?" + encoded
	}
	return cleanPath
}

func writeUnauthorized(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error": "unauthorized: valid bearer token or session cookie required",
		})
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>Askify · 需要访问令牌</title>
<style>
  body { font-family: system-ui, -apple-system, sans-serif; background: #f3f6f8; color: #131518; display: flex; min-height: 100vh; align-items: center; justify-content: center; margin: 0; }
  .card { background: #fff; border: 1px solid #e3e8ec; border-radius: 12px; padding: 24px; max-width: 420px; width: calc(100% - 32px); }
  h1 { font-size: 16px; margin: 0 0 8px; }
  p { font-size: 13px; color: #5a626b; line-height: 1.5; margin: 0 0 16px; }
  input { width: 100%; box-sizing: border-box; padding: 8px 10px; border: 1px solid #d1d9e0; border-radius: 6px; font-family: ui-monospace, monospace; font-size: 13px; margin-bottom: 12px; }
  button { background: #1b6c80; color: #fff; border: 0; border-radius: 6px; padding: 8px 14px; font-size: 13px; cursor: pointer; }
</style>
</head>
<body>
  <form class="card" method="get" action="/">
    <h1>Askify 需要访问令牌</h1>
    <p>服务端当前监听在非回环地址，请输入启动日志中显示的 Token（验证后自动写入 HttpOnly Cookie 并隐藏参数）。</p>
    <input name="token" type="password" placeholder="输入访问 Token" required autofocus />
    <button type="submit">进入工作台</button>
  </form>
</body>
</html>`))
}
