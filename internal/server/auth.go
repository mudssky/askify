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

// authMiddleware 实现跨 Tailscale 最小鉴权：
// 1. 当 token 为空（仅 loopback）时直接放行；
// 2. /api/health 始终放行供探活；
// 3. 浏览器首次带 ?token=... 访问时，校验通过后写入 HttpOnly + SameSite=Lax Cookie 并 302 重定向剥离 URL 中的 token；
// 4. CLI 与 /mcp 使用 Authorization: Bearer <token>（或 X-Askify-Token）认证。
func authMiddleware(token string, next http.Handler) http.Handler {
	expected := strings.TrimSpace(token)
	if expected == "" {
		return next
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" || strings.HasPrefix(r.URL.Path, "/api/webhooks/") || isPublicShareRoute(r) {
			next.ServeHTTP(w, r)
			return
		}

		// 浏览器首次通过带 ?token=... 的链接打开：种 Cookie 并 302 清掉 URL 参数，防止凭据残留在地址栏或 Referer。
		if qToken := r.URL.Query().Get("token"); qToken != "" {
			if tokenEqual(qToken, expected) {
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

// isPublicShareRoute 严格限定公开分享域白名单（绕过主工作台 Token 鉴权，改走独立分享码与安全码校验）：
// 仅放行独立分享入口 /s/{code}、公开分享 API /api/share/{code}/*，以及加载公开页必需的只读静态构建资产。
// 主工作台 /、/api/items/*、/api/shares/*（管理接口）、/api/blobs/*、/api/assets/*、/mcp 等一律保持强制主 Token 校验。
func isPublicShareRoute(r *http.Request) bool {
	p := r.URL.Path
	if strings.HasPrefix(p, "/api/share/") {
		return true
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if strings.HasPrefix(p, "/s/") && len(p) > len("/s/") {
			return true
		}
		if strings.HasPrefix(p, "/assets/") || p == "/favicon.svg" || p == "/favicon.ico" {
			return true
		}
	}
	return false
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
	cp := *u
	q := cp.Query()
	q.Del("token")
	cp.RawQuery = q.Encode()
	if cp.Path == "" {
		cp.Path = "/"
	}
	return cp.RequestURI()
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
