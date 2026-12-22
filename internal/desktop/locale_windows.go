//go:build windows

package desktop

import (
	"syscall"
	"unsafe"
)

var (
	localeKernel32DLL              = syscall.NewLazyDLL("kernel32.dll")
	procGetUserDefaultLocaleName   = localeKernel32DLL.NewProc("GetUserDefaultLocaleName")
	procGetSystemDefaultLocaleName = localeKernel32DLL.NewProc("GetSystemDefaultLocaleName")
)

const localeNameMaxLength = 85

// detectOSLocale 通过零 CGO Win32 kernel32 API 获取当前 Windows 用户显示区域设置（如 zh-CN / en-US）。
func detectOSLocale() string {
	for _, proc := range []*syscall.LazyProc{procGetUserDefaultLocaleName, procGetSystemDefaultLocaleName} {
		if err := proc.Find(); err != nil {
			continue
		}
		buf := make([]uint16, localeNameMaxLength)
		ret, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if ret > 0 {
			if name := syscall.UTF16ToString(buf); name != "" {
				return name
			}
		}
	}
	return ""
}
