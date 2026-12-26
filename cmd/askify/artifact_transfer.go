package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

const (
	flagNameOut         = "out"
	flagNameFormat      = "format"
	flagNameTo          = "to"
	flagNameToToken     = "to-token"
	flagNameFrom        = "from"
	flagNameFolder      = "folder"
	flagNameShare       = "share"
	maxDownloadBytesCLI = 512 * 1024 * 1024
)

type artifactDownloadStream struct {
	Body          io.ReadCloser
	Filename      string
	ContentType   string
	IsArchive     bool
	ArchiveFormat string
}

type artifactDownloadResult struct {
	ID            string `json:"id"`
	Path          string `json:"path"`
	IsArchive     bool   `json:"is_archive"`
	Extracted     bool   `json:"extracted"`
	ArchiveFormat string `json:"archive_format,omitempty"`
	Files         int    `json:"files,omitempty"`
	Bytes         int64  `json:"bytes"`
	SHA256        string `json:"sha256,omitempty"`
}

type artifactCopyResultItem struct {
	SourceID     string `json:"source_id"`
	TargetID     string `json:"target_id"`
	Target       string `json:"target"`
	TargetServer string `json:"target_server"`
	Title        string `json:"title"`
	RefType      string `json:"ref_type"`
	BlobID       string `json:"blob_id,omitempty"`
	PreviewURL   string `json:"preview_url,omitempty"`
	WorkbenchURL string `json:"workbench_url,omitempty"`
	ShareURL     string `json:"share_url,omitempty"`
	DirectURL    string `json:"direct_url,omitempty"`
}

func (c *apiClient) getArtifact(ctx context.Context, id string) (*core.ArtifactEntry, error) {
	var out core.ArtifactEntry
	if err := c.doJSON(ctx, http.MethodGet, "/api/artifacts/"+url.PathEscape(strings.TrimSpace(id)), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *apiClient) openArtifactDownload(ctx context.Context, id, format string) (*artifactDownloadStream, error) {
	endpoint := "/api/artifacts/" + url.PathEscape(strings.TrimSpace(id)) + "/download"
	if strings.TrimSpace(format) != "" {
		endpoint += "?format=" + url.QueryEscape(blob.NormalizeArchiveFormat(format))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+endpoint, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("create download request: %w", err)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s failed: %w", c.baseURL+endpoint, err)
	}
	if resp.StatusCode >= 400 {
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var errBody struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &errBody) == nil && errBody.Error != "" {
			return nil, fmt.Errorf("server error (%d): %s", resp.StatusCode, errBody.Error)
		}
		return nil, fmt.Errorf("server error (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	filename := parseDownloadFilename(resp.Header.Get("Content-Disposition"), strings.TrimSpace(id))
	return &artifactDownloadStream{
		Body:          resp.Body,
		Filename:      filename,
		ContentType:   strings.TrimSpace(resp.Header.Get("Content-Type")),
		IsArchive:     strings.EqualFold(strings.TrimSpace(resp.Header.Get("X-Askify-Artifact-Archive")), "true"),
		ArchiveFormat: strings.TrimSpace(resp.Header.Get("X-Askify-Archive-Format")),
	}, nil
}

func parseDownloadFilename(contentDisp, fallback string) string {
	if contentDisp != "" {
		if _, params, err := mime.ParseMediaType(contentDisp); err == nil {
			if name := strings.TrimSpace(params["filename"]); name != "" {
				return safeLocalBaseName(name, fallback)
			}
		}
	}
	return safeLocalBaseName(fallback, "artifact")
}

func safeLocalBaseName(raw, fallback string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	base := filepath.Base(cleaned)
	if base == "" || base == "." || base == ".." || base == "/" {
		return fallback
	}
	return base
}

func stripArchiveSuffix(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".tar.gz"):
		return name[:len(name)-len(".tar.gz")]
	case strings.HasSuffix(lower, ".tgz"):
		return name[:len(name)-len(".tgz")]
	case strings.HasSuffix(lower, ".zip"):
		return name[:len(name)-len(".zip")]
	default:
		return name
	}
}

