//go:build darwin

package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type darwinAutoStartBackend struct{}

func defaultAutoStartBackend() autoStartBackend {
	return darwinAutoStartBackend{}
}

func (darwinAutoStartBackend) Supported() bool {
	return true
}

func macOSLaunchAgentPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", fmt.Errorf("无法定位当前用户主目录: %w", err)
	}
	return filepath.Join(home, "Library", "LaunchAgents", macOSLaunchAgentFilename), nil
}

func (darwinAutoStartBackend) Status(exePath string) AutoStartStatus {
	plistPath, err := macOSLaunchAgentPath()
	if err != nil {
		return AutoStartStatus{Supported: true, Error: err.Error()}
	}
	raw, err := os.ReadFile(plistPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return AutoStartStatus{Supported: true, Enabled: false}
		}
		return AutoStartStatus{Supported: true, Error: fmt.Sprintf("读取 LaunchAgent 配置失败: %v", err)}
	}
	prog := parseMacOSLaunchAgentProgram(string(raw))
	stale := strings.TrimSpace(exePath) != "" && (prog == "" || !sameExecutablePath(prog, exePath, false))
	return AutoStartStatus{
		Supported: true,
		Enabled:   true,
		Command:   prog,
		PathStale: stale,
	}
}

func (darwinAutoStartBackend) SetEnabled(exePath string, enabled bool) error {
	plistPath, err := macOSLaunchAgentPath()
	if err != nil {
		return err
	}
	if !enabled {
		if err := os.Remove(plistPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("删除 LaunchAgent 配置失败: %w", err)
		}
		return nil
	}
	cleanExe := strings.TrimSpace(exePath)
	if cleanExe == "" {
		return errors.New("无法定位当前桌面端可执行文件路径")
	}
	dir := filepath.Dir(plistPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建 LaunchAgents 目录失败: %w", err)
	}
	content := renderMacOSLaunchAgentPlist(cleanExe)
	tmpPath := plistPath + ".tmp"
	if err := os.WriteFile(tmpPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("写入 LaunchAgent 临时文件失败: %w", err)
	}
	if err := os.Rename(tmpPath, plistPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("更新 LaunchAgent 配置失败: %w", err)
	}
	return nil
}
