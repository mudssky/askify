//go:build !windows

package main

import "github.com/mudssky/askify/internal/desktop"

// macOS 与 Linux 不做跨应用系统通知接管（见任务决策：macOS 无官方拦截 API，跨应用通知统一走 Webhook/MCP）。
func newPlatformWinNotifyProvider() desktop.WindowsNotifyProvider {
	return nil
}
