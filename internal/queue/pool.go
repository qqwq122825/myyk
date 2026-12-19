// Package queue runs a bounded in-process schedule. Jobs must respect ctx.
package queue

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/platform"
)

type item struct {
	ctx  context.Context
	spec module.JobSpec
}
type Pool struct {
	metrics *platform.Metrics
	jobs    chan item
	stop    chan struct{}
	done    chan struct{}
	cancel  context.CancelFunc
	mu      sync.Mutex
	closed  bool
}

func valid(j module.JobSpec) bool {
	return j.Name != "" && j.Run != nil && j.Timeout > 0 && j.Retries >= 0 && j.Retries <= 20
}

func New(workers, size int, specs []module.JobSpec, m *platform.Metrics) (*Pool, error) {
	if workers < 1 || size < 1 {
		return nil, errors.New("invalid pool size")
	}
	seen := map[string]bool{}
	for _, j := range specs {
		if !valid(j) || j.Every <= 0 || seen[j.Name] {
			return nil, fmt.Errorf("invalid or duplicate job: %s", j.Name)
		}
		seen[j.Name] = true
	}
	root, cancel := context.WithCancel(context.Background())
	p := &Pool{metrics: m, jobs: make(chan item, size), stop: make(chan struct{}), done: make(chan struct{}), cancel: cancel}
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for task := range p.jobs {
				m.Pending.Dec()
				p.execute(root, task)
			}
		})
	}
	for _, j := range specs {
		wg.Go(func() {
			t := time.NewTicker(j.Every)
			defer t.Stop()
			for {
				_ = p.Submit(root, j)
				select {
				case <-p.stop:
					return
				case <-t.C:
				}
			}
		})
	}
	go func() { wg.Wait(); close(p.done) }()
	return p, nil
}

func (p *Pool) Submit(ctx context.Context, j module.JobSpec) error {
	if !valid(j) {
		return errors.New("invalid job")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return errors.New("draining")
	}
	p.metrics.Pending.Inc()
	select {
	case p.jobs <- item{ctx, j}:
		return nil
	default:
		p.metrics.Pending.Dec()
		p.metrics.Rejected.Inc()
		return errors.New("queue full")
	}
}

func attempt(parent context.Context, j module.JobSpec) (err error) {
	ctx, cancel := context.WithTimeout(parent, j.Timeout)
	defer cancel()
	defer func() {
		if recover() != nil {
			err = errors.New("job panic")
		}
	}()
	if err = j.Run(ctx); err != nil {
		return err
	}
	return ctx.Err()
}

func (p *Pool) execute(root context.Context, t item) {
	ctx, cancel := context.WithCancel(t.ctx)
	defer cancel()
	stop := context.AfterFunc(root, cancel)
	defer stop()
	for i := 0; i <= t.spec.Retries && ctx.Err() == nil && root.Err() == nil; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				p.metrics.Failed.Inc()
				return
			case <-time.After(50 * time.Millisecond << min(i-1, 5)):
			}
			p.metrics.Retries.Inc()
		}
		if attempt(ctx, t.spec) == nil {
			p.metrics.Jobs.Inc()
			return
		}
	}
	p.metrics.Failed.Inc()
}

func (p *Pool) Shutdown(ctx context.Context) error {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.stop)
		close(p.jobs)
	}
	p.mu.Unlock()
	defer p.cancel()
	select {
	case <-p.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
