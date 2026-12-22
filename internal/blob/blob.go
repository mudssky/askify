package blob

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	// KindFile 表示单文件资产（截图、单页 HTML、Markdown 等）。
	KindFile = "file"
	// KindArchive 表示多文件静态目录资产（如包含 index.html 与 assets/ 的原型目录）。
	KindArchive = "archive"

	maxArchiveEntries = 2048
)

var (
	// ErrNotFound 表示请求的 blob 或子路径不存在。
	ErrNotFound = errors.New("blob not found")
	// ErrInvalidBlob 表示 blob ID、子路径或归档包存在非法/不安全内容。
	ErrInvalidBlob = errors.New("invalid blob")
	// ErrTooLarge 表示上传文件或目录超过安全阈值。
	ErrTooLarge = errors.New("blob exceeds size limit")
)

// Meta 描述已上传资产的元数据。
type Meta struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"` // "file" | "archive"
	Filename    string   `json:"filename,omitempty"`
	ContentType string   `json:"content_type,omitempty"`
	Size        int64    `json:"size"`
	EntryFile   string   `json:"entry_file,omitempty"`
	Files       []string `json:"files,omitempty"`
}

// Store 抽象上传资产存储后端（Local 本地目录 / S3 兼容 RustFS·阿里云 OSS）。
type Store interface {
	Driver() string
	PutFile(ctx context.Context, filename, contentType string, r io.Reader, maxBytes int64) (*Meta, error)
	PutArchive(ctx context.Context, name string, r io.Reader, maxBytes int64) (*Meta, error)
	Stat(ctx context.Context, id string) (*Meta, error)
	// Open 打开单文件或目录资产下的指定子路径；返回数据流、Content-Type 与大小。
	Open(ctx context.Context, id, subPath string) (rc io.ReadCloser, contentType string, size int64, err error)
}

// ArchiveLister 供归档型 Blob（KindArchive）列举内部全部相对文件路径，用于整包导出为 zip / tar.gz。
type ArchiveLister interface {
	ListArchiveFiles(ctx context.Context, id string) ([]string, error)
}

// PresignResult 描述服务端签发给 CLI 的直传预签名信息。
type PresignResult struct {
	BlobID    string            `json:"blob_id"`
	Method    string            `json:"method"`
	UploadURL string            `json:"upload_url"`
	Headers   map[string]string `json:"headers,omitempty"`
	ExpiresAt string            `json:"expires_at"`
}

// DirectUploader 是 S3 等对象存储后端可选实现的直传扩展接口：
// 由中心服务端签发短时效 Presigned PUT URL，工作机 CLI 直传对象存储（省一道中转、零密钥分发）。
type DirectUploader interface {
	DirectUploadEnabled() bool
	PresignPutFile(id, contentType string, ttlSeconds int) (*PresignResult, error)
	CompleteFileUpload(ctx context.Context, meta *Meta) (*Meta, error)
}

// FileBlobIDFromSHA256 按统一规则把 64 位 SHA-256 摘要映射为内容寻址的 file blob ID（用于去重秒传）。
func FileBlobIDFromSHA256(sha256Hex string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(sha256Hex))
	if len(s) < 32 {
		return "", fmt.Errorf("%w: sha256 hex too short", ErrInvalidBlob)
	}
	for _, ch := range s {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return "", fmt.Errorf("%w: invalid sha256 hex", ErrInvalidBlob)
		}
	}
	return "f-" + s[:32], nil
}

// ValidateBlobID 校验 blob ID 仅包含安全字符，杜绝目录穿越。
func ValidateBlobID(id string) error {
	if id == "" || len(id) > 128 {
		return fmt.Errorf("%w: invalid id length", ErrInvalidBlob)
	}
	for _, ch := range id {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' {
			continue
		}
		return fmt.Errorf("%w: illegal character in blob id %q", ErrInvalidBlob, id)
	}
	return nil
}

