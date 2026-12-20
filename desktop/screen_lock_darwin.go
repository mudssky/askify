//go:build darwin

package main

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var (
	darwinLockCacheMu   sync.Mutex
	darwinLockCachedAt  time.Time
	darwinLockCachedVal bool
)

// isOSScreenLocked 通过 macOS 自带 ioreg 查询 CGSSessionScreenIsLocked 标志（带 2s 缓存、零 CGO）。
func isOSScreenLocked() bool {
	darwinLockCacheMu.Lock()
	if time.Since(darwinLockCachedAt) < 2*time.Second {
		v := darwinLockCachedVal
		darwinLockCacheMu.Unlock()
		return v
	}
	darwinLockCacheMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-n", "Root", "-d1").Output()
	locked := err == nil && strings.Contains(string(out), `"CGSSessionScreenIsLocked" = Yes`)

	darwinLockCacheMu.Lock()
	darwinLockCachedAt = time.Now()
	darwinLockCachedVal = locked
	darwinLockCacheMu.Unlock()
	return locked
}
