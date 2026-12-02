package taskqueue

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestQueueLimitsConcurrencyAndDeduplicatesQueuedAndRunningIDs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started := make(chan int, 3)
	release := make(chan struct{})
	var count, active, maxActive atomic.Int32
	var finished sync.WaitGroup
	finished.Add(3)
	queue, err := New(ctx, 2, 4, func(ctx context.Context, id int) {
		defer finished.Done()
		now := active.Add(1)
		defer active.Add(-1)
		for old := maxActive.Load(); now > old && !maxActive.CompareAndSwap(old, now); old = maxActive.Load() {
		}
		count.Add(1)
		started <- id
		select {
		case <-release:
		case <-ctx.Done():
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	waitStarted := func() {
		t.Helper()
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("worker did not start")
		}
	}
	if !queue.Push(1) {
		t.Fatal("enqueue failed")
	}
	waitStarted()
	if !queue.Push(1) || !queue.Push(2) {
		t.Fatal("enqueue failed")
	}
	waitStarted()
	if !queue.Push(3) || !queue.Push(3) {
		t.Fatal("enqueue failed")
	}
	if count.Load() != 2 {
		t.Fatal("queued work started before a worker was free")
	}
	close(release)
	done := make(chan struct{})
	go func() { finished.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("queued work did not finish")
	}
	if count.Load() != 3 || maxActive.Load() != 2 {
		t.Fatalf("count=%d max=%d", count.Load(), maxActive.Load())
	}
}

func TestQueueCancellationWaitsForRunningHandlerCleanup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	started, cleaned := make(chan struct{}), make(chan struct{})
	queue, err := New(ctx, 1, 1, func(ctx context.Context, id int) { close(started); <-ctx.Done(); close(cleaned) })
	if err != nil {
		t.Fatal(err)
	}
	if !queue.Push(1) {
		t.Fatal("enqueue failed")
	}
	<-started
	cancel()
	queue.Close()
	select {
	case <-cleaned:
	default:
		t.Fatal("Close returned before cleanup")
	}
	if queue.Push(2) {
		t.Fatal("stopped queue accepted a task")
	}
}
