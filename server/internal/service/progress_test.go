package service

import (
	"sync"
	"testing"
	"time"
)

func TestProgressBusConcurrentSubscribeAndTerminalPublish(t *testing.T) {
	for round := 0; round < 50; round++ {
		bus := NewProgressBus()
		bus.Start()
		bus.Publish(OperationProgress{Type: "test", Status: "running", Completed: 1, Total: 2}, false)

		var wg sync.WaitGroup
		for i := 0; i < 16; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ch, unsub := bus.Subscribe()
				defer unsub()
				for range ch {
				}
			}()
		}

		wg.Add(1)
		go func() {
			defer wg.Done()
			bus.Publish(OperationProgress{Type: "test", Status: "running", Completed: 2, Total: 2}, false)
			bus.Publish(OperationProgress{Type: "test", Status: "success", Completed: 2, Total: 2}, true)
			// 重复终结调用应幂等，不重复 close channel
			bus.Publish(OperationProgress{Type: "test", Status: "success", Completed: 2, Total: 2}, true)
		}()

		done := make(chan struct{})
		go func() {
			wg.Wait()
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("round %d: subscribers blocked after terminal publish", round)
		}

		// 终态之后的新订阅者应收到末帧并立即读到 channel 关闭，不能泄漏
		lateCh, unsub := bus.Subscribe()
		defer unsub()
		count := 0
		for range lateCh {
			count++
		}
		if count != 1 {
			t.Fatalf("expected late subscriber to receive 1 cached progress event, got %d", count)
		}
	}
}
