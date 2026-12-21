package core

import (
	"os"
	"path/filepath"
	"runtime"
)

// DefaultDataDir 返回默认数据目录：
// 1. 优先使用环境变量 ASKIFY_DATA_DIR；
// 2. Linux/macOS 遵循 XDG_DATA_HOME（默认 ~/.local/share/askify）；
// 3. Windows 使用 %LOCALAPPDATA%\askify。
func DefaultDataDir() string {
	if env := os.Getenv(EnvKey("DATA_DIR")); env != "" {
		return env
	}
	if runtime.GOOS == "windows" {
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			return filepath.Join(base, AppName)
		}
	}
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, AppName)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".", "."+AppName+"-data")
	}
	return filepath.Join(home, ".local", "share", AppName)
}

// DefaultConfigDir 返回默认配置目录：
// 1. 优先使用环境变量 ASKIFY_CONFIG_DIR；
// 2. 遵循 os.UserConfigDir()（Linux 默认 ~/.config，Windows 默认 %AppData%）。
func DefaultConfigDir() string {
	if env := os.Getenv(EnvKey("CONFIG_DIR")); env != "" {
		return env
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, AppName)
	}
	cfgDir, err := os.UserConfigDir()
	if err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, AppName)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".", "."+AppName+"-config")
	}
	return filepath.Join(home, ".config", AppName)
}

// DefaultCacheDir 返回桌面端与本地大文件缓存默认目录：
// 1. 优先使用环境变量 ASKIFY_CACHE_DIR；
// 2. Windows 下落到 %LOCALAPPDATA%\askify\cache，避免与 DefaultDataDir (%LOCALAPPDATA%\askify) 目录冲突；
// 3. macOS 遵循 os.UserCacheDir()（~/Library/Caches/askify），Linux 遵循 XDG_CACHE_HOME（默认 ~/.cache/askify）。
func DefaultCacheDir() string {
	if env := os.Getenv(EnvKey("CACHE_DIR")); env != "" {
		return env
	}
	if runtime.GOOS == "windows" {
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			return filepath.Join(base, AppName, "cache")
		}
		if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
			return filepath.Join(cacheDir, AppName, "cache")
		}
	}
	if xdg := os.Getenv("XDG_CACHE_HOME"); xdg != "" {
		return filepath.Join(xdg, AppName)
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		return filepath.Join(cacheDir, AppName)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".", "."+AppName+"-cache")
	}
	return filepath.Join(home, ".cache", AppName)
}
