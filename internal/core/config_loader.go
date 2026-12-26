package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	kjson "github.com/knadh/koanf/parsers/json"
	"github.com/knadh/koanf/providers/confmap"
	"github.com/knadh/koanf/providers/rawbytes"
	"github.com/knadh/koanf/v2"
)

// ConfigSource 标识某个配置键的最终生效来源。
type ConfigSource string

const (
	ConfigSourceDefault  ConfigSource = "default"
	ConfigSourceGlobal   ConfigSource = "global"
	ConfigSourceProject  ConfigSource = "project"
	ConfigSourceEnv      ConfigSource = "env"
	ConfigSourceOverride ConfigSource = "override"
)

// ConfigLoadOptions 描述一次分层配置加载的输入来源。
// 优先级固定为：DefaultConfig < GlobalPath < ProjectPath < Getenv(ASKIFY_*) < Overrides。
type ConfigLoadOptions struct {
	GlobalPath  string
	ProjectPath string
	Getenv      func(string) string
	Overrides   map[string]any
}

// ConfigLoadResult 包含解析并归一化后的最终配置以及每个点分键的来源映射。
type ConfigLoadResult struct {
	Config  Config
	Origins map[string]ConfigSource
}

// KeyOrigin 返回指定点分配置键（如 "workspaces"、"desktop.mode"）的最终来源。
func (r ConfigLoadResult) KeyOrigin(key string) ConfigSource {
	if r.Origins == nil {
		return ""
	}
	return r.Origins[key]
}

// LoadConfig 从指定路径读取单层配置文件（不叠加项目配置与环境变量）；文件不存在时返回默认配置且不报错。
func LoadConfig(path string) (Config, error) {
	res, err := LoadConfigWithOptions(ConfigLoadOptions{
		GlobalPath: path,
		Getenv:     func(string) string { return "" },
	})
	return res.Config, err
}

// LoadLayeredConfig 按「默认值 < 全局配置 < 项目级 .askify.json < ASKIFY_* 环境变量」顺序分层合并配置。
func LoadLayeredConfig(globalPath, projectPath string, getenv func(string) string) (Config, error) {
	res, err := LoadConfigWithOptions(ConfigLoadOptions{
		GlobalPath:  globalPath,
		ProjectPath: projectPath,
		Getenv:      getenv,
	})
	return res.Config, err
}

// LoadConfigWithOptions 使用 knadh/koanf/v2 执行无全局状态的分层配置加载、严格解码与来源追踪。
func LoadConfigWithOptions(opts ConfigLoadOptions) (ConfigLoadResult, error) {
	merged := koanf.New(".")
	origins := map[string]ConfigSource{}

	baseK, err := loadDefaultConfigLayer()
	if err != nil {
		return ConfigLoadResult{Config: DefaultConfig()}, err
	}
	if err := mergeKoanfLayer(merged, baseK, ConfigSourceDefault, origins); err != nil {
		return ConfigLoadResult{Config: DefaultConfig()}, err
	}

	var globalFlags, projectFlags, envFlags, overrideFlags configLayerFlags

	if strings.TrimSpace(opts.GlobalPath) != "" {
		layerK, exists, loadErr := loadJSONConfigLayer(opts.GlobalPath)
		if loadErr != nil {
			return ConfigLoadResult{Config: DefaultConfig()}, loadErr
		}
		if exists {
			globalFlags = extractLayerFlags(layerK)
			if err := mergeKoanfLayer(merged, layerK, ConfigSourceGlobal, origins); err != nil {
				return ConfigLoadResult{Config: DefaultConfig()}, err
			}
		}
	}

	if strings.TrimSpace(opts.ProjectPath) != "" {
		layerK, exists, loadErr := loadJSONConfigLayer(opts.ProjectPath)
		if loadErr != nil {
			return ConfigLoadResult{Config: DefaultConfig()}, loadErr
		}
		if exists {
			projectFlags = extractLayerFlags(layerK)
			if err := mergeKoanfLayer(merged, layerK, ConfigSourceProject, origins); err != nil {
				return ConfigLoadResult{Config: DefaultConfig()}, err
			}
		}
	}

	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	envK, err := loadEnvConfigLayer(getenv)
	if err != nil {
		return ConfigLoadResult{Config: DefaultConfig()}, err
	}
	if len(envK.Keys()) > 0 {
		envFlags = extractLayerFlags(envK)
		if err := mergeKoanfLayer(merged, envK, ConfigSourceEnv, origins); err != nil {
			return ConfigLoadResult{Config: DefaultConfig()}, err
		}
	}

	if len(opts.Overrides) > 0 {
		overrideK := koanf.New(".")
		if err := overrideK.Load(confmap.Provider(opts.Overrides, "."), nil); err != nil {
			return ConfigLoadResult{Config: DefaultConfig()}, fmt.Errorf("load config overrides: %w", err)
		}
		overrideFlags = extractLayerFlags(overrideK)
		if err := mergeKoanfLayer(merged, overrideK, ConfigSourceOverride, origins); err != nil {
			return ConfigLoadResult{Config: DefaultConfig()}, err
		}
	}

	var cfg Config
	if err := decodeKoanfConfig(merged, &cfg); err != nil {
		return ConfigLoadResult{Config: DefaultConfig()}, err
	}

	normalizeProfiles(&cfg)
	if err := applyResolvedProfile(&cfg, globalFlags, projectFlags, envFlags, overrideFlags); err != nil {
		return ConfigLoadResult{Config: DefaultConfig()}, err
	}
	// Profile 仅作为项目级/环境变量输入选择键，解析为 ActiveProfile 后清空，避免写回全局配置产生冗余字段。
	cfg.Profile = ""
	normalizeConfig(&cfg)

	return ConfigLoadResult{
		Config:  cfg,
		Origins: origins,
	}, nil
}

