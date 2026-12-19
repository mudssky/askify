package core

import "sync"

// EventBus 提供线程安全的内存发布/订阅总线，用于 SSE 实时推送。
type EventBus struct {
	mu   sync.RWMutex
	next int
	subs map[int]chan Event
}

// NewEventBus 创建一个新的事件总线实例。
func NewEventBus() *EventBus {
	return &EventBus{
		subs: make(map[int]chan Event),
	}
}

// Subscribe 注册一个新的订阅者并返回只读事件通道与取消订阅函数。
// 取消订阅函数可安全重复调用。
func (b *EventBus) Subscribe(buffer int) (<-chan Event, func()) {
	if buffer <= 0 {
		buffer = 32
	}
	ch := make(chan Event, buffer)

	b.mu.Lock()
	id := b.next
	b.next++
	b.subs[id] = ch
	b.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			b.mu.Lock()
			if c, ok := b.subs[id]; ok {
				delete(b.subs, id)
				close(c)
			}
			b.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

// Publish 向所有当前订阅者非阻塞广播事件。
// 若某个慢消费者缓冲区已满，直接跳过该条推送而不阻塞核心状态机写盘。
func (b *EventBus) Publish(ev Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, ch := range b.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}
