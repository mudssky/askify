package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// LocalStore 将上传资产保存在服务端本地目录（<data-dir>/blobs/<blobID>/），
// 按内容 SHA-256 去重，作为未配置 S3/RustFS 时的零配置默认上传后端。
type LocalStore struct {
	root string
}

// NewLocalStore 创建服务端本地上传存储目录。
func NewLocalStore(root string) (*LocalStore, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("create local blob root %s: %w", root, err)
	}
	return &LocalStore{root: filepath.Clean(root)}, nil
}

// Driver 返回 "local"。
func (s *LocalStore) Driver() string {
	return "local"
}

// PutFile 接收单文件流并按 SHA-256 去重落盘。
func (s *LocalStore) PutFile(_ context.Context, filename, contentType string, r io.Reader, maxBytes int64) (*Meta, error) {
	cleanName := SanitizeFilename(filename)

	var reader io.Reader = r
	if maxBytes > 0 {
		reader = io.LimitReader(r, maxBytes+1)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("read upload file: %w", err)
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w: file exceeds %d bytes", ErrTooLarge, maxBytes)
	}

	sum := sha256.Sum256(data)
	id := "f-" + hex.EncodeToString(sum[:16])

	ct := strings.TrimSpace(contentType)
	if ct == "" || ct == "application/octet-stream" {
		ct = DetectContentType(cleanName, data)
	}

	dir := filepath.Join(s.root, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("mkdir blob dir: %w", err)
	}

	meta := &Meta{
		ID:          id,
		Kind:        KindFile,
		Filename:    cleanName,
		ContentType: ct,
		Size:        int64(len(data)),
	}

	dataPath := filepath.Join(dir, "payload")
	// 旧版本可能在最终路径留下中断写入的残片。只复用长度和内容均匹配的文件。
	if !payloadMatches(dataPath, int64(len(data)), sum) {
		if err := writeLocalAtomic(dataPath, data); err != nil {
			return nil, fmt.Errorf("write blob payload: %w", err)
		}
	}
	if err := writeMetaFile(filepath.Join(dir, "meta.json"), meta); err != nil {
		return nil, err
	}
	return meta, nil
}

// PutArchive 接收多文件静态 HTML 目录 .tar.gz 归档，安全校验后展开到服务端本地目录。
func (s *LocalStore) PutArchive(_ context.Context, name string, r io.Reader, maxBytes int64) (*Meta, error) {
	hashHex, entries, totalSize, err := readSafeArchive(r, maxBytes)
	if err != nil {
		return nil, err
	}

	id := "d-" + hashHex[:32]
	dir := filepath.Join(s.root, id)
	filesRoot := filepath.Join(dir, "files")
	if err := os.MkdirAll(filesRoot, 0o700); err != nil {
		return nil, fmt.Errorf("mkdir archive dir: %w", err)
	}

	entryFile := ""
	relPaths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.RelPath == "index.html" {
			entryFile = "index.html"
		}
		relPaths = append(relPaths, entry.RelPath)
		target := filepath.Join(filesRoot, filepath.FromSlash(entry.RelPath))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return nil, fmt.Errorf("mkdir archive subpath: %w", err)
		}
		if err := os.WriteFile(target, entry.Data, 0o600); err != nil {
			return nil, fmt.Errorf("write archive entry %s: %w", entry.RelPath, err)
		}
	}
	slices.Sort(relPaths)
	if entryFile == "" && len(entries) > 0 {
		entryFile = entries[0].RelPath
	}

	meta := &Meta{
		ID:          id,
		Kind:        KindArchive,
		Filename:    SanitizeFilename(name),
		ContentType: "text/html; charset=utf-8",
		Size:        totalSize,
		EntryFile:   entryFile,
		Files:       relPaths,
	}
	if err := writeMetaFile(filepath.Join(dir, "meta.json"), meta); err != nil {
		return nil, err
	}
	return meta, nil
}

// Stat 读取指定 blob 的元数据。
func (s *LocalStore) Stat(_ context.Context, id string) (*Meta, error) {
	if err := ValidateBlobID(id); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(s.root, id, "meta.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var meta Meta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

// Open 打开单文件或目录资产的指定子文件。
func (s *LocalStore) Open(ctx context.Context, id, subPath string) (io.ReadCloser, string, int64, error) {
	meta, err := s.Stat(ctx, id)
	if err != nil {
		return nil, "", 0, err
	}

	cleanSub, err := CleanSubPath(subPath)
	if err != nil {
		return nil, "", 0, err
	}

	if meta.Kind == KindFile {
		if cleanSub != "" && cleanSub != meta.Filename {
			return nil, "", 0, ErrNotFound
		}
		p := filepath.Join(s.root, id, "payload")
		f, err := os.Open(p)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, "", 0, ErrNotFound
			}
			return nil, "", 0, err
		}
		info, _ := f.Stat()
		var sz int64
		if info != nil {
			sz = info.Size()
		}
		return f, meta.ContentType, sz, nil
	}

	// KindArchive: 解析目录内子文件，空子路径默认取 entry_file（index.html）。
	if cleanSub == "" {
		cleanSub = meta.EntryFile
		if cleanSub == "" {
			cleanSub = "index.html"
		}
	}
	filesRoot := filepath.Join(s.root, id, "files")
	target := filepath.Join(filesRoot, filepath.FromSlash(cleanSub))
	rel, relErr := filepath.Rel(filesRoot, target)
	if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, "", 0, ErrInvalidBlob
	}
	f, err := os.Open(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, "", 0, ErrNotFound
		}
		return nil, "", 0, err
	}
	info, statErr := f.Stat()
	if statErr != nil || info.IsDir() {
		_ = f.Close()
		return nil, "", 0, ErrNotFound
	}
	return f, DetectContentType(cleanSub, nil), info.Size(), nil
}

// ListArchiveFiles 返回归档型 Blob 内部全部有序相对路径（优先读取 meta.Files，兼容存量归档扫描 files/）。
func (s *LocalStore) ListArchiveFiles(ctx context.Context, id string) ([]string, error) {
	meta, err := s.Stat(ctx, id)
	if err != nil {
		return nil, err
	}
	if meta.Kind != KindArchive {
		return nil, fmt.Errorf("%w: blob %s is not an archive", ErrInvalidBlob, id)
	}
	if len(meta.Files) > 0 {
		out := slices.Clone(meta.Files)
		slices.Sort(out)
		return out, nil
	}

	filesRoot := filepath.Join(s.root, id, "files")
	var rels []string
	walkErr := filepath.WalkDir(filesRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, relErr := filepath.Rel(filesRoot, p)
		if relErr != nil {
			return relErr
		}
		cleanRel, cleanErr := CleanSubPath(filepath.ToSlash(rel))
		if cleanErr != nil {
			return cleanErr
		}
		if cleanRel == "" {
			return nil
		}
		rels = append(rels, cleanRel)
		return nil
	})
	if walkErr != nil {
		if errors.Is(walkErr, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, walkErr
	}
	slices.Sort(rels)
	return rels, nil
}

func writeMetaFile(path string, meta *Meta) error {
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return writeLocalAtomic(path, raw)
}

func payloadMatches(path string, size int64, sum [sha256.Size]byte) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return false
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	return err == nil && n == size && bytes.Equal(h.Sum(nil), sum[:])
}

// 使用同目录独立暂存文件，避免并发上传共享临时文件或暴露半写入的内容。
func writeLocalAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".upload-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }()
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp, path)
}
