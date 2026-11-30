// Package jobs runs background work on a fixed worker pool (replaces Workers' waitUntil).
package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

type job struct {
	name string
	fn   func(context.Context) error
}

type Runner struct {
	mu      sync.Mutex
	closed  bool
	queue   chan job
	wg      sync.WaitGroup
	timeout time.Duration
	log     *slog.Logger
}

func NewRunner(workers, queueSize int, timeout time.Duration, log *slog.Logger) *Runner {
	r := &Runner{queue: make(chan job, queueSize), timeout: timeout, log: log}
	for i := 0; i < workers; i++ {
		r.wg.Add(1)
		go r.work()
	}
	return r
}

func (r *Runner) work() {
	defer r.wg.Done()
	for j := range r.queue {
		r.run(j)
	}
}

func (r *Runner) run(j job) {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("job panicked", "job", j.name, "panic", p)
		}
	}()
	start := time.Now()
	if err := j.fn(ctx); err != nil {
		r.log.Error("job failed", "job", j.name, "err", err)
		return
	}
	r.log.Info("job done", "job", j.name, "duration_ms", time.Since(start).Milliseconds())
}

// Submit enqueues fn without blocking. It returns false if the queue is full or the runner is shut down.
func (r *Runner) Submit(name string, fn func(context.Context) error) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	select {
	case r.queue <- job{name: name, fn: fn}:
		return true
	default:
		r.log.Warn("job queue full, dropping", "job", name)
		return false
	}
}

// Shutdown stops intake and waits for queued and running jobs until ctx ends.
func (r *Runner) Shutdown(ctx context.Context) error {
	r.mu.Lock()
	if !r.closed {
		r.closed = true
		close(r.queue)
	}
	r.mu.Unlock()
	done := make(chan struct{})
	go func() { r.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
