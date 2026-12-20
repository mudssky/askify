//go:build !windows

package desktop

import (
	"errors"
	"syscall"
	"time"
)

// WaitForPIDExit 等待上一代桌面进程退出后再初始化 SingleInstance，避免自更新重启被误判为双开。
func WaitForPIDExit(pid int, timeout time.Duration) {
	if pid <= 0 {
		return
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			break
		}
		time.Sleep(60 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond)
}
