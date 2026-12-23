//go:build windows

package desktop

import (
	"os/exec"
	"syscall"
)

// winCreateNoWindow 对应 Win32 CREATE_NO_WINDOW（0x08000000），
// 防止 Windows 11 默认终端（Windows Terminal）忽略 SW_HIDE 而闪现终端窗口。
const winCreateNoWindow = 0x08000000

func hideCommandWindow(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= winCreateNoWindow
}
