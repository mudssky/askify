package server

import (
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

type presignRequest struct {
	SHA256      string `json:"sha256"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type,omitempty"`
	Size        int64  `json:"size"`
	Force       bool   `json:"force,omitempty"`
}

type presignResponse struct {
	Strategy  string            `json:"strategy"` // "exists" | "direct" | "server"
	BlobID    string            `json:"blob_id,omitempty"`
	Meta      *blob.Meta        `json:"meta,omitempty"`
	Method    string            `json:"method,omitempty"`
	UploadURL string            `json:"upload_url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	ExpiresAt string            `json:"expires_at,omitempty"`
}

// handleBlobPresign 协调 CLI 文件上传通道：
// 1. 先按内容 SHA-256 查去重，命中则直接返回 strategy="exists" 秒传；
// 2. 若配置了 S3/RustFS 且开启直传，签发短时效 Presigned PUT URL（strategy="direct"），工作机零中转直传且无需分发 S3 密钥；
// 3. 否则返回 strategy="server"，由 CLI 上传至 POST /api/blobs 写入服务端本地目录或中转。
func (s *Server) handleBlobPresign(w http.ResponseWriter, r *http.Request) {
	if s.blobs == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "blob store not configured")
		return
	}
	var req presignRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !req.Force && s.maxFileBytes > 0 && req.Size > s.maxFileBytes {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "file exceeds max_file_mb limit; pass --force-upload or --local-ref")
		return
	}
	blobID, err := blob.FileBlobIDFromSHA256(req.SHA256)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	// 秒传去重：对象已存在时无需重复传输字节流。
	if existing, statErr := s.blobs.Stat(r.Context(), blobID); statErr == nil && existing != nil {
		writeJSON(w, http.StatusOK, presignResponse{
			Strategy: "exists",
			BlobID:   existing.ID,
			Meta:     existing,
		})
		return
	}

	if direct, ok := s.blobs.(blob.DirectUploader); ok && direct.DirectUploadEnabled() {
		ct := strings.TrimSpace(req.ContentType)
		if ct == "" {
			ct = blob.DetectContentType(req.Filename, nil)
		}
		res, presignErr := direct.PresignPutFile(blobID, ct, 600)
		if presignErr != nil {
			writeJSONError(w, http.StatusInternalServerError, presignErr.Error())
			return
		}
		writeJSON(w, http.StatusOK, presignResponse{
			Strategy:  "direct",
			BlobID:    res.BlobID,
			Method:    res.Method,
			UploadURL: res.UploadURL,
			Headers:   res.Headers,
			ExpiresAt: res.ExpiresAt,
		})
		return
	}

	writeJSON(w, http.StatusOK, presignResponse{
		Strategy: "server",
		BlobID:   blobID,
	})
}

type completeBlobRequest struct {
	BlobID      string `json:"blob_id"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type,omitempty"`
	Size        int64  `json:"size"`
}

// handleBlobComplete 在 CLI 完成 S3/RustFS 预签名直传后，校验对象已落桶并写入元数据登记。
func (s *Server) handleBlobComplete(w http.ResponseWriter, r *http.Request) {
	if s.blobs == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "blob store not configured")
		return
	}
	direct, ok := s.blobs.(blob.DirectUploader)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "current storage driver does not use direct upload completion")
		return
	}
	var req completeBlobRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	meta, err := direct.CompleteFileUpload(r.Context(), &blob.Meta{
		ID:          req.BlobID,
		Kind:        blob.KindFile,
		Filename:    req.Filename,
		ContentType: req.ContentType,
		Size:        req.Size,
	})
	if err != nil {
		writeBlobError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, meta)
}

