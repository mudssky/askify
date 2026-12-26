package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

type apiClient struct {
	baseURL         string
	token           string
	deviceID        string
	deviceName      string
	host            string
	agent           string
	maxFileBytes    int64
	maxArchiveBytes int64
	syncOnPush      bool
	browserOpen     core.BrowserOpenPolicy
	waitSlice       time.Duration
	waitRetryBase   time.Duration
	http            *http.Client
}

func newAPIClient(serverFlag, tokenFlag, configPath string) *apiClient {
	cfg, err := loadCLIConfig(configPath)
	if err != nil {
		cfg = core.DefaultConfig()
	}

	base := strings.TrimSpace(serverFlag)
	if base == "" && cfg.Server != "" {
		base = cfg.Server
	}
	if base == "" && cfg.Listen != "" {
		base = listenToBaseURL(cfg.Listen)
	}
	if base == "" {
		base = "http://" + core.DefaultListenAddr
	}
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		base = "http://" + base
	}
	base = strings.TrimRight(base, "/")

	token := strings.TrimSpace(tokenFlag)
	switch token {
	case profileClearAuthSentinel:
		token = ""
	case "":
		token = strings.TrimSpace(cfg.Token)
	}

	host, _ := os.Hostname()
	devID := resolveCLIDeviceID(cfg.Desktop.DeviceID, host)
	return &apiClient{
		baseURL:         base,
		token:           token,
		deviceID:        devID,
		deviceName:      strings.TrimSpace(cfg.Desktop.DeviceName),
		host:            strings.TrimSpace(host),
		agent:           detectCLIAgent("", os.Getenv),
		maxFileBytes:    cfg.Storage.MaxFileBytes(),
		maxArchiveBytes: cfg.Storage.MaxArchiveBytes(),
		syncOnPush:      cfg.SyncOnPush,
		browserOpen:     cfg.EffectiveBrowserOpen(),
		waitSlice:       25 * time.Second,
		waitRetryBase:   time.Second,
		http:            &http.Client{},
	}
}

func listenToBaseURL(listen string) string {
	l := strings.TrimSpace(listen)
	if l == "" {
		return "http://" + core.DefaultListenAddr
	}
	if strings.HasPrefix(l, ":") {
		return "http://127.0.0.1" + l
	}
	if strings.HasPrefix(l, "0.0.0.0:") {
		return "http://127.0.0.1:" + strings.TrimPrefix(l, "0.0.0.0:")
	}
	if strings.HasPrefix(l, "[::]:") {
		return "http://127.0.0.1:" + strings.TrimPrefix(l, "[::]:")
	}
	return "http://" + l
}

func resolveConfigPath(flagPath string) string {
	if strings.TrimSpace(flagPath) != "" {
		return flagPath
	}
	return filepath.Join(core.DefaultConfigDir(), "config.json")
}

// loadCLIConfigResult 统一按「默认值 < 全局 config.json < 项目 .askify.json < ASKIFY_* 环境变量 < 显式覆盖」
// 加载 CLI 有效配置并附带点分键来源信息，供各子命令共享。
func loadCLIConfigResult(configFlag string) (core.ConfigLoadResult, string, error) {
	return loadCLIConfigResultWithOverrides(configFlag, nil)
}

func loadCLIConfigResultWithOverrides(configFlag string, overrides map[string]any) (core.ConfigLoadResult, string, error) {
	cfgPath := resolveConfigPath(configFlag)
	wd, _ := os.Getwd()
	projCfg := ""
	if wd != "" {
		projCfg = core.FindProjectConfigPath(wd)
	}
	res, err := core.LoadConfigWithOptions(core.ConfigLoadOptions{
		GlobalPath:  cfgPath,
		ProjectPath: projCfg,
		Getenv:      os.Getenv,
		Overrides:   overrides,
	})
	return res, cfgPath, err
}

func loadCLIConfig(configFlag string) (core.Config, error) {
	res, _, err := loadCLIConfigResult(configFlag)
	return res.Config, err
}

func (c *apiClient) doJSON(ctx context.Context, method, path string, reqBody any, respOut any) error {
	_, err := c.doJSONWithHeaders(ctx, method, path, reqBody, respOut)
	return err
}

func (c *apiClient) doJSONWithHeaders(ctx context.Context, method, path string, reqBody any, respOut any) (http.Header, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return nil, fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	c.applyClientMetaHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request %s %s failed (is `askify serve` running?): %w", method, c.baseURL+path, err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode >= 400 {
		var errBody struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &errBody) == nil && errBody.Error != "" {
			return nil, fmt.Errorf("server error (%d): %s", resp.StatusCode, errBody.Error)
		}
		return nil, fmt.Errorf("server error (%d): %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if respOut != nil && len(data) > 0 {
		if err := json.Unmarshal(data, respOut); err != nil {
			return nil, fmt.Errorf("decode response: %w", err)
		}
	}
	return resp.Header, nil
}

