package queue

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/platform"
)

func TestRetryTimeoutAndDrain(t *testing.T) {
	p, e := New(1, 1, nil, platform.NewMetrics())
	if e != nil {
		t.Fatal(e)
	}
	var n atomic.Int32
	j := module.JobSpec{Name: "retry", Timeout: 25 * time.Millisecond, Retries: 1, Run: func(ctx context.Context) error {
		if n.Add(1) == 1 {
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}}
	if e = p.Submit(t.Context(), j); e != nil {
		t.Fatal(e)
	}
	if e = p.Shutdown(t.Context()); e != nil || n.Load() != 2 || p.Submit(t.Context(), j) == nil {
		t.Fatal(e, n.Load())
	}
}

func TestBoundedAndCanceled(t *testing.T) {
	p, e := New(1, 1, nil, platform.NewMetrics())
	if e != nil {
		t.Fatal(e)
	}
	started := make(chan bool, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	j := module.JobSpec{Name: "block", Timeout: time.Second, Run: func(ctx context.Context) error { started <- true; <-ctx.Done(); return ctx.Err() }}
	if err := p.Submit(ctx, j); err != nil {
		t.Fatal(err)
	}
	<-started
	if p.Submit(ctx, j) != nil || p.Submit(ctx, j) == nil {
		t.Fatal("full queue")
	}
	cancel()
	if p.Submit(ctx, j) == nil {
		t.Fatal("cancelled")
	}
	if e = p.Shutdown(t.Context()); e != nil || len(started) != 0 {
		t.Fatal(e)
	}
}
