//go:build windows

package main

import (
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/application"
)

var (
	iconKernel32DLL       = syscall.NewLazyDLL("kernel32.dll")
	procGetModuleHandleW  = iconKernel32DLL.NewProc("GetModuleHandleW")
	iconUser32DLL         = syscall.NewLazyDLL("user32.dll")
	procLoadImageW        = iconUser32DLL.NewProc("LoadImageW")
	procSendMessageW      = iconUser32DLL.NewProc("SendMessageW")
	procGetSystemMetricsI = iconUser32DLL.NewProc("GetSystemMetrics")
)

const (
	winImageIcon      = 1
	winLRDefaultColor = 0x00000000
	winWMSetIcon      = 0x0080
	winIconSmall      = 0
	winIconBig        = 1
	winSMCXIcon       = 11
	winSMCYIcon       = 12
	winSMCXSmIcon     = 49
	winSMCYSmIcon     = 50
	winAppIconResID   = 3
)

// applyNativeWindowIcon 为 Windows 主窗显式设置大/小窗口图标（WM_SETICON ICON_BIG & ICON_SMALL），
// 直接从内嵌 PE 资源表 RT_GROUP_ICON(3) 加载多尺寸图标，避免高 DPI 任务栏/标题栏出现空白占位图标。
func applyNativeWindowIcon(win *application.WebviewWindow) {
	if win == nil {
		return
	}
	hwnd := uintptr(win.NativeWindow())
	if hwnd == 0 {
		return
	}
	hInst, _, _ := procGetModuleHandleW.Call(0)
	if hInst == 0 {
		return
	}
	cxBig, _, _ := procGetSystemMetricsI.Call(winSMCXIcon)
	cyBig, _, _ := procGetSystemMetricsI.Call(winSMCYIcon)
	if hBig, _, _ := procLoadImageW.Call(hInst, winAppIconResID, winImageIcon, cxBig, cyBig, winLRDefaultColor); hBig != 0 {
		_, _, _ = procSendMessageW.Call(hwnd, winWMSetIcon, winIconBig, hBig)
	}
	cxSmall, _, _ := procGetSystemMetricsI.Call(winSMCXSmIcon)
	cySmall, _, _ := procGetSystemMetricsI.Call(winSMCYSmIcon)
	if hSmall, _, _ := procLoadImageW.Call(hInst, winAppIconResID, winImageIcon, cxSmall, cySmall, winLRDefaultColor); hSmall != 0 {
		_, _, _ = procSendMessageW.Call(hwnd, winWMSetIcon, winIconSmall, hSmall)
	}
}