type clientPresignResp struct {
	Strategy  string            `json:"strategy"`
	BlobID    string            `json:"blob_id"`
	Meta      *blob.Meta        `json:"meta"`
	Method    string            `json:"method"`
	UploadURL string            `json:"upload_url"`
	Headers   map[string]string `json:"headers"`
}

// uploadLocalPath 在 CLI 客户端将本地文件或静态 HTML 目录上传至中心控制面或直传 RustFS/OSS：
// - 单文件：先计算 SHA-256 并请求 /api/blobs/presign；命中 exists 秒传，命中 direct 直接 PUT 至对象存储并 complete，否则走 /api/blobs；
// - 目录：自动跳过 .git/node_modules 打包为 .tar.gz 上传至 /api/blobs?kind=archive。
func (c *apiClient) uploadLocalPath(ctx context.Context, localPath string, force bool) (*blob.Meta, error) {
	info, err := os.Stat(localPath)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", localPath, err)
	}
	if info.IsDir() {
		return c.uploadDirectory(ctx, localPath, force)
	}
	return c.uploadSingleFile(ctx, localPath, info.Size(), force)
}

// uploadLocalPathWithOptions 扩展本地路径上传，支持：
// - bundleSingle=true：将本地 HTML（或目录内指定 entry / index.html）的相对 CSS/JS/图片轻量内联为单个自包含 HTML 上传；
// - entry != ""：上传整个静态目录为 archive（d-*），并校验 <dir>/<entry> 存在后返回 "<blobID>/<cleanEntry>"；
// - 默认回退 uploadLocalPath，100% 兼容既有行为。
func (c *apiClient) uploadLocalPathWithOptions(ctx context.Context, localPath, entry string, bundleSingle, force bool) (string, *blob.Meta, error) {
	info, err := os.Stat(localPath)
	if err != nil {
		return "", nil, fmt.Errorf("stat %s: %w", localPath, err)
	}
	trimmedEntry := strings.TrimSpace(entry)
	if bundleSingle {
		return c.uploadBundledSingleHTML(ctx, localPath, info.IsDir(), trimmedEntry, force)
	}
	if trimmedEntry != "" {
		return c.uploadDirectoryWithEntry(ctx, localPath, info.IsDir(), trimmedEntry, force)
	}
	meta, upErr := c.uploadLocalPath(ctx, localPath, force)
	if upErr != nil {
		return "", nil, upErr
	}
	return meta.ID, meta, nil
}

func (c *apiClient) uploadBundledSingleHTML(ctx context.Context, localPath string, isDir bool, entry string, force bool) (string, *blob.Meta, error) {
	htmlPath := localPath
	if isDir {
		targetEntry := entry
		if targetEntry == "" {
			targetEntry = "index.html"
		}
		cleanEntry, cleanErr := blob.CleanSubPath(targetEntry)
		if cleanErr != nil || cleanEntry == "" {
			return "", nil, fmt.Errorf("invalid --entry path %q", entry)
		}
		htmlPath = filepath.Join(localPath, filepath.FromSlash(cleanEntry))
	}
	limit := c.maxFileBytes
	if force || limit <= 0 {
		limit = 50 * 1024 * 1024
	}
	bundled, inlineErr := blob.InlineLocalHTML(htmlPath, limit)
	if inlineErr != nil {
		return "", nil, fmt.Errorf("inline html %s: %w", htmlPath, inlineErr)
	}
	meta, upErr := c.uploadSingleFileBytes(ctx, filepath.Base(htmlPath), "text/html; charset=utf-8", bundled, force)
	if upErr != nil {
		return "", nil, upErr
	}
	return meta.ID, meta, nil
}

func (c *apiClient) uploadDirectoryWithEntry(ctx context.Context, localPath string, isDir bool, entry string, force bool) (string, *blob.Meta, error) {
	if !isDir {
		return "", nil, fmt.Errorf("--entry %q requires a directory path, got file %s", entry, localPath)
	}
	cleanEntry, cleanErr := blob.CleanSubPath(entry)
	if cleanErr != nil || cleanEntry == "" {
		return "", nil, fmt.Errorf("invalid --entry path %q", entry)
	}
	entryFull := filepath.Join(localPath, filepath.FromSlash(cleanEntry))
	entryInfo, statErr := os.Stat(entryFull)
	if statErr != nil || entryInfo.IsDir() {
		return "", nil, fmt.Errorf("entry file %q not found in directory %s", cleanEntry, localPath)
	}
	meta, upErr := c.uploadDirectory(ctx, localPath, force)
	if upErr != nil {
		return "", nil, upErr
	}
	return meta.ID + "/" + cleanEntry, meta, nil
}

