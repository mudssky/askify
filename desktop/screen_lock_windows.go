//go:build windows

package main

import "syscall"

var (
	user32DLL            = syscall.NewLazyDLL("user32.dll")
	procOpenInputDesktop = user32DLL.NewProc("OpenInputDesktop")
	procCloseDesktop     = user32DLL.NewProc("CloseDesktop")
)

// isOSScreenLocked 通过 Windows user32 OpenInputDesktop 检测当前是否处于锁屏/安全桌面（零 CGO）。
func isOSScreenLocked() bool {
	const desktopSwitchDesktop = 0x0100
	hDesk, _, _ := procOpenInputDesktop.Call(0, 0, desktopSwitchDesktop)
	if hDesk == 0 {
		return true
	}
	_, _, _ = procCloseDesktop.Call(hDesk)
	return false
}