// FindProjectConfigPath 从起始目录向上查找可选的项目级 .askify.json（遇 .git 根目录即停）。
func FindProjectConfigPath(startDir string) string {
	dir := filepath.Clean(startDir)
	for {
		cand := filepath.Join(dir, ProjectConfigFile)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func loadDefaultConfigLayer() (*koanf.Koanf, error) {
	raw, err := json.Marshal(DefaultConfig())
	if err != nil {
		return nil, fmt.Errorf("marshal default config: %w", err)
	}
	k := koanf.New(".")
	if err := k.Load(rawbytes.Provider(raw), kjson.Parser()); err != nil {
		return nil, fmt.Errorf("load default config layer: %w", err)
	}
	return k, nil
}

func loadJSONConfigLayer(path string) (*koanf.Koanf, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("read config %s: %w", path, err)
	}
	k := koanf.New(".")
	if err := k.Load(rawbytes.Provider(data), kjson.Parser()); err != nil {
		return nil, false, fmt.Errorf("parse config %s: %w", path, err)
	}
	return k, true, nil
}

func mergeKoanfLayer(dst, layer *koanf.Koanf, source ConfigSource, origins map[string]ConfigSource) error {
	if err := dst.Merge(layer); err != nil {
		return fmt.Errorf("merge config layer (%s): %w", source, err)
	}
	for _, key := range layer.Keys() {
		origins[key] = source
	}
	return nil
}

func extractLayerFlags(layer *koanf.Koanf) configLayerFlags {
	var flags configLayerFlags
	if strings.TrimSpace(layer.String("server")) != "" {
		flags.setServer = true
	}
	if strings.TrimSpace(layer.String("token")) != "" {
		flags.setToken = true
	}
	if v := strings.TrimSpace(layer.String("active_profile")); v != "" {
		flags.setProfile = true
		flags.profileVal = v
	}
	if v := strings.TrimSpace(layer.String("profile")); v != "" {
		flags.setProfile = true
		flags.profileVal = v
	}
	return flags
}

func decodeKoanfConfig(k *koanf.Koanf, out *Config) error {
	err := k.UnmarshalWithConf("", out, koanf.UnmarshalConf{
		Tag: "json",
		DecoderConfig: &mapstructure.DecoderConfig{
			TagName:          "json",
			Result:           out,
			ErrorUnused:      true,
			WeaklyTypedInput: false,
			DecodeHook: mapstructure.ComposeDecodeHookFunc(
				mapstructure.StringToTimeDurationHookFunc(),
				mapstructure.StringToTimeHookFunc(time.RFC3339Nano),
				mapstructure.TextUnmarshallerHookFunc(),
			),
		},
	})
	if err != nil {
		return fmt.Errorf("decode config: %w", err)
	}
	return nil
}

type envBinding struct {
	suffix string
	path   string
	parse  func(raw string) (any, bool)
}

func parseTrimmedString(raw string) (any, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil, false
	}
	return v, true
}

func parseRawNonEmptyString(raw string) (any, bool) {
	if raw == "" {
		return nil, false
	}
	return raw, true
}

func parseEnvBool(raw string) (any, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil, false
	}
	return strings.EqualFold(v, "true") || v == "1" || strings.EqualFold(v, "yes"), true
}

func parsePositiveInt(raw string) (any, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil, false
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return nil, false
	}
	return n, true
}

func parsePortInt(raw string) (any, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil, false
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 65535 {
		return nil, false
	}
	return n, true
}

func parseCSVStrings(raw string) (any, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil, false
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out, true
}

func parseEnvBrowserOpen(raw string) (any, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil, false
	}
	p, ok := ParseBrowserOpenPolicy(v)
	if !ok {
		return nil, false
	}
	return string(p), true
}

func parseEnvWorkspaces(raw string) (any, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil, false
	}
	mounts := ParseWorkspaceSpecs(v)
	if len(mounts) == 0 {
		return nil, false
	}
	return mounts, true
}

func parseEnvDesktopMode(raw string) (any, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil, false
	}
	m := DesktopMode(strings.ToLower(v))
	if !m.IsValid() {
		return nil, false
	}
	return string(m), true
}