func (c *apiClient) uploadSingleFile(ctx context.Context, filePath string, size int64, force bool) (*blob.Meta, error) {
	if !force && c.maxFileBytes > 0 && size > c.maxFileBytes {
		return nil, fmt.Errorf("file %s (%.1f MB) exceeds limit (%d MB); pass --force-upload to upload anyway or --local-ref to keep a path reference",
			filePath, float64(size)/(1024*1024), c.maxFileBytes/(1024*1024))
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read file %s: %w", filePath, err)
	}
	filename := filepath.Base(filePath)
	return c.uploadSingleFileBytes(ctx, filename, blob.DetectContentType(filename, data), data, force)
}

func (c *apiClient) uploadSingleFileBytes(ctx context.Context, filename, contentType string, data []byte, force bool) (*blob.Meta, error) {
	if !force && c.maxFileBytes > 0 && int64(len(data)) > c.maxFileBytes {
		return nil, fmt.Errorf("file %s (%.1f MB) exceeds limit (%d MB); pass --force-upload to upload anyway",
			filename, float64(len(data))/(1024*1024), c.maxFileBytes/(1024*1024))
	}

	sum := sha256.Sum256(data)
	shaHex := hex.EncodeToString(sum[:])
	ct := strings.TrimSpace(contentType)
	if ct == "" {
		ct = blob.DetectContentType(filename, data)
	}

	var presign clientPresignResp
	err := c.doJSON(ctx, http.MethodPost, "/api/blobs/presign", map[string]any{
		"sha256":       shaHex,
		"filename":     filename,
		"content_type": ct,
		"size":         int64(len(data)),
		"force":        force,
	}, &presign)
	if err == nil {
		switch presign.Strategy {
		case "exists":
			if presign.Meta != nil {
				return presign.Meta, nil
			}
			return &blob.Meta{ID: presign.BlobID, Kind: blob.KindFile, Filename: filename, ContentType: ct, Size: int64(len(data))}, nil
		case "direct":
			if meta, directErr := c.putDirectAndComplete(ctx, presign, filename, ct, data); directErr == nil {
				return meta, nil
			}
			// 若工作机无法直连对象存储端点，透明回退走服务端中转通道，不中断推送。
		}
	}

	return c.uploadRawBlob(ctx, blob.KindFile, filename, ct, bytes.NewReader(data), force)
}

