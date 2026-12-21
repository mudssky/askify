package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/mudssky/agent-bench/internal/blob"
	"github.com/mudssky/agent-bench/internal/core"
)

// runStorage 提供 `abench storage check` 等存储运维子命令，用于快速验证本地目录或 RustFS/S3 预签名直传通路。
func runStorage(args []string, ioSet cliIO) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(ioSet.out, `用法:
  abench storage check [--config PATH] [--data-dir PATH] [--json]
    验证当前生效的存储驱动（local 或 s3/RustFS）：
    - S3 开启直传时：完整演练 Presign PUT -> HTTP 直传对象存储 -> Complete 登记 -> 读回比对；
    - Local 或非直传时：验证 PutFile -> Open 读回比对。`)
		return nil
	}

	sub := args[0]
	rest := args[1:]
	switch sub {
	case "check":
		return runStorageCheck(rest, ioSet)
	default:
		return fmt.Errorf("unknown storage subcommand %q (want check)", sub)
	}
}

func runStorageCheck(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("storage check", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		configFlag  string
		dataDirFlag string
		jsonFlag    bool
	)
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&dataDirFlag, "data-dir", "", "数据目录（local 驱动使用）")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出探测结果")

	if err := fs.Parse(args); err != nil {
		return err
	}

	cfgPath := resolveConfigPath(configFlag)
	wd, _ := os.Getwd()
	projCfg := ""
	if wd != "" {
		projCfg = core.FindProjectConfigPath(wd)
	}
	cfg, err := core.LoadLayeredConfig(cfgPath, projCfg, os.Getenv)
	if err != nil {
		return err
	}

	dataDir := dataDirFlag
	if dataDir == "" {
		dataDir = core.DefaultDataDir()
	}

	store, err := initBlobStore(dataDir, cfg.Storage)
	if err != nil {
		return fmt.Errorf("init blob store: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	start := time.Now()
	probePayload := []byte(fmt.Sprintf("agent-bench-storage-probe:%d", start.UnixNano()))
	probeMode := "server-put"
	var probeMeta *blob.Meta

	if du, ok := store.(blob.DirectUploader); ok && du.DirectUploadEnabled() {
		probeMode = "s3-direct-presigned-put"
		sum := sha256.Sum256(probePayload)
		blobID, idErr := blob.FileBlobIDFromSHA256(hex.EncodeToString(sum[:]))
		if idErr != nil {
			return idErr
		}
		presign, pErr := du.PresignPutFile(blobID, "text/plain; charset=utf-8", 120)
		if pErr != nil {
			return fmt.Errorf("presign probe failed: %w", pErr)
		}
		req, reqErr := http.NewRequestWithContext(ctx, presign.Method, presign.UploadURL, bytes.NewReader(probePayload))
		if reqErr != nil {
			return reqErr
		}
		req.ContentLength = int64(len(probePayload))
		for k, v := range presign.Headers {
			req.Header.Set(k, v)
		}
		resp, doErr := (&http.Client{Timeout: 15 * time.Second}).Do(req)
		if doErr != nil {
			return fmt.Errorf("direct PUT to object storage failed (%s): %w", presign.UploadURL, doErr)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		_ = resp.Body.Close()
		if resp.StatusCode >= 300 {
			return fmt.Errorf("direct PUT returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		probeMeta, err = du.CompleteFileUpload(ctx, &blob.Meta{
			ID:          blobID,
			Kind:        blob.KindFile,
			Filename:    "probe.txt",
			ContentType: "text/plain; charset=utf-8",
			Size:        int64(len(probePayload)),
		})
		if err != nil {
			return fmt.Errorf("complete direct upload failed: %w", err)
		}
	} else {
		probeMeta, err = store.PutFile(ctx, "probe.txt", "text/plain; charset=utf-8", bytes.NewReader(probePayload), cfg.Storage.MaxFileBytes())
		if err != nil {
			return fmt.Errorf("put probe file failed: %w", err)
		}
	}

	rc, contentType, _, err := store.Open(ctx, probeMeta.ID, "")
	if err != nil {
		return fmt.Errorf("read back probe blob %s failed: %w", probeMeta.ID, err)
	}
	got, readErr := io.ReadAll(rc)
	_ = rc.Close()
	if readErr != nil {
		return fmt.Errorf("read probe stream failed: %w", readErr)
	}
	if !bytes.Equal(got, probePayload) {
		return errors.New("probe payload mismatch after readback")
	}

	elapsedMs := time.Since(start).Milliseconds()
	result := map[string]any{
		"ok":          true,
		"driver":      store.Driver(),
		"probe_mode":  probeMode,
		"blob_id":     probeMeta.ID,
		"contentType": contentType,
		"elapsed_ms":  elapsedMs,
	}
	if store.Driver() == "s3" {
		result["endpoint"] = cfg.Storage.S3.Endpoint
		if cfg.Storage.S3.PublicEndpoint != "" {
			result["public_endpoint"] = cfg.Storage.S3.PublicEndpoint
		}
		result["bucket"] = cfg.Storage.S3.Bucket
		result["force_path_style"] = cfg.Storage.S3.EffectiveForcePathStyle()
		result["direct_upload"] = cfg.Storage.S3.EffectiveDirectUpload()
	}

	if jsonFlag {
		return writePrettyJSON(ioSet.out, result)
	}

	fmt.Fprintf(ioSet.out, "storage check OK (%dms)\n", elapsedMs)
	fmt.Fprintf(ioSet.out, "  driver:     %s (%s)\n", store.Driver(), probeMode)
	if store.Driver() == "s3" {
		fmt.Fprintf(ioSet.out, "  endpoint:   %s\n", cfg.Storage.S3.Endpoint)
		if cfg.Storage.S3.PublicEndpoint != "" {
			fmt.Fprintf(ioSet.out, "  public_ep:  %s\n", cfg.Storage.S3.PublicEndpoint)
		}
		fmt.Fprintf(ioSet.out, "  bucket:     %s (path_style=%v, direct=%v)\n",
			cfg.Storage.S3.Bucket, cfg.Storage.S3.EffectiveForcePathStyle(), cfg.Storage.S3.EffectiveDirectUpload())
	}
	fmt.Fprintf(ioSet.out, "  probe_blob: %s\n", probeMeta.ID)
	return nil
}
