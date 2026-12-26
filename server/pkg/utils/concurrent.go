package utils

import (
	"context"
	"sync"
)

// ForEachConcurrent 以不超过 limit 的并发度对 items 执行 fn，ctx 取消时停止派发并等待已派发任务结束。
func ForEachConcurrent[T any](ctx context.Context, items []T, limit int, fn func(T)) {
	if len(items) == 0 {
		return
	}
	sem := make(chan struct{}, max(1, min(limit, len(items))))
	var wg sync.WaitGroup
loop:
	for _, item := range items {
		if ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
			break loop
		case sem <- struct{}{}:
		}
		wg.Add(1)
		go func(v T) {
			defer func() { <-sem; wg.Done() }()
			fn(v)
		}(item)
	}
	wg.Wait()
}

// ForEachChanConcurrent 从 ch 消费并以不超过 limit 的并发度执行 fn，ctx 取消或 ch 关闭时停止派发并等待已派发任务结束。
func ForEachChanConcurrent[T any](ctx context.Context, ch <-chan T, limit int, fn func(T)) {
	sem := make(chan struct{}, max(1, limit))
	var wg sync.WaitGroup
loop:
	for item := range ch {
		if ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
			break loop
		case sem <- struct{}{}:
		}
		wg.Add(1)
		go func(v T) {
			defer func() { <-sem; wg.Done() }()
			fn(v)
		}(item)
	}
	wg.Wait()
}