func (c *apiClient) putDirectAndComplete(ctx context.Context, presign clientPresignResp, filename, contentType string, data []byte) (*blob.Meta, error) {
	method := presign.Method
	if method == "" {
		method = http.MethodPut
	}
	req, err := http.NewRequestWithContext(ctx, method, presign.UploadURL, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.ContentLength = int64(len(data))
	for k, v := range presign.Headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("direct upload to object storage failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("direct upload returned %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	var meta blob.Meta
	err = c.doJSON(ctx, http.MethodPost, "/api/blobs/complete", map[string]any{
		"blob_id":      presign.BlobID,
		"filename":     filename,
		"content_type": contentType,
		"size":         int64(len(data)),
	}, &meta)
	if err != nil {
		return nil, err
	}
	return &meta, nil
}

func (c *apiClient) uploadDirectory(ctx context.Context, dirPath string, force bool) (*blob.Meta, error) {
	limit := c.maxArchiveBytes
	if force {
		limit = 512 * 1024 * 1024
	}
	var buf bytes.Buffer
	if _, _, err := blob.PackDirectoryTarGz(dirPath, &buf, limit); err != nil {
		return nil, err
	}
	return c.uploadRawBlob(ctx, blob.KindArchive, filepath.Base(filepath.Clean(dirPath)), "application/gzip", &buf, force)
}

func (c *apiClient) uploadRawBlob(ctx context.Context, kind, filename, contentType string, body io.Reader, force bool) (*blob.Meta, error) {
	q := url.Values{}
	q.Set("kind", kind)
	q.Set("filename", filename)
	if force {
		q.Set("force", "1")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/blobs?"+q.Encode(), body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	c.applyClientMetaHeaders(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upload blob failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		var errBody struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &errBody) == nil && errBody.Error != "" {
			return nil, fmt.Errorf("upload error (%d): %s", resp.StatusCode, errBody.Error)
		}
		return nil, fmt.Errorf("upload error (%d): %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	var meta blob.Meta
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("decode upload response: %w", err)
	}
	return &meta, nil
}

func (c *apiClient) createItem(ctx context.Context, req core.CreateItemRequest) (*core.Item, error) {
	item, _, err := c.createItemWithMeta(ctx, req)
	return item, err
}

func (c *apiClient) createItemWithMeta(ctx context.Context, req core.CreateItemRequest) (*core.Item, int, error) {
	var out core.Item
	hdr, err := c.doJSONWithHeaders(ctx, http.MethodPost, "/api/items", req, &out)
	if err != nil {
		return nil, -1, err
	}
	if strings.TrimSpace(out.ReviewURL) == "" && strings.TrimSpace(out.ID) != "" {
		out.ReviewURL = c.itemPreviewURL(out.ID)
	}
	activeClients := -1
	if raw := strings.TrimSpace(hdr.Get("X-Askify-Active-Clients")); raw != "" {
		if n, convErr := strconv.Atoi(raw); convErr == nil && n >= 0 {
			activeClients = n
		}
	}
	return &out, activeClients, nil
}

func (c *apiClient) getItem(ctx context.Context, id string) (*core.Item, error) {
	var out core.Item
	if err := c.doJSON(ctx, http.MethodGet, "/api/items/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// waitItem 采用 25 秒分段长轮询（Chunked Long-Poll）等待条目进入终态：
// - 用户一旦在工作台提交回执，服务端通过 EventBus 立刻唤醒并 200 返回（<10ms）；
// - 单段 25s 超时收到 408 后无缝续接下一段，安全穿透各类 60s/120s 反向代理网关空闲超时；
// - 遇到 502/503/504/429 或短暂断网/休眠恢复时按短退避自动重连，直到命中总 timeout 或取消；
// - 遇到反代（如 Traefik/Caddy）在容器滚动重启瞬间返回的纯文本 404 page not found 时，允许有限次短退避重试；
// - 遇到服务端 JSON 400/401/403/404 等确定性客户端错误立即返回失败，不盲目重试。
func (c *apiClient) waitItem(ctx context.Context, id string, timeout time.Duration) (*core.Item, error) {
	const maxTransient404Retries = 6

	sliceDur := c.waitSlice
	if sliceDur <= 0 {
		sliceDur = 25 * time.Second
	}
	retryBase := c.waitRetryBase
	if retryBase <= 0 {
		retryBase = time.Second
	}
	retryMax := retryBase * 3

	var deadline time.Time
	hasDeadline := timeout > 0
	if hasDeadline {
		deadline = time.Now().Add(timeout)
	}

	backoff := retryBase
	transient404Count := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		reqSlice := sliceDur
		if hasDeadline {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return nil, fmt.Errorf("server error (408): wait timed out")
			}
			if remaining < reqSlice {
				reqSlice = remaining
			}
		}

		item, retryable, timedOutSlice, transient404, err := c.waitItemOnce(ctx, id, reqSlice)
		if err == nil {
			return item, nil
		}
		if timedOutSlice {
			backoff = retryBase
			transient404Count = 0
			if hasDeadline && !time.Now().Before(deadline) {
				return nil, fmt.Errorf("server error (408): wait timed out")
			}
			continue
		}
		if transient404 {
			transient404Count++
			if transient404Count > maxTransient404Retries {
				return nil, err
			}
		} else {
			transient404Count = 0
		}
		if !retryable || ctx.Err() != nil {
			return nil, err
		}

		waitBackoff := backoff
		if hasDeadline {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return nil, fmt.Errorf("server error (408): wait timed out (%w)", err)
			}
			if remaining < waitBackoff {
				waitBackoff = remaining
			}
		}
		timer := time.NewTimer(waitBackoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
		if backoff < retryMax {
			backoff *= 2
			if backoff > retryMax {
				backoff = retryMax
			}
		}
	}
}

func (c *apiClient) waitItemOnce(ctx context.Context, id string, slice time.Duration) (*core.Item, bool, bool, bool, error) {
	path := "/api/items/" + url.PathEscape(id) + "/wait?timeout=" + url.QueryEscape(slice.String())
	reqCtx, cancel := context.WithTimeout(ctx, slice+10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, false, false, false, fmt.Errorf("create request: %w", err)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	c.applyClientMetaHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, false, false, false, ctx.Err()
		}
		return nil, true, false, false, fmt.Errorf("request GET %s failed: %w", c.baseURL+path, err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return nil, true, false, false, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode == http.StatusRequestTimeout {
		return nil, true, true, false, fmt.Errorf("server error (408): wait timed out")
	}
	if resp.StatusCode == http.StatusBadGateway ||
		resp.StatusCode == http.StatusServiceUnavailable ||
		resp.StatusCode == http.StatusGatewayTimeout ||
		resp.StatusCode == http.StatusTooManyRequests {
		return nil, true, false, false, fmt.Errorf("server error (%d): %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if resp.StatusCode >= 400 {
		var errBody struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &errBody) == nil && errBody.Error != "" {
			return nil, false, false, false, fmt.Errorf("server error (%d): %s", resp.StatusCode, errBody.Error)
		}
		// 容器滚动重启瞬间，Traefik 等反代可能短时摘除路由并返回纯文本 "404 page not found"；
		// 与服务端明确的 JSON 404（{"error":"item not found"}）区分开，允许外层做有限次退避重试。
		if resp.StatusCode == http.StatusNotFound {
			return nil, true, false, true, fmt.Errorf("server error (%d): %s", resp.StatusCode, strings.TrimSpace(string(data)))
		}
		return nil, false, false, false, fmt.Errorf("server error (%d): %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}

	var out core.Item
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, false, false, false, fmt.Errorf("decode response: %w", err)
	}
	return &out, false, false, false, nil
}

func (c *apiClient) createNotice(ctx context.Context, req core.CreateNoticeRequest) (*core.Notice, error) {
	var out core.Notice
	if err := c.doJSON(ctx, http.MethodPost, "/api/notices", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *apiClient) listItems(ctx context.Context, filter core.ListFilter) ([]*core.Item, error) {
	q := url.Values{}
	if filter.Status != "" {
		q.Set("status", filter.Status)
	}
	if filter.Project != "" {
		q.Set("project", filter.Project)
	}
	if filter.Host != "" {
		q.Set("host", filter.Host)
	}
	if filter.Kind != "" {
		q.Set("kind", filter.Kind)
	}
	if filter.SessionKey != "" {
		q.Set("session_key", filter.SessionKey)
	}
	if filter.Batch != "" {
		q.Set("batch", filter.Batch)
	}
	if filter.UncollectedOnly {
		q.Set("uncollected", "1")
	}
	if filter.Query != "" {
		q.Set("q", filter.Query)
	}
	path := "/api/items"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out struct {
		Items []*core.Item `json:"items"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *apiClient) collectItems(ctx context.Context, sessionKey, batch, project, host string, peek bool) ([]*core.Item, error) {
	payload := map[string]any{
		"session_key": sessionKey,
		"batch":       batch,
		"project":     project,
		"host":        host,
		"peek":        peek,
	}
	var out struct {
		Items []*core.Item `json:"items"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/items/collect", payload, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *apiClient) submitFeedback(ctx context.Context, id string, fb core.Feedback) (*core.Item, error) {
	var out core.Item
	if err := c.doJSON(ctx, http.MethodPost, "/api/items/"+url.PathEscape(id)+"/feedback", fb, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *apiClient) escalateItem(ctx context.Context, id, by, note string) (*core.Item, error) {
	var out core.Item
	payload := map[string]string{"by": by, "note": note}
	if err := c.doJSON(ctx, http.MethodPost, "/api/items/"+url.PathEscape(id)+"/escalate", payload, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *apiClient) getMode(ctx context.Context) (core.ModeConfig, error) {
	var out core.ModeConfig
	if err := c.doJSON(ctx, http.MethodGet, "/api/mode", nil, &out); err != nil {
		return core.ModeConfig{}, err
	}
	return out, nil
}

func (c *apiClient) setMode(ctx context.Context, mode core.ModeConfig) (core.ModeConfig, error) {
	var out core.ModeConfig
	if err := c.doJSON(ctx, http.MethodPut, "/api/mode", mode, &out); err != nil {
		return core.ModeConfig{}, err
	}
	return out, nil
}

// reportSyncProgressBestEffort 向中心服务端上报边缘任务源同步的实时阶段进度（静默降级，不阻塞同步主链路）。
func (c *apiClient) reportSyncProgressBestEffort(ctx context.Context, ev core.SyncProgressEvent) {
	if c == nil || strings.TrimSpace(c.baseURL) == "" {
		return
	}
	pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_ = c.doJSON(pCtx, http.MethodPost, "/api/workspaces/sync/progress", ev, nil)
}

func (c *apiClient) forwardMCP(ctx context.Context, rawLine []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/mcp", bytes.NewReader(rawLine))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	c.applyClientMetaHeaders(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	return body, resp.StatusCode, err
}

func (c *apiClient) itemPreviewURL(id string) string {
	return fmt.Sprintf("%s/?item=%s", c.baseURL, url.QueryEscape(id))
}
