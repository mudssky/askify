package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// ephemeralAssetServer 是面向超大文件（如 3D 模型 .glb/.gltf、大型贴图包、录屏或静态原型目录）的
// 一次性 CLI 本地托管服务：
// - 仅在 `askify push --serve-assets` 阻塞等待期间运行，审阅完成立即关闭，0 常驻守护进程；
// - 原生支持 HTTP Range 分片读取与 CORS，便于浏览器直接加载大体积资产；
// - 每个进程生成独立随机 URL Token，且严格校验登记路径与防符号链接逃逸。
type ephemeralAssetServer struct {
	token   string
	baseURL string
	entries map[string]ephemeralAssetEntry
	ln      net.Listener
	server  *http.Server
}

type ephemeralAssetEntry struct {
	realRoot string
	isDir    bool
}

func startEphemeralAssetServer(advertiseHost string, paths []string) (*ephemeralAssetServer, []string, error) {
	if len(paths) == 0 {
		return nil, nil, nil
	}

	tokBytes := make([]byte, 16)
	if _, err := rand.Read(tokBytes); err != nil {
		return nil, nil, fmt.Errorf("generate ephemeral asset token: %w", err)
	}
	token := hex.EncodeToString(tokBytes)

	entries := make(map[string]ephemeralAssetEntry, len(paths))
	for i, rawPath := range paths {
		absPath, err := filepath.Abs(strings.TrimSpace(rawPath))
		if err != nil {
			return nil, nil, fmt.Errorf("resolve asset path %q: %w", rawPath, err)
		}
		realPath, err := filepath.EvalSymlinks(filepath.Clean(absPath))
		if err != nil {
			return nil, nil, fmt.Errorf("stat asset %q: %w", rawPath, err)
		}
		info, err := os.Stat(realPath)
		if err != nil {
			return nil, nil, fmt.Errorf("stat asset %q: %w", rawPath, err)
		}
		key := fmt.Sprintf("a%d", i+1)
		entries[key] = ephemeralAssetEntry{
			realRoot: realPath,
			isDir:    info.IsDir(),
		}
	}

	bindAddr := "0.0.0.0:0"
	if advertiseHost == "127.0.0.1" || advertiseHost == "localhost" || advertiseHost == "::1" {
		bindAddr = "127.0.0.1:0"
	}

	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		return nil, nil, fmt.Errorf("listen ephemeral asset server: %w", err)
	}

	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		_ = ln.Close()
		return nil, nil, errors.New("unexpected listener address type")
	}

	hostForURL := advertiseHost
	if strings.Contains(hostForURL, ":") && !strings.HasPrefix(hostForURL, "[") {
		hostForURL = "[" + hostForURL + "]"
	}
	baseURL := fmt.Sprintf("http://%s:%d", hostForURL, tcpAddr.Port)

	srv := &ephemeralAssetServer{
		token:   token,
		baseURL: baseURL,
		entries: entries,
		ln:      ln,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/a/", srv.handleRequest)

	srv.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		_ = srv.server.Serve(ln)
	}()

	urls := make([]string, len(paths))
	for i := range paths {
		key := fmt.Sprintf("a%d", i+1)
		entry := entries[key]
		if entry.isDir {
			urls[i] = fmt.Sprintf("%s/a/%s/%s/", baseURL, token, key)
		} else {
			urls[i] = fmt.Sprintf("%s/a/%s/%s/%s", baseURL, token, key, url.PathEscape(filepath.Base(entry.realRoot)))
		}
	}
	return srv, urls, nil
}

func (s *ephemeralAssetServer) Close() {
	if s == nil || s.server == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.server.Shutdown(ctx)
}

func (s *ephemeralAssetServer) handleRequest(w http.ResponseWriter, r *http.Request) {
	// 允许跨机 WebUI iframe / img / Three.js 加载器访问临时托管资产，并支持 Range 预检。
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Range, If-None-Match, If-Modified-Since")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// 路由格式: /a/<token>/<assetKey>[/<subpath...>]
	rest := strings.TrimPrefix(r.URL.Path, "/a/")
	parts := strings.SplitN(rest, "/", 3)
	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	gotToken, key := parts[0], parts[1]
	subPath := ""
	if len(parts) == 3 {
		subPath = parts[2]
	}

	if len(gotToken) != len(s.token) || subtle.ConstantTimeCompare([]byte(gotToken), []byte(s.token)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	entry, ok := s.entries[key]
	if !ok {
		http.NotFound(w, r)
		return
	}

	if !entry.isDir {
		trimmed := strings.Trim(subPath, "/")
		if trimmed != "" && trimmed != filepath.Base(entry.realRoot) {
			http.Error(w, "forbidden subpath", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, entry.realRoot)
		return
	}

	if strings.ContainsRune(subPath, 0) || strings.Contains(subPath, `\`) {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	for _, seg := range strings.Split(subPath, "/") {
		if seg == ".." {
			http.Error(w, "path traversal rejected", http.StatusForbidden)
			return
		}
	}
	cleanSub := strings.TrimPrefix(path.Clean("/"+subPath), "/")
	if cleanSub == "" || cleanSub == "." {
		if !strings.HasSuffix(r.URL.Path, "/") {
			http.Redirect(w, r, r.URL.Path+"/", http.StatusFound)
			return
		}
		cleanSub = "index.html"
	}

	candidate := filepath.Join(entry.realRoot, filepath.FromSlash(cleanSub))
	realTarget, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	rel, relErr := filepath.Rel(entry.realRoot, realTarget)
	if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		http.Error(w, "symlink escape rejected", http.StatusForbidden)
		return
	}

	info, statErr := os.Stat(realTarget)
	if statErr != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, realTarget)
}

// detectAdvertiseHost 自动推导临时资产服务对外可达的主机地址：
// 1. 显式 --serve-host 或 ASKIFY_SERVE_HOST；
// 2. 若中心服务端本身在 loopback（同机单机），直接用 127.0.0.1；
// 3. 否则纯 Go 探测本机 Tailscale CGNAT (100.64.0.0/10) IPv4，其次首个内网非回环 IPv4，最后回落 127.0.0.1。
func detectAdvertiseHost(explicitHost, serverBaseURL string) string {
	if h := strings.TrimSpace(explicitHost); h != "" {
		return h
	}
	if envH := strings.TrimSpace(os.Getenv("ASKIFY_SERVE_HOST")); envH != "" {
		return envH
	}
	if u, err := url.Parse(serverBaseURL); err == nil {
		host := u.Hostname()
		if host == "127.0.0.1" || host == "localhost" || host == "::1" {
			return "127.0.0.1"
		}
	}

	_, cgnatNet, _ := net.ParseCIDR("100.64.0.0/10")
	var lanFallback string

	ifaces, err := net.Interfaces()
	if err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, aErr := iface.Addrs()
			if aErr != nil {
				continue
			}
			for _, addr := range addrs {
				ipNet, ok := addr.(*net.IPNet)
				if !ok {
					continue
				}
				ip4 := ipNet.IP.To4()
				if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
					continue
				}
				if cgnatNet != nil && cgnatNet.Contains(ip4) {
					return ip4.String()
				}
				if lanFallback == "" {
					lanFallback = ip4.String()
				}
			}
		}
	}
	if lanFallback != "" {
		return lanFallback
	}
	return "127.0.0.1"
}
