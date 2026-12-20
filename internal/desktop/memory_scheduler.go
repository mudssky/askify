package desktop

import (
	"sync"
	"time"
)

// WindowLifecycleState 描述桌面壳内某个 WebView 窗口当前的内存存活状态。
type WindowLifecycleState string

const (
	WindowStateActive   WindowLifecycleState = "active"
	WindowStateHidden   WindowLifecycleState = "hidden"
	WindowStateReleased WindowLifecycleState = "released"
)

// IdleReleaseScheduler 管理窗口隐藏后的闲置延迟释放计时器（纯 Go 零 GUI 依赖，便于 -race 完整单测）。
// 每次 Schedule/Cancel 均递增世代号 gen，彻底杜绝旧定时器回调在窗口重新唤起后误触发释放。
type IdleReleaseScheduler struct {
	mu      sync.Mutex
	gen     uint64
	timer   *time.Timer
	stopped bool
}

// NewIdleReleaseScheduler 创建一个闲置释放调度器。
func NewIdleReleaseScheduler() *IdleReleaseScheduler {
	return &IdleReleaseScheduler{}
}

// Schedule 安排在 delay 后执行 fn；若已有待执行的计时器会先取消再重置。
// 当 delay <= 0 时会以最小异步延迟调度，避免在窗口关闭回调内部重入销毁。
func (s *IdleReleaseScheduler) Schedule(delay time.Duration, fn func()) {
	if s == nil || fn == nil {
		return
	}
	if delay < 0 {
		delay = 0
	}
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.gen++
	expectedGen := s.gen
	s.timer = time.AfterFunc(delay, func() {
		s.mu.Lock()
		if s.stopped || s.gen != expectedGen {
			s.mu.Unlock()
			return
		}
		s.timer = nil
		s.mu.Unlock()
		fn()
	})
	s.mu.Unlock()
}

// Cancel 取消当前待执行的闲置释放任务（例如用户重新点击托盘打开窗口）。
func (s *IdleReleaseScheduler) Cancel() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.gen++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.mu.Unlock()
}

// Stop 永久停止调度器并阻止后续排程（用于进程退出）。
func (s *IdleReleaseScheduler) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.stopped = true
	s.gen++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.mu.Unlock()
}

// HasPending 返回当前是否存在尚未触发的闲置释放任务。
func (s *IdleReleaseScheduler) HasPending() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.timer != nil && !s.stopped
}
