package blob

import (
	"path/filepath"

	"github.com/mudssky/agent-bench/internal/core"
)

// NewFromConfig 依据 StorageConfig 初始化 S3 兼容存储或本地目录存储，
// 供 `abench serve` 与 V2 桌面端本机内嵌模式共用，避免初始化逻辑分叉。
func NewFromConfig(dataDir string, cfg core.StorageConfig) (Store, error) {
	if cfg.EffectiveDriver() == "s3" {
		return NewS3Store(S3Options{
			Endpoint:       cfg.S3.Endpoint,
			PublicEndpoint: cfg.S3.PublicEndpoint,
			Region:         cfg.S3.Region,
			Bucket:         cfg.S3.Bucket,
			AccessKey:      cfg.S3.AccessKey,
			SecretKey:      cfg.S3.SecretKey,
			Prefix:         cfg.S3.Prefix,
			ForcePathStyle: cfg.S3.EffectiveForcePathStyle(),
			DirectUpload:   cfg.S3.EffectiveDirectUpload(),
		})
	}
	return NewLocalStore(filepath.Join(dataDir, "blobs"))
}
