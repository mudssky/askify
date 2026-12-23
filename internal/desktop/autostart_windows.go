//go:build windows

package desktop

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"
)

type windowsAutoStartBackend struct{}

func defaultAutoStartBackend() autoStartBackend {
	return windowsAutoStartBackend{}
}

func (windowsAutoStartBackend) Supported() bool {
	return true
}

func (windowsAutoStartBackend) Status(exePath string) AutoStartStatus {
	k, err := registry.OpenKey(registry.CURRENT_USER, windowsAutoStartRegKey, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return AutoStartStatus{Supported: true, Enabled: false}
		}
		return AutoStartStatus{Supported: true, Error: fmt.Sprintf("读取开机自启动注册表失败: %v", err)}
	}
	defer func() { _ = k.Close() }()

	val, _, err := k.GetStringValue(windowsAutoStartValueName)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return AutoStartStatus{Supported: true, Enabled: false}
		}
		return AutoStartStatus{Supported: true, Error: fmt.Sprintf("读取开机自启动项失败: %v", err)}
	}
	cmd := strings.TrimSpace(val)
	if cmd == "" {
		return AutoStartStatus{Supported: true, Enabled: false}
	}
	regExe := parseWindowsAutoStartExecutable(cmd)
	stale := strings.TrimSpace(exePath) != "" && !sameExecutablePath(regExe, exePath, true)
	return AutoStartStatus{
		Supported: true,
		Enabled:   true,
		Command:   cmd,
		PathStale: stale,
	}
}

func (windowsAutoStartBackend) SetEnabled(exePath string, enabled bool) error {
	if enabled {
		cmd := formatWindowsAutoStartCommand(exePath)
		if cmd == "" {
			return errors.New("无法定位当前桌面端可执行文件路径")
		}
		k, _, err := registry.CreateKey(registry.CURRENT_USER, windowsAutoStartRegKey, registry.SET_VALUE)
		if err != nil {
			return fmt.Errorf("打开开机自启动注册表失败: %w", err)
		}
		defer func() { _ = k.Close() }()
		if err := k.SetStringValue(windowsAutoStartValueName, cmd); err != nil {
			return fmt.Errorf("写入开机自启动项失败: %w", err)
		}
		return nil
	}

	k, err := registry.OpenKey(registry.CURRENT_USER, windowsAutoStartRegKey, registry.SET_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("打开开机自启动注册表失败: %w", err)
	}
	defer func() { _ = k.Close() }()
	if err := k.DeleteValue(windowsAutoStartValueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("移除开机自启动项失败: %w", err)
	}
	return nil
}
