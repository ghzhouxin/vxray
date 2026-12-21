package service

import (
	"context"
	"fmt"
	"sync"
)

// OperationProgress 是长任务向订阅者（SSE）推送的进度事件。
type OperationProgress struct {
	Type      string `json:"type"`
	Status    string `json:"status"`
	Total     int    `json:"total"`
	Completed int    `json:"completed"`
	Success   int    `json:"success"`
	Failed    int    `json:"failed"`
	NodeID    uint   `json:"node_id,omitempty"`
	Latency   int64  `json:"latency,omitempty"`
	Error     string `json:"error,omitempty"`
	Message   string `json:"message,omitempty"`
}

// ProgressBus 是线程安全的进度发布订阅总线。
// 支持多订阅者，缓存最后状态，终端状态关闭 channel。
type ProgressBus struct {
	mu          sync.Mutex
	subscribers map[chan OperationProgress]struct{}
	last        *OperationProgress
	running     bool
	closed      bool
}

func NewProgressBus() *ProgressBus {
	return &ProgressBus{subscribers: make(map[chan OperationProgress]struct{})}
}

// Subscribe 注册订阅者，返回 channel 和取消订阅函数。
//
// 锁内完成首帧写入与终态判定，避免两类并发事故：
//  1. 解锁后再向 ch 写入，期间 Publish(terminal=true) 抢先 close(ch) 触发 panic；
//  2. 任务已终结后才订阅，ch 被加入 subscribers 后永远等不到 close，SSE 协程泄漏。
func (b *ProgressBus) Subscribe() (<-chan OperationProgress, func()) {
	ch := make(chan OperationProgress, 100)
	b.mu.Lock()
	if b.last != nil {
		ch <- *b.last
	}
	if b.closed {
		close(ch)
		b.mu.Unlock()
		return ch, func() {}
	}
	b.subscribers[ch] = struct{}{}
	b.mu.Unlock()

	return ch, func() {
		b.mu.Lock()
		delete(b.subscribers, ch)
		b.mu.Unlock()
	}
}

// Publish 向所有订阅者推送进度。terminal=true 时关闭所有 channel 并清空订阅者（幂等）。
// 所有订阅 channel 均带缓冲且采用非阻塞 select 发送，在锁内完成推送与关闭不会阻塞，
// 同时彻底消除 Subscribe/Publish 之间的 close 竞态。
func (b *ProgressBus) Publish(p OperationProgress, terminal bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}

	copied := p
	b.last = &copied
	if terminal {
		b.running = false
		b.closed = true
	}

	for ch := range b.subscribers {
		select {
		case ch <- p:
		default:
		}
		if terminal {
			close(ch)
		}
	}
	if terminal {
		clear(b.subscribers)
	}
}

// Start 标记任务开始运行。
func (b *ProgressBus) Start() {
	b.mu.Lock()
	b.running = true
	b.closed = false
	b.mu.Unlock()
}

// IsRunning 返回任务是否正在运行。
func (b *ProgressBus) IsRunning() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.running
}

// Last 返回最后推送的进度副本。
func (b *ProgressBus) Last() *OperationProgress {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.last == nil {
		return nil
	}
	copied := *b.last
	return &copied
}

// TaskSlot 统一管理单实例可取消后台任务（节点测速 / 自动优选），
// 级联父 context 保证服务关闭时所有进行中任务自动退出。
type TaskSlot struct {
	mu     sync.Mutex
	bus    *ProgressBus
	cancel context.CancelFunc
}

// TryStart 尝试占用任务槽；若已有任务运行中返回 ok=false。
func (s *TaskSlot) TryStart(parent context.Context, initial *OperationProgress) (context.Context, context.CancelFunc, *ProgressBus, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bus != nil && s.bus.IsRunning() {
		return nil, nil, nil, false
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	bus := NewProgressBus()
	bus.Start()
	if initial != nil {
		bus.Publish(*initial, false)
	}
	s.bus = bus
	s.cancel = cancel
	return ctx, cancel, bus, true
}

// Run 尝试占用任务槽并在后台协程执行 fn，统一接管结束清理与 panic 恢复。
func (s *TaskSlot) Run(
	parent context.Context,
	progressType, panicTitle string,
	logger *TaggedLogger,
	initial *OperationProgress,
	fn func(ctx context.Context, bus *ProgressBus),
) (*ProgressBus, bool) {
	ctx, cancel, bus, ok := s.TryStart(parent, initial)
	if !ok {
		return nil, false
	}
	go func() {
		defer func() {
			s.Finish(bus, cancel)
			if r := recover(); r != nil {
				msg := fmt.Sprintf("%s: %v", panicTitle, r)
				if logger != nil {
					logger.Error(panicTitle, map[string]any{"error": msg})
				}
				bus.Publish(OperationProgress{
					Type:    progressType,
					Status:  "failed",
					Error:   msg,
					Message: panicTitle,
				}, true)
			}
		}()
		fn(ctx, bus)
	}()
	return bus, true
}

func (s *TaskSlot) Finish(bus *ProgressBus, cancel context.CancelFunc) {
	cancel()
	s.mu.Lock()
	if s.bus == bus {
		s.cancel = nil
	}
	s.mu.Unlock()
}

func (s *TaskSlot) Cancel() bool {
	s.mu.Lock()
	cancel := s.cancel
	running := s.bus != nil && s.bus.IsRunning()
	s.mu.Unlock()
	if running && cancel != nil {
		cancel()
		return true
	}
	return false
}

func (s *TaskSlot) ActiveProgress() *OperationProgress {
	s.mu.Lock()
	bus := s.bus
	s.mu.Unlock()
	if bus == nil || !bus.IsRunning() {
		return nil
	}
	return bus.Last()
}
