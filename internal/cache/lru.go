package cache

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

const (
	// DefaultMaxBytes 默认本地内容寻址磁盘缓存上限（2 GiB）。
	DefaultMaxBytes int64 = 2 * 1024 * 1024 * 1024
)

// Stats 描述本地磁盘缓存的实时用量与命中统计。
type Stats struct {
	Dir        string `json:"dir"`
	EntryCount int    `json:"entry_count"`
	TotalBytes int64  `json:"total_bytes"`
	MaxBytes   int64  `json:"max_bytes"`
	Hits       int64  `json:"hits"`
	Misses     int64  `json:"misses"`
}

// FetchResult 表示缓存未命中时从上游拉取得到的原始 HTTP 响应。
type FetchResult struct {
	StatusCode  int
	ContentType string
	Header      http.Header
	Body        io.ReadCloser
}

// FetchFunc 在缓存未命中时由调用方提供上游回源逻辑。
type FetchFunc func(ctx context.Context) (*FetchResult, error)

type entryMeta struct {
	Key         string `json:"key"`
	BlobID      string `json:"blob_id"`
	SubPath     string `json:"sub_path,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	Size        int64  `json:"size"`
	LastAccess  int64  `json:"last_access_ns"`
}

type cacheEntry struct {
	meta   entryMeta
	pinned int
}

type inflightCall struct {
	done   chan struct{}
	cached bool
	err    error
}

// DiskCache 实现面向 SHA-256 内容寻址 Blob（f-* / d-*）的并发安全 LRU 磁盘缓存。
// 所有写入采用临时文件原子重命名，并通过活跃读引用计数规避 Windows 下打开文件无法删除的问题。
type DiskCache struct {
	root     string
	maxBytes int64

	mu         sync.Mutex
	entries    map[string]*cacheEntry
	totalBytes int64
	hits       int64
	misses     int64
	inflight   map[string]*inflightCall
}

// NewDiskCache 初始化并扫描已有磁盘缓存目录。
func NewDiskCache(root string, maxBytes int64) (*DiskCache, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("cache root directory is required")
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	entriesDir := filepath.Join(root, "entries")
	if err := os.MkdirAll(entriesDir, 0o700); err != nil {
		return nil, fmt.Errorf("create cache dir: %w", err)
	}
	dc := &DiskCache{
		root:     root,
		maxBytes: maxBytes,
		entries:  map[string]*cacheEntry{},
		inflight: map[string]*inflightCall{},
	}
	if err := dc.scanExisting(); err != nil {
		return nil, err
	}
	return dc, nil
}

func (c *DiskCache) scanExisting() error {
	entriesDir := filepath.Join(c.root, "entries")
	shards, err := os.ReadDir(entriesDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read cache entries dir: %w", err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	for _, shard := range shards {
		if !shard.IsDir() {
			continue
		}
		shardDir := filepath.Join(entriesDir, shard.Name())
		files, err := os.ReadDir(shardDir)
		if err != nil {
			continue
		}
		for _, f := range files {
			name := f.Name()
			full := filepath.Join(shardDir, name)
			// 清理上次异常退出遗留的临时写入文件
			if strings.Contains(name, ".tmp-") {
				_ = os.Remove(full)
				continue
			}
			if !strings.HasSuffix(name, ".meta.json") {
				continue
			}
			raw, err := os.ReadFile(full)
			if err != nil {
				_ = os.Remove(full)
				continue
			}
			var meta entryMeta
			if err := json.Unmarshal(raw, &meta); err != nil || meta.Key == "" {
				_ = os.Remove(full)
				continue
			}
			binPath := c.binPath(meta.Key)
			info, err := os.Stat(binPath)
			if err != nil || info.IsDir() {
				_ = os.Remove(full)
				continue
			}
			meta.Size = info.Size()
			if meta.LastAccess == 0 {
				meta.LastAccess = info.ModTime().UnixNano()
			}
			c.entries[meta.Key] = &cacheEntry{meta: meta}
			c.totalBytes += meta.Size
		}
	}
	c.evictLocked("")
	return nil
}

// CacheKey 计算 (blobID, cleanSubPath) 对应的稳定内容寻址键。
func CacheKey(blobID, subPath string) (string, string, error) {
	if err := blob.ValidateBlobID(blobID); err != nil {
		return "", "", err
	}
	cleanSub, err := blob.CleanSubPath(subPath)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(blobID + "\x00" + cleanSub))
	return hex.EncodeToString(sum[:]), cleanSub, nil
}

// AssetCacheKey 计算前端不可变静态资源（如 /assets/popup-xxx.js）的内容寻址键。
func AssetCacheKey(assetPath string) (string, string, error) {
	cleanSub, err := blob.CleanSubPath(assetPath)
	if err != nil {
		return "", "", err
	}
	if cleanSub == "" {
		return "", "", errors.New("empty asset path")
	}
	sum := sha256.Sum256([]byte("asset\x00" + cleanSub))
	return hex.EncodeToString(sum[:]), cleanSub, nil
}

func (c *DiskCache) shardDir(key string) string {
	return filepath.Join(c.root, "entries", key[:2])
}

func (c *DiskCache) binPath(key string) string {
	return filepath.Join(c.shardDir(key), key+".bin")
}

func (c *DiskCache) metaPath(key string) string {
	return filepath.Join(c.shardDir(key), key+".meta.json")
}

// Stats 返回当前缓存统计信息。
func (c *DiskCache) Stats() Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Stats{
		Dir:        c.root,
		EntryCount: len(c.entries),
		TotalBytes: c.totalBytes,
		MaxBytes:   c.maxBytes,
		Hits:       c.hits,
		Misses:     c.misses,
	}
}

// Clear 清空所有当前未被读取占用的缓存条目。
func (c *DiskCache) Clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, ent := range c.entries {
		if ent.pinned > 0 {
			continue
		}
		_ = os.Remove(c.binPath(key))
		_ = os.Remove(c.metaPath(key))
		c.totalBytes -= ent.meta.Size
		delete(c.entries, key)
	}
	if c.totalBytes < 0 {
		c.totalBytes = 0
	}
	return nil
}

// ServeOrFetch 优先从本地内容寻址缓存以 http.ServeContent（支持 Range 与离线读取）输出；
// 未命中时执行并发合并回源：200 OK 写入缓存并按 LRU 淘汰，非 200 响应（如 302 目录重定向）原样透传不落盘。
func (c *DiskCache) ServeOrFetch(w http.ResponseWriter, r *http.Request, blobID, subPath string, fetch FetchFunc) error {
	key, cleanSub, err := CacheKey(blobID, subPath)
	if err != nil {
		return err
	}
	return c.serveOrFetchByKey(w, r, key, blobID, cleanSub, "private, max-age=86400", fetch)
}

// ServeOrFetchAsset 专用于缓存带内容哈希的前端静态资源（/assets/*），返回 immutable 强缓存头。
func (c *DiskCache) ServeOrFetchAsset(w http.ResponseWriter, r *http.Request, assetPath string, fetch FetchFunc) error {
	key, cleanSub, err := AssetCacheKey(assetPath)
	if err != nil {
		return err
	}
	return c.serveOrFetchByKey(w, r, key, "asset", cleanSub, "public, max-age=31536000, immutable", fetch)
}

func (c *DiskCache) serveOrFetchByKey(w http.ResponseWriter, r *http.Request, key, blobID, cleanSub, cacheControl string, fetch FetchFunc) error {
	// 1. 快路径：命中本地磁盘缓存（完全离线可读）
	if file, meta, ok := c.acquireForRead(key, true); ok {
		defer func() {
			_ = file.Close()
			c.releaseRead(key)
		}()
		serveCachedFile(w, r, file, meta, "HIT", cacheControl)
		return nil
	}

	// 2. 未命中：按 key 合并并发回源请求
	c.mu.Lock()
	if call, exists := c.inflight[key]; exists {
		c.mu.Unlock()
		select {
		case <-call.done:
		case <-r.Context().Done():
			return r.Context().Err()
		}
		if call.err != nil {
			return call.err
		}
		if call.cached {
			if file, meta, ok := c.acquireForRead(key, true); ok {
				defer func() {
					_ = file.Close()
					c.releaseRead(key)
				}()
				serveCachedFile(w, r, file, meta, "HIT", cacheControl)
				return nil
			}
		}
		// 上游返回了非 200（如 302 / 404）或单文件超过容量上限：让当前请求直接独立回源透传
		return passthroughFetch(w, r, fetch)
	}

	call := &inflightCall{done: make(chan struct{})}
	c.inflight[key] = call
	c.misses++
	c.mu.Unlock()

	var fetchErr error
	var cachedNow bool

	defer func() {
		c.mu.Lock()
		call.cached = cachedNow
		call.err = fetchErr
		delete(c.inflight, key)
		close(call.done)
		c.mu.Unlock()
	}()

	res, err := fetch(r.Context())
	if err != nil {
		fetchErr = err
		return err
	}
	defer func() {
		if res.Body != nil {
			_ = res.Body.Close()
		}
	}()

	// 非 200（如 302 补尾部斜杠、404 等）绝不缓存，原样透传
	if res.StatusCode != http.StatusOK {
		writePassthroughResponse(w, res)
		return nil
	}

	// 写入临时文件并校验是否适合落盘
	meta, oversized, tmpPath, writeErr := c.writeTemp(key, blobID, cleanSub, res.ContentType, res.Body)
	if writeErr != nil {
		fetchErr = writeErr
		return writeErr
	}
	if oversized {
		// 单文件超过总缓存上限：直接从临时文件输出给当前请求，不驱逐整个缓存
		defer func() { _ = os.Remove(tmpPath) }()
		f, openErr := os.Open(tmpPath)
		if openErr != nil {
			fetchErr = openErr
			return openErr
		}
		defer func() { _ = f.Close() }()
		serveCachedFile(w, r, f, meta, "BYPASS", cacheControl)
		return nil
	}

	// 原子提交入缓存并立即持有一份读引用，防止在输出给调用方前被淘汰
	file, committedMeta, commitErr := c.commitAndAcquire(tmpPath, meta)
	if commitErr != nil {
		_ = os.Remove(tmpPath)
		fetchErr = commitErr
		return commitErr
	}
	cachedNow = true
	defer func() {
		_ = file.Close()
		c.releaseRead(key)
	}()
	serveCachedFile(w, r, file, committedMeta, "MISS", cacheControl)
	return nil
}

func (c *DiskCache) acquireForRead(key string, countHit bool) (*os.File, entryMeta, bool) {
	c.mu.Lock()
	ent, ok := c.entries[key]
	if !ok {
		c.mu.Unlock()
		return nil, entryMeta{}, false
	}
	ent.pinned++
	ent.meta.LastAccess = time.Now().UnixNano()
	meta := ent.meta
	if countHit {
		c.hits++
	}
	binPath := c.binPath(key)
	c.mu.Unlock()

	f, err := os.Open(binPath)
	if err != nil {
		// 磁盘文件被外部手动删掉时，自动自愈移除内存索引
		c.mu.Lock()
		if cur, exists := c.entries[key]; exists {
			cur.pinned--
			if cur.pinned <= 0 {
				c.totalBytes -= cur.meta.Size
				if c.totalBytes < 0 {
					c.totalBytes = 0
				}
				delete(c.entries, key)
				_ = os.Remove(c.metaPath(key))
			}
		}
		c.mu.Unlock()
		return nil, entryMeta{}, false
	}
	return f, meta, true
}

func (c *DiskCache) releaseRead(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ent, ok := c.entries[key]; ok && ent.pinned > 0 {
		ent.pinned--
		// 并发读取时可能没有可淘汰项，最后一个读者释放后补做容量检查。
		if ent.pinned == 0 && c.totalBytes > c.maxBytes {
			c.evictLocked("")
		}
	}
}

func (c *DiskCache) writeTemp(key, blobID, cleanSub, contentType string, body io.Reader) (entryMeta, bool, string, error) {
	dir := c.shardDir(key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return entryMeta{}, false, "", fmt.Errorf("mkdir cache shard: %w", err)
	}
	suffix := randomHex(6)
	tmpPath := filepath.Join(dir, fmt.Sprintf("%s.tmp-%s", key, suffix))
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return entryMeta{}, false, "", fmt.Errorf("create cache temp file: %w", err)
	}
	n, copyErr := io.Copy(f, body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return entryMeta{}, false, "", fmt.Errorf("stream to cache temp: %w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return entryMeta{}, false, "", closeErr
	}
	meta := entryMeta{
		Key:         key,
		BlobID:      blobID,
		SubPath:     cleanSub,
		ContentType: contentType,
		Size:        n,
		LastAccess:  time.Now().UnixNano(),
	}
	c.mu.Lock()
	maxBytes := c.maxBytes
	c.mu.Unlock()
	oversized := n > maxBytes
	return meta, oversized, tmpPath, nil
}

// SetMaxBytes 动态调整本地磁盘缓存容量上限（字节），并立即按 LRU 淘汰超出上限的未活跃条目。
func (c *DiskCache) SetMaxBytes(maxBytes int64) {
	if maxBytes <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.maxBytes = maxBytes
	c.evictLocked("")
}

func (c *DiskCache) commitAndAcquire(tmpPath string, meta entryMeta) (*os.File, entryMeta, error) {
	binPath := c.binPath(meta.Key)
	metaPath := c.metaPath(meta.Key)

	c.mu.Lock()
	defer c.mu.Unlock()

	if err := os.Rename(tmpPath, binPath); err != nil {
		return nil, entryMeta{}, fmt.Errorf("commit cache bin: %w", err)
	}
	if err := writeMetaAtomic(metaPath, meta); err != nil {
		_ = os.Remove(binPath)
		return nil, entryMeta{}, fmt.Errorf("commit cache meta: %w", err)
	}

	if prev, exists := c.entries[meta.Key]; exists {
		c.totalBytes -= prev.meta.Size
		prev.meta = meta
		prev.pinned++
	} else {
		c.entries[meta.Key] = &cacheEntry{meta: meta, pinned: 1}
	}
	c.totalBytes += meta.Size
	c.evictLocked(meta.Key)

	f, err := os.Open(binPath)
	if err != nil {
		if ent, ok := c.entries[meta.Key]; ok && ent.pinned > 0 {
			ent.pinned--
		}
		return nil, entryMeta{}, err
	}
	return f, meta, nil
}

func (c *DiskCache) evictLocked(protectKey string) {
	if c.totalBytes <= c.maxBytes {
		return
	}
	type candidate struct {
		key        string
		lastAccess int64
		size       int64
	}
	var list []candidate
	for k, ent := range c.entries {
		if k == protectKey || ent.pinned > 0 {
			continue
		}
		list = append(list, candidate{
			key:        k,
			lastAccess: ent.meta.LastAccess,
			size:       ent.meta.Size,
		})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].lastAccess == list[j].lastAccess {
			return list[i].key < list[j].key
		}
		return list[i].lastAccess < list[j].lastAccess
	})
	for _, item := range list {
		if c.totalBytes <= c.maxBytes {
			break
		}
		_ = os.Remove(c.binPath(item.key))
		_ = os.Remove(c.metaPath(item.key))
		c.totalBytes -= item.size
		delete(c.entries, item.key)
	}
	if c.totalBytes < 0 {
		c.totalBytes = 0
	}
}

func writeMetaAtomic(path string, meta entryMeta) error {
	raw, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	tmp := path + ".tmp-" + randomHex(4)
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func serveCachedFile(w http.ResponseWriter, r *http.Request, file *os.File, meta entryMeta, cacheState, cacheControl string) {
	if meta.ContentType != "" {
		w.Header().Set("Content-Type", meta.ContentType)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if cacheControl == "" {
		cacheControl = "private, max-age=86400"
	}
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set(core.CacheHeaderName, cacheState)
	name := meta.SubPath
	if name == "" {
		name = meta.BlobID
	}
	http.ServeContent(w, r, name, time.Time{}, file)
}

func passthroughFetch(w http.ResponseWriter, r *http.Request, fetch FetchFunc) error {
	res, err := fetch(r.Context())
	if err != nil {
		return err
	}
	defer func() {
		if res.Body != nil {
			_ = res.Body.Close()
		}
	}()
	writePassthroughResponse(w, res)
	return nil
}

func writePassthroughResponse(w http.ResponseWriter, res *FetchResult) {
	for k, vals := range res.Header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	if res.ContentType != "" && w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", res.ContentType)
	}
	w.Header().Set(core.CacheHeaderName, "BYPASS")
	w.WriteHeader(res.StatusCode)
	if res.Body != nil {
		_, _ = io.Copy(w, res.Body)
	}
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
