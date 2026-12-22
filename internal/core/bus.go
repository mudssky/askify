package core

import "sync"

type eventSubscriber struct {
	userID string
	ch     chan Event
}

// EventBus 提供线程安全的内存发布/订阅总线，用于 SSE 实时推送。
// 支持按 user_id 定向投递与禁用成员即时断流（单人模式下 userID 为空，等价全局广播）。
type EventBus struct {
	mu   sync.RWMutex
	next int
	subs map[int]*eventSubscriber
}

// NewEventBus 创建一个新的事件总线实例。
func NewEventBus() *EventBus {
	return &EventBus{
		subs: make(map[int]*eventSubscriber),
	}
}

// Subscribe 注册一个不限用户的订阅者（单人模式与测试兼容）。
func (b *EventBus) Subscribe(buffer int) (<-chan Event, func()) {
	return b.SubscribeForUser("", buffer)
}

// SubscribeForUser 注册一个归属指定 userID 的 SSE 订阅者。
// 当事件带有非空 OwnerUserID 时，仅投递给匹配的 userID 订阅者（或 userID 为空的单人模式订阅者）。
func (b *EventBus) SubscribeForUser(userID string, buffer int) (<-chan Event, func()) {
	if buffer <= 0 {
		buffer = 32
	}
	ch := make(chan Event, buffer)

	b.mu.Lock()
	id := b.next
	b.next++
	b.subs[id] = &eventSubscriber{userID: userID, ch: ch}
	b.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			b.mu.Lock()
			if sub, ok := b.subs[id]; ok {
				delete(b.subs, id)
				close(sub.ch)
			}
			b.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

// DisconnectUser 立即断开并关闭指定 userID 的全部活跃 SSE 订阅（用于禁用成员或强制下线）。
func (b *EventBus) DisconnectUser(userID string) {
	if userID == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, sub := range b.subs {
		if sub.userID == userID {
			delete(b.subs, id)
			close(sub.ch)
		}
	}
}

func resolveEventOwnerID(ev Event) string {
	if ev.OwnerUserID != "" {
		return ev.OwnerUserID
	}
	switch {
	case ev.Item != nil && ev.Item.OwnerUserID != "":
		return ev.Item.OwnerUserID
	case ev.Notice != nil && ev.Notice.OwnerUserID != "":
		return ev.Notice.OwnerUserID
	case ev.Artifact != nil && ev.Artifact.OwnerUserID != "":
		return ev.Artifact.OwnerUserID
	case ev.Preferences != nil && ev.Preferences.UserID != "" && ev.Preferences.UserID != DefaultUserID:
		return ev.Preferences.UserID
	default:
		return ""
	}
}

// Publish 向匹配的当前订阅者非阻塞广播事件。
// 若某个慢消费者缓冲区已满，直接跳过该条推送而不阻塞核心状态机写盘。
func (b *EventBus) Publish(ev Event) {
	ownerID := resolveEventOwnerID(ev)
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, sub := range b.subs {
		if ownerID != "" && sub.userID != "" && sub.userID != ownerID {
			continue
		}
		select {
		case sub.ch <- ev:
		default:
		}
	}
}
