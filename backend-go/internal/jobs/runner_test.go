package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestRunsJobsAndDrainsOnShutdown(t *testing.T) {
	r := NewRunner(2, 10, time.Second, discard)
	var n atomic.Int32
	for i := 0; i < 5; i++ {
		ok := r.Submit("j", func(ctx context.Context) error {
			time.Sleep(10 * time.Millisecond)
			n.Add(1)
			return nil
		})
		if !ok {
			t.Fatal("submit rejected")
		}
	}
	if err := r.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 5 {
		t.Errorf("ran %d jobs, want 5", n.Load())
	}
	if r.Submit("late", func(context.Context) error { return nil }) {
		t.Error("submit after shutdown accepted")
	}
}

func TestQueueFull(t *testing.T) {
	block := make(chan struct{})
	r := NewRunner(1, 1, time.Second, discard)
	r.Submit("a", func(context.Context) error { <-block; return nil }) // taken by the worker
	time.Sleep(20 * time.Millisecond)
	r.Submit("b", func(context.Context) error { return nil }) // fills the queue
	if r.Submit("c", func(context.Context) error { return nil }) {
		t.Error("submit to full queue accepted")
	}
	close(block)
	r.Shutdown(context.Background())
}

func TestJobTimeoutAndPanicDoNotKillWorker(t *testing.T) {
	r := NewRunner(1, 10, 20*time.Millisecond, discard)
	var sawDeadline atomic.Bool
	r.Submit("slow", func(ctx context.Context) error {
		<-ctx.Done()
		sawDeadline.Store(errors.Is(ctx.Err(), context.DeadlineExceeded))
		return ctx.Err()
	})
	r.Submit("panic", func(context.Context) error { panic("boom") })
	var after atomic.Bool
	r.Submit("after", func(context.Context) error { after.Store(true); return nil })
	r.Shutdown(context.Background())
	if !sawDeadline.Load() || !after.Load() {
		t.Errorf("deadline=%v after=%v", sawDeadline.Load(), after.Load())
	}
}
