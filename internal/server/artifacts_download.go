package server

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

const (
	headerArtifactArchive    = "X-Askify-Artifact-Archive"
	headerArchiveFormat      = "X-Askify-Archive-Format"
	headerContentDisposition = "Content-Disposition"
	contentTypeZip           = "application/zip"
	contentTypeGzip          = "application/gzip"
)

// handleArtifactDownload 提供统一产物导出下载端点（GET/HEAD /api/artifacts/{id}/download）。
// 支持单文件 Blob、目录归档 Blob（?format=zip|tar.gz，默认 zip）、本机路径文件/目录及 inline 文本；
// 外部 URL 产物不做服务端代理下载，直接返回 400。
func (s *Server) handleArtifactDownload(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	entry, ok := s.store.GetArtifactForUser(s.ownerScopeFromRequest(r), id, true, s.artifactBlobResolver(r.Context()))
	if !ok {
		writeJSONError(w, http.StatusNotFound, "artifact not found")
		return
	}

	format := blob.NormalizeArchiveFormat(r.URL.Query().Get("format"))
	switch entry.RefType {
	case core.RefBlob:
		s.serveArtifactBlobDownload(w, r, entry, format)
	case core.RefPath:
		s.serveArtifactPathDownload(w, r, entry, format)
	case core.RefInline:
		s.serveArtifactInlineDownload(w, r, entry)
	case core.RefURL:
		writeJSONError(w, http.StatusBadRequest, "external URL artifacts cannot be downloaded via server proxy")
	default:
		writeJSONError(w, http.StatusBadRequest, "unsupported artifact ref_type for download")
	}
}

func (s *Server) serveArtifactBlobDownload(w http.ResponseWriter, r *http.Request, entry *core.ArtifactEntry, format string) {
	if s.blobs == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "blob store not configured")
		return
	}
	rawRef := firstNonEmpty(entry.BlobID, entry.Ref)
	blobID, _, splitErr := blob.SplitBlobRef(rawRef)
	if splitErr != nil {
		writeBlobError(w, splitErr)
		return
	}
	meta, err := s.blobs.Stat(r.Context(), blobID)
	if err != nil {
		writeBlobError(w, err)
		return
	}
	if meta.Kind == blob.KindArchive {
		baseName := firstNonEmpty(entry.Filename, meta.Filename, entry.Title, entry.ID)
		s.serveBlobArchiveDownload(w, r, meta, baseName, format)
		return
	}

	rc, contentType, size, err := s.blobs.Open(r.Context(), blobID, "")
	if err != nil {
		writeBlobError(w, err)
		return
	}
	defer func() { _ = rc.Close() }()

	filename := sanitizeDownloadFilename(firstNonEmpty(entry.Filename, meta.Filename, entry.Title), blobID)
	if contentType == "" {
		contentType = firstNonEmpty(entry.Mime, meta.ContentType, "application/octet-stream")
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set(headerArtifactArchive, "false")
	setAttachmentHeader(w, filename)

	if rs, ok := rc.(io.ReadSeeker); ok {
		http.ServeContent(w, r, filename, time.Time{}, rs)
		return
	}
	if size >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, rc)
}

func (s *Server) serveBlobArchiveDownload(w http.ResponseWriter, r *http.Request, meta *blob.Meta, baseName, format string) {
	lister, ok := s.blobs.(blob.ArchiveLister)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "current blob store does not support archive export")
		return
	}
	files, err := lister.ListArchiveFiles(r.Context(), meta.ID)
	if err != nil {
		writeBlobError(w, err)
		return
	}
	if len(files) == 0 {
		writeJSONError(w, http.StatusNotFound, "archive has no files")
		return
	}

	format = blob.NormalizeArchiveFormat(format)
	downloadName := archiveDownloadName(firstNonEmpty(baseName, meta.Filename, meta.ID), format)
	ct := contentTypeZip
	if format == blob.ArchiveFormatTarGz {
		ct = contentTypeGzip
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set(headerArtifactArchive, "true")
	w.Header().Set(headerArchiveFormat, format)
	setAttachmentHeader(w, downloadName)

	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusOK)
	_ = blob.ExportArchive(r.Context(), s.blobs, meta.ID, format, w)
}