func inferDownloadOptions(outFlag, formatFlag string, archiveFlag bool) (reqFormat string, keepArchive bool) {
	lowerOut := strings.ToLower(strings.TrimSpace(outFlag))
	explicitFormat := strings.TrimSpace(formatFlag) != ""
	switch {
	case explicitFormat:
		reqFormat = blob.NormalizeArchiveFormat(formatFlag)
		keepArchive = archiveFlag || strings.HasSuffix(lowerOut, ".zip") || strings.HasSuffix(lowerOut, ".tar.gz") || strings.HasSuffix(lowerOut, ".tgz")
	case strings.HasSuffix(lowerOut, ".zip"):
		reqFormat = blob.ArchiveFormatZip
		keepArchive = true
	case strings.HasSuffix(lowerOut, ".tar.gz") || strings.HasSuffix(lowerOut, ".tgz"):
		reqFormat = blob.ArchiveFormatTarGz
		keepArchive = true
	case archiveFlag:
		reqFormat = blob.ArchiveFormatZip
		keepArchive = true
	default:
		reqFormat = blob.ArchiveFormatTarGz
		keepArchive = false
	}
	return reqFormat, keepArchive
}

func resolveDownloadFilePath(outFlag, serverFilename string) string {
	safeName := safeLocalBaseName(serverFilename, "artifact")
	trimmedOut := strings.TrimSpace(outFlag)
	if trimmedOut == "" {
		return safeName
	}
	if info, err := os.Stat(trimmedOut); err == nil && info.IsDir() {
		return filepath.Join(trimmedOut, safeName)
	}
	if strings.HasSuffix(trimmedOut, string(os.PathSeparator)) || strings.HasSuffix(trimmedOut, "/") {
		return filepath.Join(trimmedOut, safeName)
	}
	return trimmedOut
}

func writeStreamAtomicFile(targetPath string, r io.Reader) (written int64, shaHex string, err error) {
	parent := filepath.Dir(targetPath)
	if parent != "" && parent != "." {
		if mkErr := os.MkdirAll(parent, 0o750); mkErr != nil {
			return 0, "", fmt.Errorf("create output directory %s: %w", parent, mkErr)
		}
	}
	tmp, err := os.CreateTemp(parent, ".askify-dl-*")
	if err != nil {
		return 0, "", fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(r, maxDownloadBytesCLI+1))
	closeErr := tmp.Close()
	if copyErr != nil {
		return 0, "", fmt.Errorf("write output file: %w", copyErr)
	}
	if closeErr != nil {
		return 0, "", fmt.Errorf("close output file: %w", closeErr)
	}
	if n > maxDownloadBytesCLI {
		return 0, "", fmt.Errorf("downloaded payload exceeds safety limit (%d MB)", maxDownloadBytesCLI/(1024*1024))
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return 0, "", fmt.Errorf("move output file to %s: %w", targetPath, err)
	}
	cleanup = false
	return n, hex.EncodeToString(hasher.Sum(nil)), nil
}

func runArtifactDownload(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("artifact download", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag  string
		tokenFlag   string
		configFlag  string
		outFlag     string
		formatFlag  string
		archiveFlag bool
		jsonFlag    bool
	)
	fs.StringVar(&serverFlag, shareFlagSrv, "", "服务端地址")
	fs.StringVar(&tokenFlag, shareFlagTok, "", "鉴权 Token")
	fs.StringVar(&configFlag, shareFlagCfg, "", "配置文件路径")
	fs.StringVar(&outFlag, flagNameOut, "", "本地输出文件或目录路径")
	fs.StringVar(&outFlag, "o", "", "本地输出文件或目录路径（--out 简写）")
	fs.StringVar(&formatFlag, flagNameFormat, "", "归档下载格式（zip | tar.gz）")
	fs.BoolVar(&archiveFlag, "archive", false, "下载目录归档产物时保留压缩包而不自动解压")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 格式输出结果")

	valueFlags := map[string]bool{
		shareFlagSrv:   true,
		shareFlagTok:   true,
		shareFlagCfg:   true,
		flagNameOut:    true,
		"o":            true,
		flagNameFormat: true,
	}
	if err := fs.Parse(reorderFlagArgs(args, valueFlags)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("artifact download 需要提供产物 ID（用法: askify artifact download <artifact-id> [-o PATH] [--archive] [--format zip|tar.gz]）")
	}

	artifactID := strings.TrimSpace(fs.Arg(0))
	reqFormat, keepArchive := inferDownloadOptions(outFlag, formatFlag, archiveFlag)
	client := newAPIClient(serverFlag, tokenFlag, configFlag)

	dl, err := client.openArtifactDownload(context.Background(), artifactID, reqFormat)
	if err != nil {
		return err
	}
	defer func() { _ = dl.Body.Close() }()

	res, err := saveArtifactDownload(artifactID, outFlag, keepArchive, dl)
	if err != nil {
		return err
	}

	if jsonFlag {
		return writePrettyJSON(ioSet.out, res)
	}
	if res.Extracted {
		fmt.Fprintf(ioSet.out, "已解压目录产物 %s -> %s（%d 个文件，%d 字节）\n", res.ID, res.Path, res.Files, res.Bytes)
	} else {
		fmt.Fprintf(ioSet.out, "已下载产物 %s -> %s（%d 字节）\n", res.ID, res.Path, res.Bytes)
	}
	return nil
}