// SplitBlobRef 解析可能带有目录归档子入口路径的 Blob 引用（如 "d-<hash>/lessons/0001.html"）。
// 若不带子路径，返回 (blobID, "", nil)；若带子路径，分别校验 BlobID 与相对路径防止穿越。
func SplitBlobRef(ref string) (blobID, entryPath string, err error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return "", "", fmt.Errorf("%w: empty blob ref", ErrInvalidBlob)
	}
	id, sub, hasSlash := strings.Cut(trimmed, "/")
	if err := ValidateBlobID(id); err != nil {
		return "", "", err
	}
	if !hasSlash || strings.TrimSpace(sub) == "" {
		return id, "", nil
	}
	cleanSub, err := CleanSubPath(sub)
	if err != nil {
		return "", "", err
	}
	return id, cleanSub, nil
}

// CleanSubPath 清洗并校验目录资产的子路径，拒绝 ".."、反斜杠与空字节。
func CleanSubPath(raw string) (string, error) {
	if strings.ContainsRune(raw, 0) || strings.Contains(raw, `\`) {
		return "", fmt.Errorf("%w: illegal subpath %q", ErrInvalidBlob, raw)
	}
	trimmed := strings.TrimPrefix(raw, "/")
	if trimmed == "" {
		return "", nil
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: path traversal rejected", ErrInvalidBlob)
		}
	}
	cleaned := strings.TrimPrefix(path.Clean("/"+trimmed), "/")
	if cleaned == "." {
		return "", nil
	}
	return cleaned, nil
}

// SanitizeFilename 清洗上传文件名，仅保留安全 basename。
func SanitizeFilename(raw string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	if base == "" || base == "." || base == "/" || base == `\` {
		return "file.bin"
	}
	return strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == 0 {
			return '_'
		}
		return r
	}, base)
}

// DetectContentType 优先按扩展名推断 MIME，兜底用前 512 字节嗅探。
func DetectContentType(filename string, sample []byte) string {
	if ext := strings.ToLower(filepath.Ext(filename)); ext != "" {
		switch ext {
		case ".md", ".markdown":
			return "text/markdown; charset=utf-8"
		case ".svg":
			return "image/svg+xml"
		case ".webp":
			return "image/webp"
		case ".html", ".htm":
			return "text/html; charset=utf-8"
		case ".js", ".mjs":
			return "application/javascript; charset=utf-8"
		case ".css":
			return "text/css; charset=utf-8"
		case ".json":
			return "application/json; charset=utf-8"
		case ".mp3":
			return "audio/mpeg"
		case ".wav":
			return "audio/wav"
		case ".ogg", ".oga":
			return "audio/ogg"
		case ".m4a":
			return "audio/mp4"
		case ".webm":
			return "audio/webm"
		case ".flac":
			return "audio/flac"
		case ".aac":
			return "audio/aac"
		}
		if m := mime.TypeByExtension(ext); m != "" {
			return m
		}
	}
	if len(sample) > 0 {
		return http.DetectContentType(sample)
	}
	return "application/octet-stream"
}

// archiveEntry 表示从安全校验后的 tar.gz 中解出的单个普通文件。
type archiveEntry struct {
	RelPath     string
	ContentType string
	Data        []byte
}

// readSafeArchive 流式读取并校验 .tar.gz 归档：
// - 拒绝路径穿越、绝对路径、符号链接/硬链接；
// - 限制总解压字节数与文件数，防 zip-bomb；
// - 返回归档内容 SHA-256 哈希与全部普通文件条目。
func readSafeArchive(r io.Reader, maxBytes int64) (hashHex string, entries []archiveEntry, totalSize int64, err error) {
	var limited io.Reader = r
	if maxBytes > 0 {
		limited = io.LimitReader(r, maxBytes+1)
	}
	hasher := sha256.New()
	tee := io.TeeReader(limited, hasher)

	gzr, err := gzip.NewReader(tee)
	if err != nil {
		return "", nil, 0, fmt.Errorf("%w: invalid gzip archive: %w", ErrInvalidBlob, err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	var compressedCheck int64
	_ = compressedCheck

	for {
		hdr, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return "", nil, 0, fmt.Errorf("%w: read tar entry: %w", ErrInvalidBlob, nextErr)
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			return "", nil, 0, fmt.Errorf("%w: symlinks are not allowed in uploaded archive (%s)", ErrInvalidBlob, hdr.Name)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		if len(entries) >= maxArchiveEntries {
			return "", nil, 0, fmt.Errorf("%w: archive exceeds max file count (%d)", ErrTooLarge, maxArchiveEntries)
		}

		cleanRel, relErr := CleanSubPath(hdr.Name)
		if relErr != nil || cleanRel == "" {
			return "", nil, 0, fmt.Errorf("%w: unsafe archive path %q", ErrInvalidBlob, hdr.Name)
		}

		var entryReader io.Reader = tr
		if maxBytes > 0 {
			remain := maxBytes - totalSize
			if remain < 0 {
				return "", nil, 0, ErrTooLarge
			}
			entryReader = io.LimitReader(tr, remain+1)
		}
		data, readErr := io.ReadAll(entryReader)
		if readErr != nil {
			return "", nil, 0, fmt.Errorf("%w: read archive file %s: %w", ErrInvalidBlob, cleanRel, readErr)
		}
		totalSize += int64(len(data))
		if maxBytes > 0 && totalSize > maxBytes {
			return "", nil, 0, fmt.Errorf("%w: archive uncompressed size exceeds limit (%d bytes)", ErrTooLarge, maxBytes)
		}

		entries = append(entries, archiveEntry{
			RelPath:     cleanRel,
			ContentType: DetectContentType(cleanRel, data),
			Data:        data,
		})
	}
	// 读完剩余 gzip 尾字节确保 SHA-256 完整
	_, _ = io.Copy(io.Discard, tee)

	if len(entries) == 0 {
		return "", nil, 0, fmt.Errorf("%w: archive contains no files", ErrInvalidBlob)
	}
	return hex.EncodeToString(hasher.Sum(nil)), entries, totalSize, nil
}

// PackDirectoryTarGz 将本地静态原型目录打包为 .tar.gz 写入 w，自动跳过 .git / node_modules 与符号链接，
// 供 CLI 客户端在上传前执行采集与体积检查。
func PackDirectoryTarGz(dirPath string, w io.Writer, maxBytes int64) (totalBytes int64, fileCount int, err error) {
	cleanDir := filepath.Clean(dirPath)
	gzw := gzip.NewWriter(w)
	tw := tar.NewWriter(gzw)

	walkErr := filepath.WalkDir(cleanDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == cleanDir {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "node_modules" || name == ".vite" {
				return filepath.SkipDir
			}
			return nil
		}
		if name == ".DS_Store" || name == "Thumbs.db" {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil || !info.Mode().IsRegular() {
			return nil
		}

		totalBytes += info.Size()
		if maxBytes > 0 && totalBytes > maxBytes {
			return fmt.Errorf("%w: directory size exceeds limit (%d MB); use --force-upload or --local-ref", ErrTooLarge, maxBytes/(1024*1024))
		}

		rel, relErr := filepath.Rel(cleanDir, p)
		if relErr != nil {
			return relErr
		}
		relSlash := filepath.ToSlash(rel)

		hdr := &tar.Header{
			Name: relSlash,
			Mode: 0o644,
			Size: info.Size(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		f, openErr := os.Open(p)
		if openErr != nil {
			return openErr
		}
		_, copyErr := io.Copy(tw, f)
		_ = f.Close()
		if copyErr != nil {
			return copyErr
		}
		fileCount++
		return nil
	})
	if walkErr != nil {
		_ = tw.Close()
		_ = gzw.Close()
		return totalBytes, fileCount, walkErr
	}
	if fileCount == 0 {
		_ = tw.Close()
		_ = gzw.Close()
		return 0, 0, fmt.Errorf("%w: directory %s has no regular files", ErrInvalidBlob, dirPath)
	}
	if err := tw.Close(); err != nil {
		_ = gzw.Close()
		return totalBytes, fileCount, err
	}
	if err := gzw.Close(); err != nil {
		return totalBytes, fileCount, err
	}
	return totalBytes, fileCount, nil
}
