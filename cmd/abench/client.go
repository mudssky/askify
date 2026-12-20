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
	"strings"
	"time"

	"github.com/mudssky/agent-bench/internal/blob"
	"github.com/mudssky/agent-bench/internal/core"
)

type apiClient struct {
	baseURL         string
	token           string
	maxFileBytes    int64
	maxArchiveBytes int64
	syncOnPush      bool
	http            *http.Client
}

func newAPIClient(serverFlag, tokenFlag, configPath string) *apiClient {
	wd, _ := os.Getwd()
	projCfg := ""
	if wd != "" {
		projCfg = core.FindProjectConfigPath(wd)
	}
	cfg, err := core.LoadLayeredConfig(resolveConfigPath(configPath), projCfg, os.Getenv)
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
	if token == "" {
		token = strings.TrimSpace(cfg.Token)
	}

	return &apiClient{
		baseURL:         base,
		token:           token,
		maxFileBytes:    cfg.Storage.MaxFileBytes(),
		maxArchiveBytes: cfg.Storage.MaxArchiveBytes(),
		syncOnPush:      cfg.SyncOnPush,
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

func (c *apiClient) doJSON(ctx context.Context, method, path string, reqBody any, respOut any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("request %s %s failed (is `abench serve` running?): %w", method, c.baseURL+path, err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode >= 400 {
		var errBody struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &errBody) == nil && errBody.Error != "" {
			return fmt.Errorf("server error (%d): %s", resp.StatusCode, errBody.Error)
		}
		return fmt.Errorf("server error (%d): %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if respOut != nil && len(data) > 0 {
		if err := json.Unmarshal(data, respOut); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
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

func (c *apiClient) uploadSingleFile(ctx context.Context, filePath string, size int64, force bool) (*blob.Meta, error) {
	if !force && c.maxFileBytes > 0 && size > c.maxFileBytes {
		return nil, fmt.Errorf("file %s (%.1f MB) exceeds limit (%d MB); pass --force-upload to upload anyway or --local-ref to keep a path reference",
			filePath, float64(size)/(1024*1024), c.maxFileBytes/(1024*1024))
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read file %s: %w", filePath, err)
	}
	sum := sha256.Sum256(data)
	shaHex := hex.EncodeToString(sum[:])
	filename := filepath.Base(filePath)
	ct := blob.DetectContentType(filename, data)

	var presign clientPresignResp
	err = c.doJSON(ctx, http.MethodPost, "/api/blobs/presign", map[string]any{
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
	var out core.Item
	if err := c.doJSON(ctx, http.MethodPost, "/api/items", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *apiClient) getItem(ctx context.Context, id string) (*core.Item, error) {
	var out core.Item
	if err := c.doJSON(ctx, http.MethodGet, "/api/items/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *apiClient) waitItem(ctx context.Context, id string, timeout time.Duration) (*core.Item, error) {
	path := "/api/items/" + url.PathEscape(id) + "/wait"
	if timeout > 0 {
		path += "?timeout=" + url.QueryEscape(timeout.String())
	}
	var out core.Item
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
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

func (c *apiClient) forwardMCP(ctx context.Context, rawLine []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/mcp", bytes.NewReader(rawLine))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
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