// configEnvBindings 是 ASKIFY_* 环境变量到配置树点分路径的唯一真源映射表。
var configEnvBindings = []envBinding{
	// 顶层连接与通用项
	{suffix: "LISTEN", path: "listen", parse: parseTrimmedString},
	{suffix: "SERVER", path: "server", parse: parseTrimmedString},
	{suffix: "TOKEN", path: "token", parse: parseTrimmedString},
	{suffix: "PROFILE", path: "profile", parse: parseTrimmedString},
	{suffix: "PUBLIC_URL", path: "public_url", parse: parseTrimmedString},
	{suffix: "SYNC_ON_PUSH", path: "sync_on_push", parse: parseEnvBool},
	{suffix: "BROWSER_OPEN", path: "browser_open", parse: parseEnvBrowserOpen},
	{suffix: "WORKSPACES", path: "workspaces", parse: parseEnvWorkspaces},

	// 数据库
	{suffix: "DB_DRIVER", path: "database.driver", parse: parseTrimmedString},
	{suffix: "DATABASE_URL", path: "database.url", parse: parseTrimmedString},

	// 认证与钉钉 OAuth
	{suffix: "AUTH_MODE", path: "auth.mode", parse: parseTrimmedString},
	{suffix: "AUTH_SESSION_DAYS", path: "auth.session_days", parse: parsePositiveInt},
	{suffix: "ADMIN_USERNAME", path: "auth.bootstrap_admin_username", parse: parseTrimmedString},
	{suffix: "ADMIN_PASSWORD", path: "auth.bootstrap_admin_password", parse: parseRawNonEmptyString},
	{suffix: "DINGTALK_ENABLED", path: "auth.dingtalk.enabled", parse: parseEnvBool},
	{suffix: "DINGTALK_CLIENT_ID", path: "auth.dingtalk.client_id", parse: parseTrimmedString},
	{suffix: "DINGTALK_CLIENT_SECRET", path: "auth.dingtalk.client_secret", parse: parseTrimmedString},
	{suffix: "DINGTALK_REDIRECT_URL", path: "auth.dingtalk.redirect_url", parse: parseTrimmedString},
	{suffix: "DINGTALK_CORP_ID", path: "auth.dingtalk.corp_id", parse: parseTrimmedString},
	{suffix: "DINGTALK_AUTO_CREATE", path: "auth.dingtalk.auto_create", parse: parseEnvBool},
	{suffix: "DINGTALK_ADMIN_UNIONS", path: "auth.dingtalk.admin_unions", parse: parseCSVStrings},

	// 对象存储与上传限额
	{suffix: "STORAGE_DRIVER", path: "storage.driver", parse: parseTrimmedString},
	{suffix: "S3_ENDPOINT", path: "storage.s3.endpoint", parse: parseTrimmedString},
	{suffix: "S3_PUBLIC_ENDPOINT", path: "storage.s3.public_endpoint", parse: parseTrimmedString},
	{suffix: "S3_REGION", path: "storage.s3.region", parse: parseTrimmedString},
	{suffix: "S3_BUCKET", path: "storage.s3.bucket", parse: parseTrimmedString},
	{suffix: "S3_ACCESS_KEY", path: "storage.s3.access_key", parse: parseTrimmedString},
	{suffix: "S3_SECRET_KEY", path: "storage.s3.secret_key", parse: parseTrimmedString},
	{suffix: "S3_PREFIX", path: "storage.s3.prefix", parse: parseTrimmedString},
	{suffix: "S3_FORCE_PATH_STYLE", path: "storage.s3.force_path_style", parse: parseEnvBool},
	{suffix: "S3_DIRECT_UPLOAD", path: "storage.s3.direct_upload", parse: parseEnvBool},
	{suffix: "MAX_FILE_MB", path: "storage.max_file_mb", parse: parsePositiveInt},
	{suffix: "MAX_ARCHIVE_MB", path: "storage.max_archive_mb", parse: parsePositiveInt},

	// 桌面端
	{suffix: "DESKTOP_MODE", path: "desktop.mode", parse: parseEnvDesktopMode},
	{suffix: "CACHE_DIR", path: "desktop.cache_dir", parse: parseTrimmedString},
	{suffix: "CACHE_MAX_MB", path: "desktop.cache_max_mb", parse: parsePositiveInt},
	{suffix: "DESKTOP_LOCAL_LISTEN", path: "desktop.local_listen", parse: parseTrimmedString},
	{suffix: "DESKTOP_GATEWAY_PORT", path: "desktop.gateway_port", parse: parsePortInt},
}

func loadEnvConfigLayer(getenv func(string) string) (*koanf.Koanf, error) {
	k := koanf.New(".")
	values := make(map[string]any)
	for _, b := range configEnvBindings {
		raw := getenv(EnvKey(b.suffix))
		if raw == "" {
			continue
		}
		if parsed, ok := b.parse(raw); ok {
			values[b.path] = parsed
		}
	}
	if len(values) == 0 {
		return k, nil
	}
	if err := k.Load(confmap.Provider(values, "."), nil); err != nil {
		return nil, fmt.Errorf("load env config layer: %w", err)
	}
	return k, nil
}
