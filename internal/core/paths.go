package core

import (
	"os"
	"path/filepath"
	"runtime"
)

const appDirName = "agent-bench"

// DefaultDataDir 返回默认数据目录：
// 1. 优先使用环境变量 ABENCH_DATA_DIR；
// 2. Linux/macOS 遵循 XDG_DATA_HOME（默认 ~/.local/share/agent-bench）；
// 3. Windows 使用 %LOCALAPPDATA%\agent-bench。
func DefaultDataDir() string {
	if env := os.Getenv("ABENCH_DATA_DIR"); env != "" {
		return env
	}
	if runtime.GOOS == "windows" {
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			return filepath.Join(base, appDirName)
		}
	}
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, appDirName)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".", ".agent-bench-data")
	}
	return filepath.Join(home, ".local", "share", appDirName)
}

// DefaultConfigDir 返回默认配置目录：
// 1. 优先使用环境变量 ABENCH_CONFIG_DIR；
// 2. 遵循 os.UserConfigDir()（Linux 默认 ~/.config，Windows 默认 %AppData%）。
func DefaultConfigDir() string {
	if env := os.Getenv("ABENCH_CONFIG_DIR"); env != "" {
		return env
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, appDirName)
	}
	cfgDir, err := os.UserConfigDir()
	if err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, appDirName)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".", ".agent-bench-config")
	}
	return filepath.Join(home, ".config", appDirName)
}

// DefaultCacheDir 返回桌面端与本地大文件缓存默认目录：
// 1. 优先使用环境变量 ABENCH_CACHE_DIR；
// 2. Windows 下落到 %LOCALAPPDATA%\agent-bench\cache，避免与 DefaultDataDir (%LOCALAPPDATA%\agent-bench) 目录冲突；
// 3. macOS 遵循 os.UserCacheDir()（~/Library/Caches/agent-bench），Linux 遵循 XDG_CACHE_HOME（默认 ~/.cache/agent-bench）。
func DefaultCacheDir() string {
	if env := os.Getenv("ABENCH_CACHE_DIR"); env != "" {
		return env
	}
	if runtime.GOOS == "windows" {
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			return filepath.Join(base, appDirName, "cache")
		}
		if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
			return filepath.Join(cacheDir, appDirName, "cache")
		}
	}
	if xdg := os.Getenv("XDG_CACHE_HOME"); xdg != "" {
		return filepath.Join(xdg, appDirName)
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		return filepath.Join(cacheDir, appDirName)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".", ".agent-bench-cache")
	}
	return filepath.Join(home, ".cache", appDirName)
}