// handleBlobUpload 处理服务端直收的单文件上传（kind=file）与静态 HTML 目录归档上传（kind=archive）。
// 查询参数：?kind=file|archive&filename=...&force=1
func (s *Server) handleBlobUpload(w http.ResponseWriter, r *http.Request) {
	if s.blobs == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "blob store not configured")
		return
	}
	q := r.URL.Query()
	kind := strings.ToLower(strings.TrimSpace(q.Get("kind")))
	if kind == "" {
		kind = blob.KindFile
	}
	filename := strings.TrimSpace(q.Get("filename"))
	if filename == "" {
		filename = "upload.bin"
	}
	force := q.Get("force") == "1" || strings.EqualFold(q.Get("force"), "true")

	var (
		meta *blob.Meta
		err  error
	)
	switch kind {
	case blob.KindFile:
		limit := s.maxFileBytes
		if force {
			// 强制上传仍设 512MB 防 OOM 护栏
			limit = 512 * 1024 * 1024
		}
		meta, err = s.blobs.PutFile(r.Context(), filename, r.Header.Get("Content-Type"), r.Body, limit)
	case blob.KindArchive:
		limit := s.maxArchiveBytes
		if force {
			limit = 512 * 1024 * 1024
		}
		meta, err = s.blobs.PutArchive(r.Context(), filename, r.Body, limit)
	default:
		writeJSONError(w, http.StatusBadRequest, "invalid blob kind (want file or archive)")
		return
	}
	if err != nil {
		writeBlobError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, meta)
}

// handleBlobRead 受控读取已上传的单文件或静态 HTML 目录子资源（统一经由控制面鉴权，保护私有 RustFS/OSS 桶凭据）。
func (s *Server) handleBlobRead(w http.ResponseWriter, r *http.Request) {
	if s.blobs == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "blob store not configured")
		return
	}
	blobID := r.PathValue("blobId")
	subPath := r.PathValue("subpath")

	meta, err := s.blobs.Stat(r.Context(), blobID)
	if err != nil {
		writeBlobError(w, err)
		return
	}
	download := parseBoolDefault(r.URL.Query().Get("download"), false)
	if download && meta.Kind == blob.KindArchive && subPath == "" {
		s.serveBlobArchiveDownload(w, r, meta, meta.Filename, r.URL.Query().Get("format"))
		return
	}
	if meta.Kind == blob.KindArchive && subPath == "" {
		if strings.Contains(meta.EntryFile, "/") {
			// 非根入口页重定向至规范子路径，保障页面内 ../assets/* 等相对路径正确解析。
			http.Redirect(w, r, "/api/blobs/"+meta.ID+"/"+meta.EntryFile, http.StatusFound)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/") {
			// 目录型 HTML 原型缺尾部斜杠时使用服务端规范路径 302 补齐，避免开放重定向风险。
			http.Redirect(w, r, "/api/blobs/"+meta.ID+"/", http.StatusFound)
			return
		}
	}

	rc, contentType, size, err := s.blobs.Open(r.Context(), blobID, subPath)
	if err != nil {
		writeBlobError(w, err)
		return
	}
	defer rc.Close()

	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if download {
		name := filepath.Base(subPath)
		if subPath == "" || name == "." || name == "/" {
			name = firstNonEmpty(meta.Filename, blobID)
		}
		setAttachmentHeader(w, name)
		w.Header().Set(headerArtifactArchive, "false")
		w.Header().Set("Cache-Control", "no-store")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=86400")
	}
	if rs, ok := rc.(io.ReadSeeker); ok {
		name := subPath
		if name == "" {
			name = meta.Filename
		}
		if name == "" {
			name = blobID
		}
		http.ServeContent(w, r, name, time.Time{}, rs)
		return
	}
	if size >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

func writeBlobError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, blob.ErrNotFound):
		writeJSONError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, blob.ErrTooLarge):
		writeJSONError(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, blob.ErrInvalidBlob):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
}

// DefaultMaxFileBytes 与 DefaultMaxArchiveBytes 对齐 core 配置默认值。
func defaultBlobLimits(cfg core.StorageConfig) (int64, int64) {
	return cfg.MaxFileBytes(), cfg.MaxArchiveBytes()
}
