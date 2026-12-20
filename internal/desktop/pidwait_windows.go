//go:build windows

package desktop

import (
	"syscall"
	"time"
)

const windowsSynchronize = 0x00100000

// WaitForPIDExit 等待上一代桌面进程退出后再初始化 SingleInstance，避免自更新重启被误判为双开。
func WaitForPIDExit(pid int, timeout time.Duration) {
	if pid <= 0 {
		return
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	h, err := syscall.OpenProcess(windowsSynchronize, false, uint32(pid))
	if err != nil || h == 0 {
		// 进程可能已先一步退出；稍微等待 Windows 释放 SingleInstance 互斥量
		time.Sleep(200 * time.Millisecond)
		return
	}
	defer syscall.CloseHandle(h)
	_, _ = syscall.WaitForSingleObject(h, uint32(timeout.Milliseconds()))
	time.Sleep(200 * time.Millisecond)
}