func (s *Server) serveArtifactPathDownload(w http.ResponseWriter, r *http.Request, entry *core.ArtifactEntry, format string) {
	clean := filepath.Clean(strings.TrimSpace(entry.Ref))
	if clean == "" || clean == "." {
		writeJSONError(w, http.StatusBadRequest, "artifact local path is empty")
		return
	}
	realPath, err := filepath.EvalSymlinks(clean)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusNotFound, "artifact local path does not exist")
			return
		}
		writeJSONError(w, http.StatusForbidden, "cannot access artifact local path")
		return
	}
	info, err := os.Stat(realPath) // #nosec G703 -- realPath comes from registered artifact record and EvalSymlinks
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "cannot stat artifact local path")
		return
	}

	if info.IsDir() {
		s.serveLocalDirArchiveDownload(w, r, realPath, firstNonEmpty(entry.Filename, filepath.Base(realPath), entry.Title, entry.ID), format)
		return
	}

	filename := sanitizeDownloadFilename(firstNonEmpty(entry.Filename, filepath.Base(realPath)), "artifact")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set(headerArtifactArchive, "false")
	setAttachmentHeader(w, filename)
	http.ServeFile(w, r, realPath) // #nosec G703 -- realPath strictly verified above
}

func (s *Server) serveLocalDirArchiveDownload(w http.ResponseWriter, r *http.Request, dirPath, baseName, format string) {
	limit := s.maxArchiveBytes
	if limit <= 0 {
		limit = 50 * 1024 * 1024
	}
	format = blob.NormalizeArchiveFormat(format)

	var buf bytes.Buffer
	var packErr error
	if format == blob.ArchiveFormatTarGz {
		_, _, packErr = blob.PackDirectoryTarGz(dirPath, &buf, limit)
	} else {
		_, _, packErr = blob.PackDirectoryZip(dirPath, &buf, limit)
	}
	if packErr != nil {
		writeBlobError(w, packErr)
		return
	}

	ct := contentTypeZip
	if format == blob.ArchiveFormatTarGz {
		ct = contentTypeGzip
	}
	downloadName := archiveDownloadName(baseName, format)
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set(headerArtifactArchive, "true")
	w.Header().Set(headerArchiveFormat, format)
	setAttachmentHeader(w, downloadName)
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) serveArtifactInlineDownload(w http.ResponseWriter, r *http.Request, entry *core.ArtifactEntry) {
	isMarkdown := entry.Kind == core.ArtifactKindMarkdown || strings.Contains(strings.ToLower(entry.Mime), "markdown")
	ext := ".txt"
	ct := "text/plain; charset=utf-8"
	if isMarkdown {
		ext = ".md"
		ct = "text/markdown; charset=utf-8"
	}
	if strings.TrimSpace(entry.Mime) != "" {
		ct = entry.Mime
	}

	rawName := strings.TrimSpace(entry.Filename)
	if rawName == "" {
		base := sanitizeDownloadFilename(firstNonEmpty(entry.Title, entry.ID), "artifact")
		if filepath.Ext(base) == "" {
			rawName = base + ext
		} else {
			rawName = base
		}
	}
	filename := sanitizeDownloadFilename(rawName, "artifact"+ext)
	payload := []byte(entry.Content)

	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set(headerArtifactArchive, "false")
	setAttachmentHeader(w, filename)
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(payload)
}

func sanitizeDownloadFilename(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	// 先取最后一段并清洗路径分隔符、控制字符及特殊文件名符号
	s = strings.ReplaceAll(s, "\\", "/")
	s = filepath.Base(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r < 0x20 || r == 0x7f:
			continue
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|':
			b.WriteByte('-')
		default:
			b.WriteRune(r)
		}
	}
	cleaned := strings.TrimSpace(strings.Trim(b.String(), "."))
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return fallback
	}
	return cleaned
}

func archiveDownloadName(baseName, format string) string {
	base := sanitizeDownloadFilename(baseName, "archive")
	lower := strings.ToLower(base)
	switch {
	case strings.HasSuffix(lower, ".tar.gz"):
		base = base[:len(base)-len(".tar.gz")]
	case strings.HasSuffix(lower, ".tgz"):
		base = base[:len(base)-len(".tgz")]
	case strings.HasSuffix(lower, ".zip"):
		base = base[:len(base)-len(".zip")]
	}
	base = strings.TrimSpace(base)
	if base == "" {
		base = "archive"
	}
	if blob.NormalizeArchiveFormat(format) == blob.ArchiveFormatTarGz {
		return base + ".tar.gz"
	}
	return base + ".zip"
}

func setAttachmentHeader(w http.ResponseWriter, filename string) {
	safe := sanitizeDownloadFilename(filename, "artifact")
	disp := mime.FormatMediaType("attachment", map[string]string{"filename": safe})
	if disp == "" {
		disp = `attachment; filename="artifact"`
	}
	w.Header().Set(headerContentDisposition, disp)
}