func saveArtifactDownload(artifactID, outFlag string, keepArchive bool, dl *artifactDownloadStream) (*artifactDownloadResult, error) {
	if dl.IsArchive && !keepArchive && dl.ArchiveFormat == blob.ArchiveFormatTarGz {
		destDir := strings.TrimSpace(outFlag)
		if destDir == "" {
			destDir = safeLocalBaseName(stripArchiveSuffix(dl.Filename), artifactID)
		}
		files, totalBytes, err := blob.ExtractTarGzToDir(dl.Body, destDir, maxDownloadBytesCLI)
		if err != nil {
			return nil, fmt.Errorf("extract archive to %s: %w", destDir, err)
		}
		return &artifactDownloadResult{
			ID:            artifactID,
			Path:          destDir,
			IsArchive:     true,
			Extracted:     true,
			ArchiveFormat: dl.ArchiveFormat,
			Files:         files,
			Bytes:         totalBytes,
		}, nil
	}

	targetPath := resolveDownloadFilePath(outFlag, dl.Filename)
	written, shaHex, err := writeStreamAtomicFile(targetPath, dl.Body)
	if err != nil {
		return nil, err
	}
	return &artifactDownloadResult{
		ID:            artifactID,
		Path:          targetPath,
		IsArchive:     dl.IsArchive,
		Extracted:     false,
		ArchiveFormat: dl.ArchiveFormat,
		Bytes:         written,
		SHA256:        shaHex,
	}, nil
}

func resolveProfileSpecClient(spec, tokenOverride, configPath string) (*apiClient, string, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return nil, "", errors.New("profile or server URL is empty")
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		tok := strings.TrimSpace(tokenOverride)
		if tok == "" {
			// 显式指定外部 URL 且未提供 token 时，绝不泄漏当前默认实例的 Token。
			tok = profileClearAuthSentinel
		}
		return newAPIClient(trimmed, tok, configPath), trimmed, nil
	}

	res, _, err := loadCLIConfigResultWithOverrides(configPath, map[string]any{
		"profile": trimmed,
	})
	if err != nil {
		return nil, "", err
	}
	cfg := res.Config
	key := cfg.ActiveProfile
	prof := cfg.Profiles[key]
	tok := strings.TrimSpace(tokenOverride)
	if tok == "" {
		tok = strings.TrimSpace(cfg.Token)
		if tok == "" {
			tok = profileClearAuthSentinel
		}
	}
	display := key
	if strings.TrimSpace(prof.Label) != "" && !strings.EqualFold(prof.Label, key) {
		display = fmt.Sprintf("%s (%s)", key, prof.Label)
	}
	return newAPIClient(cfg.Server, tok, configPath), display, nil
}

func normalizeCopyShareMode(raw string) (core.ShareMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return "", nil
	case "readonly", "read_only", "read-only", "view":
		return core.ShareModeView, nil
	default:
		return "", fmt.Errorf("unsupported --share mode %q (expected readonly)", raw)
	}
}

