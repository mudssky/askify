package blob

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	// ArchiveFormatZip 表示面向浏览器/桌面端友好的 .zip 归档导出格式。
	ArchiveFormatZip = "zip"
	// ArchiveFormatTarGz 表示面向 CLI 与跨实例无损搬运的 .tar.gz 归档导出格式。
	ArchiveFormatTarGz = "tar.gz"
)

// NormalizeArchiveFormat 规范化归档导出格式（仅允许 zip | tar.gz，默认 zip）。
func NormalizeArchiveFormat(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "tar.gz", "tgz", "targz":
		return ArchiveFormatTarGz
	default:
		return ArchiveFormatZip
	}
}

// PackDirectoryZip 将本地静态原型目录打包为 .zip 写入 w，过滤规则与 PackDirectoryTarGz 保持一致。
func PackDirectoryZip(dirPath string, w io.Writer, maxBytes int64) (totalBytes int64, fileCount int, err error) {
	cleanDir := filepath.Clean(dirPath)
	root, err := os.OpenRoot(cleanDir)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = root.Close() }()

	zw := zip.NewWriter(w)

	walkErr := filepath.WalkDir(cleanDir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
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
		if name == ".DS_Store" || name == "Thumbs.db" || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			return statErr
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		totalBytes += info.Size()
		if maxBytes > 0 && totalBytes > maxBytes {
			return fmt.Errorf("%w: directory size exceeds limit (%d MB)", ErrTooLarge, maxBytes/(1024*1024))
		}
		rel, relErr := filepath.Rel(cleanDir, p)
		if relErr != nil {
			return relErr
		}
		if err := appendFileToZip(zw, root, rel); err != nil {
			return err
		}
		fileCount++
		return nil
	})
	if walkErr != nil {
		_ = zw.Close()
		return totalBytes, fileCount, walkErr
	}
	if fileCount == 0 {
		_ = zw.Close()
		return 0, 0, fmt.Errorf("%w: directory %s has no regular files", ErrInvalidBlob, dirPath)
	}
	if err := zw.Close(); err != nil {
		return totalBytes, fileCount, err
	}
	return totalBytes, fileCount, nil
}

func appendFileToZip(zw *zip.Writer, root *os.Root, rel string) error {
	fw, err := zw.Create(filepath.ToSlash(rel))
	if err != nil {
		return err
	}
	f, err := root.Open(rel)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(fw, f)
	_ = f.Close()
	return copyErr
}

// ExportArchive 将存储后端中的归档型 Blob（KindArchive）按 zip 或 tar.gz 格式流式导出至 w。
func ExportArchive(ctx context.Context, store Store, id, format string, w io.Writer) error {
	lister, ok := store.(ArchiveLister)
	if !ok {
		return fmt.Errorf("%w: blob store %s does not support archive export", ErrInvalidBlob, store.Driver())
	}
	relPaths, err := lister.ListArchiveFiles(ctx, id)
	if err != nil {
		return err
	}
	if len(relPaths) == 0 {
		return fmt.Errorf("%w: archive %s has no files", ErrNotFound, id)
	}
	if NormalizeArchiveFormat(format) == ArchiveFormatTarGz {
		return exportArchiveTarGz(ctx, store, id, relPaths, w)
	}
	return exportArchiveZip(ctx, store, id, relPaths, w)
}

func exportArchiveZip(ctx context.Context, store Store, id string, relPaths []string, w io.Writer) error {
	zw := zip.NewWriter(w)
	for _, rel := range relPaths {
		rc, _, _, err := store.Open(ctx, id, rel)
		if err != nil {
			_ = zw.Close()
			return fmt.Errorf("open archive entry %s: %w", rel, err)
		}
		fw, err := zw.Create(rel)
		if err != nil {
			_ = rc.Close()
			_ = zw.Close()
			return err
		}
		_, copyErr := io.Copy(fw, rc)
		_ = rc.Close()
		if copyErr != nil {
			_ = zw.Close()
			return copyErr
		}
	}
	return zw.Close()
}

