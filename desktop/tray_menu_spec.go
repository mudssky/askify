package main

import (
	"sync/atomic"
	"time"
)

// trayMenuSpec 描述一条平台无关的托盘菜单项，用于 Windows 原生 TrackPopupMenuEx 实时构建，
// 绕开 Wails v3.1.0 托盘 HWND_MESSAGE 导致 SetForegroundWindow / TrackPopupMenuEx 失败的问题。
type trayMenuSpec struct {
	label     string
	separator bool
	disabled  bool
	checked   bool
	onClick   func()
	children  []trayMenuSpec
}

// shouldOpenNativeTrayMenu 防止右键菜单重入，并过滤 Windows NOTIFYICON_VERSION_4
// 单次右键连续触发 WM_RBUTTONUP + WM_CONTEXTMENU 带来的重复弹出抖动。
func shouldOpenNativeTrayMenu(showing *atomic.Bool, lastClosedNs *atomic.Int64, nowNs int64, debounce time.Duration) bool {
	if showing == nil || lastClosedNs == nil {
		return false
	}
	if prev := lastClosedNs.Load(); prev > 0 && nowNs-prev < debounce.Nanoseconds() {
		return false
	}
	return showing.CompareAndSwap(false, true)
}
