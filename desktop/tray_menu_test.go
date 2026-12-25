package main

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestShouldOpenNativeTrayMenuDebounceAndReentry(t *testing.T) {
	t.Parallel()

	var showing atomic.Bool
	var lastClosedNs atomic.Int64
	base := time.Unix(1_700_000_000, 0).UnixNano()
	debounce := 180 * time.Millisecond

	// 首次允许弹出并加锁
	if !shouldOpenNativeTrayMenu(&showing, &lastClosedNs, base, debounce) {
		t.Fatalf("expected first open attempt to succeed")
	}
	// 显示中重入必须拦截（如 WM_CONTEXTMENU 紧随 WM_RBUTTONUP 抵达）
	if shouldOpenNativeTrayMenu(&showing, &lastClosedNs, base+int64(5*time.Millisecond), debounce) {
		t.Fatalf("expected concurrent open attempt to be blocked while showing")
	}

	// 关闭后在防抖窗口内必须拦截
	closeAt := base + int64(50*time.Millisecond)
	lastClosedNs.Store(closeAt)
	showing.Store(false)
	if shouldOpenNativeTrayMenu(&showing, &lastClosedNs, closeAt+int64(80*time.Millisecond), debounce) {
		t.Fatalf("expected open attempt within debounce window to be blocked")
	}

	// 超过防抖窗口后恢复允许弹出
	if !shouldOpenNativeTrayMenu(&showing, &lastClosedNs, closeAt+int64(220*time.Millisecond), debounce) {
		t.Fatalf("expected open attempt after debounce window to succeed")
	}
}