func runArtifactCopy(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("artifact copy", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag      string
		tokenFlag       string
		configFlag      string
		fromFlag        string
		toFlag          string
		toTokenFlag     string
		folderFlag      string
		projectFlag     string
		shareFlag       string
		forceUploadFlag bool
		jsonFlag        bool
	)
	fs.StringVar(&serverFlag, shareFlagSrv, "", "源服务端地址")
	fs.StringVar(&tokenFlag, shareFlagTok, "", "源鉴权 Token")
	fs.StringVar(&configFlag, shareFlagCfg, "", "配置文件路径")
	fs.StringVar(&fromFlag, flagNameFrom, "", "源实例档案名或别名（不传则使用当前默认或 --profile）")
	fs.StringVar(&toFlag, flagNameTo, "", "目标实例档案名、别名或服务端 URL（必填，如 work / 公司）")
	fs.StringVar(&toTokenFlag, flagNameToToken, "", "目标实例鉴权 Token（可选，覆盖档案内置 Token）")
	fs.StringVar(&folderFlag, flagNameFolder, "", "覆盖目标产物虚拟目录路径")
	fs.StringVar(&projectFlag, flagNameProject, "", "覆盖目标产物所属项目名")
	fs.StringVar(&shareFlag, flagNameShare, "", "复制完成后立即在目标实例生成分享链接（支持 readonly）")
	fs.BoolVar(&forceUploadFlag, "force-upload", false, "突破默认单文件/归档大小限制强制上传至目标实例")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 格式输出结果")

	valueFlags := map[string]bool{
		shareFlagSrv:    true,
		shareFlagTok:    true,
		shareFlagCfg:    true,
		flagNameFrom:    true,
		flagNameTo:      true,
		flagNameToToken: true,
		flagNameFolder:  true,
		flagNameProject: true,
		flagNameShare:   true,
	}
	if err := fs.Parse(reorderFlagArgs(args, valueFlags)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if strings.TrimSpace(toFlag) == "" {
		return errors.New("artifact copy 必须指定 --to <profile|url>（如 `askify artifact copy art-xxx --to work`）")
	}
	if fs.NArg() == 0 {
		return errors.New("artifact copy 需要至少一个产物 ID（用法: askify artifact copy <artifact-id...> --to <profile|url>）")
	}
	shareMode, err := normalizeCopyShareMode(shareFlag)
	if err != nil {
		return err
	}

	var srcClient *apiClient
	if strings.TrimSpace(fromFlag) != "" {
		srcClient, _, err = resolveProfileSpecClient(fromFlag, "", configFlag)
		if err != nil {
			return fmt.Errorf("resolve --from profile: %w", err)
		}
	} else {
		srcClient = newAPIClient(serverFlag, tokenFlag, configFlag)
	}

	dstClient, targetLabel, err := resolveProfileSpecClient(toFlag, toTokenFlag, configFlag)
	if err != nil {
		return fmt.Errorf("resolve --to target: %w", err)
	}

	opts := artifactCopyOptions{
		targetLabel: targetLabel,
		folder:      strings.TrimSpace(folderFlag),
		project:     strings.TrimSpace(projectFlag),
		shareMode:   shareMode,
		forceUpload: forceUploadFlag,
	}

	ctx := context.Background()
	copied := make([]artifactCopyResultItem, 0, fs.NArg())
	for _, rawID := range fs.Args() {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		item, copyErr := copySingleArtifact(ctx, srcClient, dstClient, id, opts)
		if copyErr != nil {
			return copyErr
		}
		copied = append(copied, *item)
	}

	return renderArtifactCopyOutput(ioSet.out, targetLabel, copied, jsonFlag)
}

type artifactCopyOptions struct {
	targetLabel string
	folder      string
	project     string
	shareMode   core.ShareMode
	forceUpload bool
}

func copySingleArtifact(ctx context.Context, src, dst *apiClient, sourceID string, opts artifactCopyOptions) (*artifactCopyResultItem, error) {
	entry, err := src.getArtifact(ctx, sourceID)
	if err != nil {
		return nil, fmt.Errorf("fetch source artifact %s: %w", sourceID, err)
	}

	req := core.CreateArtifactRequest{
		Title:       entry.Title,
		Description: entry.Description,
		Kind:        entry.Kind,
		Filename:    entry.Filename,
		Mime:        entry.Mime,
		Size:        entry.Size,
		Project:     entry.Project,
		FolderPath:  entry.FolderPath,
		Tags:        append([]string(nil), entry.Tags...),
		Pinned:      entry.Pinned,
		Final:       entry.Final,
	}
	if opts.folder != "" {
		req.FolderPath = opts.folder
	}
	if opts.project != "" {
		req.Project = opts.project
	}

	var uploadedBlobID string
	switch entry.RefType {
	case core.RefURL:
		req.RefType = core.RefURL
		req.Ref = entry.Ref
	case core.RefInline:
		req.RefType = core.RefInline
		req.Content = entry.Content
	case core.RefBlob, core.RefPath:
		meta, transferErr := transferArtifactBinary(ctx, src, dst, entry, opts.forceUpload)
		if transferErr != nil {
			return nil, transferErr
		}
		uploadedBlobID = meta.ID
		req.RefType = core.RefBlob
		req.Ref = meta.ID
		if strings.TrimSpace(req.Filename) == "" {
			req.Filename = meta.Filename
		}
		if strings.TrimSpace(req.Mime) == "" {
			req.Mime = meta.ContentType
		}
		if meta.Size > 0 {
			req.Size = meta.Size
		}
	default:
		return nil, fmt.Errorf("unsupported artifact ref_type %q for %s", entry.RefType, sourceID)
	}

	created, err := dst.createArtifact(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("create artifact on target %s: %w", opts.targetLabel, err)
	}

	res := &artifactCopyResultItem{
		SourceID:     sourceID,
		TargetID:     created.ID,
		Target:       opts.targetLabel,
		TargetServer: dst.baseURL,
		Title:        created.Title,
		RefType:      string(created.RefType),
		BlobID:       uploadedBlobID,
		PreviewURL:   created.PreviewURL,
		WorkbenchURL: created.WorkbenchURL,
	}

	if opts.shareMode != "" {
		shareResp, shareErr := dst.createShareLink(ctx, core.CreateShareLinkRequest{
			TargetKind: core.ShareTargetArtifact,
			TargetID:   created.ID,
			Mode:       opts.shareMode,
			Title:      created.Title,
		})
		if shareErr != nil {
			return nil, fmt.Errorf("create readonly share link on target %s: %w", opts.targetLabel, shareErr)
		}
		res.ShareURL = shareResp.ShareURL
		res.DirectURL = shareResp.DirectURL
	}
	return res, nil
}

func transferArtifactBinary(ctx context.Context, src, dst *apiClient, entry *core.ArtifactEntry, forceUpload bool) (*blob.Meta, error) {
	dl, err := src.openArtifactDownload(ctx, entry.ID, blob.ArchiveFormatTarGz)
	if err != nil {
		return nil, fmt.Errorf("download source artifact %s: %w", entry.ID, err)
	}
	defer func() { _ = dl.Body.Close() }()

	if dl.IsArchive {
		archiveName := strings.TrimSpace(entry.Filename)
		if archiveName == "" {
			archiveName = stripArchiveSuffix(dl.Filename)
		}
		if archiveName == "" {
			archiveName = entry.ID
		}
		return dst.uploadRawBlob(ctx, blob.KindArchive, archiveName, "application/gzip", dl.Body, forceUpload)
	}

	data, err := io.ReadAll(io.LimitReader(dl.Body, maxDownloadBytesCLI+1))
	if err != nil {
		return nil, fmt.Errorf("read downloaded artifact %s: %w", entry.ID, err)
	}
	if int64(len(data)) > maxDownloadBytesCLI {
		return nil, fmt.Errorf("artifact %s exceeds transfer safety limit (%d MB)", entry.ID, maxDownloadBytesCLI/(1024*1024))
	}
	filename := strings.TrimSpace(entry.Filename)
	if filename == "" {
		filename = dl.Filename
	}
	ct := strings.TrimSpace(entry.Mime)
	if ct == "" {
		ct = dl.ContentType
	}
	return dst.uploadSingleFileBytes(ctx, filename, ct, data, forceUpload)
}

func renderArtifactCopyOutput(w io.Writer, targetLabel string, copied []artifactCopyResultItem, asJSON bool) error {
	if asJSON {
		if len(copied) == 1 {
			return writePrettyJSON(w, copied[0])
		}
		return writePrettyJSON(w, map[string]any{
			"target": targetLabel,
			"count":  len(copied),
			"items":  copied,
		})
	}
	for _, it := range copied {
		fmt.Fprintf(w, "已复制产物 %s -> %s (%s) [%s]\n", it.SourceID, it.TargetID, it.Target, it.TargetServer)
		if it.ShareURL != "" {
			fmt.Fprintf(w, "  只读分享: %s\n", it.ShareURL)
		}
	}
	return nil
}
