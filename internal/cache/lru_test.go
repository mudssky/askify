package cache

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDiskCacheHitMissOfflineRangeAndSingleflight(t *testing.T) {
	dir := t.TempDir()
	dc, err := NewDiskCache(dir, 1024*1024)
	if err != nil {
		t.Fatalf("NewDiskCache failed: %v", err)
	}

	payload := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	var fetches atomic.Int32
	gate := make(chan struct{})

	fetchFn := func(ctx context.Context) (*FetchResult, error) {
		fetches.Add(1)
		<-gate
		return &FetchResult{
			StatusCode:  http.StatusOK,
			ContentType: "application/octet-stream",
			Body:        io.NopCloser(bytes.NewReader(payload)),
		}, nil
	}

	// 并发 5 个请求拉取同一 blob：应被 singleflight 合并为 1 次上游回源
	const blobID = "f-1234567890abcdef1234567890abcdef"
	var wg sync.WaitGroup
	results := make([]*httptest.ResponseRecorder, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/blobs/"+blobID, nil)
			rec := httptest.NewRecorder()
			if err := dc.ServeOrFetch(rec, req, blobID, "", fetchFn); err != nil {
				t.Errorf("ServeOrFetch #%d failed: %v", idx, err)
			}
			results[idx] = rec
		}(i)
	}
	time.Sleep(30 * time.Millisecond)
	close(gate)
	wg.Wait()

	if got := fetches.Load(); got != 1 {
		t.Fatalf("expected 1 coalesced upstream fetch, got %d", got)
	}
	for i, rec := range results {
		if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), payload) {
			t.Fatalf("req #%d unexpected response: code=%d body=%q", i, rec.Code, rec.Body.String())
		}
	}

	// 模拟上游完全断网：应直接命中本地缓存并支持 HTTP Range 分片读取
	offlineFetch := func(ctx context.Context) (*FetchResult, error) {
		return nil, errors.New("upstream offline")
	}
	reqRange := httptest.NewRequest(http.MethodGet, "/api/blobs/"+blobID, nil)
	reqRange.Header.Set("Range", "bytes=10-15")
	recRange := httptest.NewRecorder()
	if err := dc.ServeOrFetch(recRange, reqRange, blobID, "", offlineFetch); err != nil {
		t.Fatalf("offline range request failed: %v", err)
	}
	if recRange.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d", recRange.Code)
	}
	if recRange.Header().Get("X-ABench-Cache") != "HIT" {
		t.Fatalf("expected X-ABench-Cache=HIT, got %q", recRange.Header().Get("X-ABench-Cache"))
	}
	if recRange.Body.String() != "abcdef" {
		t.Fatalf("unexpected range body: %q", recRange.Body.String())
	}

	// 重启重建索引后依然命中磁盘缓存
	dc2, err := NewDiskCache(dir, 1024*1024)
	if err != nil {
		t.Fatalf("reopen NewDiskCache failed: %v", err)
	}
	st := dc2.Stats()
	if st.EntryCount != 1 || st.TotalBytes != int64(len(payload)) {
		t.Fatalf("unexpected persisted stats: %+v", st)
	}
}

func TestDiskCacheLRUEvictionAndNon200Passthrough(t *testing.T) {
	dir := t.TempDir()
	// 仅允许缓存 25 字节，写入 3 个 10 字节对象时最久未访问者应被淘汰
	dc, err := NewDiskCache(dir, 25)
	if err != nil {
		t.Fatalf("NewDiskCache failed: %v", err)
	}

	put := func(id, content string) {
		req := httptest.NewRequest(http.MethodGet, "/api/blobs/"+id, nil)
		rec := httptest.NewRecorder()
		err := dc.ServeOrFetch(rec, req, id, "", func(ctx context.Context) (*FetchResult, error) {
			return &FetchResult{
				StatusCode:  http.StatusOK,
				ContentType: "text/plain",
				Body:        io.NopCloser(strings.NewReader(content)),
			}, nil
		})
		if err != nil {
			t.Fatalf("put %s failed: %v", id, err)
		}
	}

	const (
		idA = "f-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		idB = "f-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		idC = "f-cccccccccccccccccccccccccccccccc"
	)

	put(idA, "0123456789")
	time.Sleep(2 * time.Millisecond)
	put(idB, "abcdefghij")
	time.Sleep(2 * time.Millisecond)

	// 访问一次 idA，刷新其 LRU 时间戳，使 idB 成为最旧条目
	reqA := httptest.NewRequest(http.MethodGet, "/api/blobs/"+idA, nil)
	recA := httptest.NewRecorder()
	if err := dc.ServeOrFetch(recA, reqA, idA, "", func(ctx context.Context) (*FetchResult, error) {
		return nil, errors.New("should hit cache")
	}); err != nil || recA.Header().Get("X-ABench-Cache") != "HIT" {
		t.Fatalf("expected idA HIT, err=%v hdr=%q", err, recA.Header().Get("X-ABench-Cache"))
	}

	time.Sleep(2 * time.Millisecond)
	// 写入 idC 后总大小 30 > 25，应淘汰 idB，保留 idA 与 idC
	put(idC, "klmnopqrst")

	st := dc.Stats()
	if st.EntryCount != 2 || st.TotalBytes != 20 {
		t.Fatalf("expected 2 entries / 20 bytes after LRU eviction, got %+v", st)
	}

	// idB 已被淘汰，再次访问会触发回源
	var refetched bool
	reqB := httptest.NewRequest(http.MethodGet, "/api/blobs/"+idB, nil)
	recB := httptest.NewRecorder()
	if err := dc.ServeOrFetch(recB, reqB, idB, "", func(ctx context.Context) (*FetchResult, error) {
		refetched = true
		return &FetchResult{
			StatusCode:  http.StatusFound,
			Header:      http.Header{"Location": {"/api/blobs/" + idB + "/"}},
			ContentType: "text/plain",
			Body:        io.NopCloser(strings.NewReader("")),
		}, nil
	}); err != nil {
		t.Fatalf("302 passthrough failed: %v", err)
	}
	if !refetched || recB.Code != http.StatusFound || recB.Header().Get("Location") != "/api/blobs/"+idB+"/" {
		t.Fatalf("expected 302 passthrough without caching, refetched=%v code=%d loc=%q", refetched, recB.Code, recB.Header().Get("Location"))
	}

	// Clear 清空所有缓存
	if err := dc.Clear(); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	if st := dc.Stats(); st.EntryCount != 0 || st.TotalBytes != 0 {
		t.Fatalf("expected empty cache after Clear, got %+v", st)
	}
}
