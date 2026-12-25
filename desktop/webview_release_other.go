//go:build !windows

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// closeWebviewWindowAndRelease 在非 Windows 平台上直接走 Wails 原生窗口关闭销毁流程。
func closeWebviewWindowAndRelease(win *application.WebviewWindow) {
	if win == nil {
		return
	}
	win.Close()
}