func exportArchiveTarGz(ctx context.Context, store Store, id string, relPaths []string, w io.Writer) error {
	gzw := gzip.NewWriter(w)
	tw := tar.NewWriter(gzw)
	for _, rel := range relPaths {
		rc, _, size, err := store.Open(ctx, id, rel)
		if err != nil {
			_ = tw.Close()
			_ = gzw.Close()
			return fmt.Errorf("open archive entry %s: %w", rel, err)
		}
		data, readErr := readAllForTar(rc, size)
		_ = rc.Close()
		if readErr != nil {
			_ = tw.Close()
			_ = gzw.Close()
			return readErr
		}
		hdr := &tar.Header{
			Name: rel,
			Mode: 0o644,
			Size: int64(len(data)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gzw.Close()
			return err
		}
		if _, err := tw.Write(data); err != nil {
			_ = tw.Close()
			_ = gzw.Close()
			return err
		}
	}
	if err := tw.Close(); err != nil {
		_ = gzw.Close()
		return err
	}
	return gzw.Close()
}

func readAllForTar(r io.Reader, sizeHint int64) ([]byte, error) {
	if sizeHint > 0 && sizeHint <= 64*1024*1024 {
		buf := make([]byte, 0, sizeHint)
		chunk := make([]byte, 32*1024)
		for {
			n, err := r.Read(chunk)
			if n > 0 {
				buf = append(buf, chunk[:n]...)
			}
			if err == io.EOF {
				return buf, nil
			}
			if err != nil {
				return nil, err
			}
		}
	}
	return io.ReadAll(r)
}

// MemoryFile 描述一条内存中的多文件静态资产（供远端 MCP 一次性打包上传为 archive）。
type MemoryFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// PackMemoryFilesTarGz 将内存中的多文件集合打包为 .tar.gz 写入 w，自动校验相对路径安全与总大小上限。
func PackMemoryFilesTarGz(files []MemoryFile, w io.Writer, maxBytes int64) (totalBytes int64, fileCount int, err error) {
	if len(files) == 0 {
		return 0, 0, fmt.Errorf("%w: files list is empty", ErrInvalidBlob)
	}
	gzw := gzip.NewWriter(w)
	tw := tar.NewWriter(gzw)
	seen := make(map[string]struct{}, len(files))

	for _, f := range files {
		cleanRel, cleanErr := CleanSubPath(f.Path)
		if cleanErr != nil || cleanRel == "" {
			_ = tw.Close()
			_ = gzw.Close()
			return 0, 0, fmt.Errorf("%w: invalid file path %q", ErrInvalidBlob, f.Path)
		}
		if _, dup := seen[cleanRel]; dup {
			_ = tw.Close()
			_ = gzw.Close()
			return 0, 0, fmt.Errorf("%w: duplicate file path %q", ErrInvalidBlob, cleanRel)
		}
		seen[cleanRel] = struct{}{}

		data := []byte(f.Content)
		totalBytes += int64(len(data))
		if maxBytes > 0 && totalBytes > maxBytes {
			_ = tw.Close()
			_ = gzw.Close()
			return totalBytes, fileCount, fmt.Errorf("%w: files size exceeds limit (%d MB)", ErrTooLarge, maxBytes/(1024*1024))
		}
		hdr := &tar.Header{
			Name: cleanRel,
			Mode: 0o644,
			Size: int64(len(data)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gzw.Close()
			return totalBytes, fileCount, err
		}
		if _, err := tw.Write(data); err != nil {
			_ = tw.Close()
			_ = gzw.Close()
			return totalBytes, fileCount, err
		}
		fileCount++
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

// ExtractTarGzToDir 安全解压 .tar.gz 归档至目标目录（复用 readSafeArchive 拒绝路径穿越、符号链接与超大炸弹）。
func ExtractTarGzToDir(r io.Reader, destDir string, maxBytes int64) (fileCount int, totalBytes int64, err error) {
	_, entries, total, err := readSafeArchive(r, maxBytes)
	if err != nil {
		return 0, 0, err
	}
	cleanDest := filepath.Clean(destDir)
	if err := os.MkdirAll(cleanDest, 0o750); err != nil {
		return 0, 0, fmt.Errorf("create extract dir %s: %w", cleanDest, err)
	}
	for _, entry := range entries {
		target := filepath.Join(cleanDest, filepath.FromSlash(entry.RelPath))
		rel, relErr := filepath.Rel(cleanDest, target)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return 0, 0, fmt.Errorf("%w: unsafe extract target %q", ErrInvalidBlob, entry.RelPath)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return 0, 0, fmt.Errorf("create extract parent %s: %w", filepath.Dir(target), err)
		}
		if err := os.WriteFile(target, entry.Data, 0o600); err != nil {
			return 0, 0, fmt.Errorf("write extracted file %s: %w", target, err)
		}
	}
	return len(entries), total, nil
}
