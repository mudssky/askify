//go:build windows

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// closeWebviewWindowAndRelease 在 Windows UI 主线程上先显式释放 WebView2 COM 控制器与环境引用，
// 再关闭原生 HWND 窗口，确保全部窗口释放后 msedgewebview2.exe 进程组能够彻底退出。
func closeWebviewWindowAndRelease(win *application.WebviewWindow) {
	if win == nil {
		return
	}
	invokeWebViewChromiumClose(win)
	win.Close()
}
