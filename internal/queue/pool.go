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
	queued time.Time
	ctx    context.Context
	spec   module.JobSpec
}
type Pool struct {
	metrics       *platform.Metrics
	jobs          chan item
	stop          chan struct{}
	done          chan struct{}
	cancel        context.CancelFunc
	mu            sync.Mutex
	closed        bool
	stopConsumers context.CancelFunc
	noQueue       bool
}

func valid(j module.JobSpec) bool {
	return j.Name != "" && j.Run != nil && j.Timeout > 0 && j.Retries >= 0 && j.Retries <= 20
}

func NewWorkers(workers, size int, list []module.Worker, m *platform.Metrics) (*Pool, error) {
	specs := make([]module.JobSpec, 0, len(list))
	for _, w := range list {
		if w == nil {
			return nil, errors.New("nil worker")
		}
		specs = append(specs, module.JobSpec{Name: w.Name(), Every: w.Every(), Timeout: w.Timeout(), Retries: 1, Run: w.Run})
	}
	return New(workers, size, specs, m)
}

func New(workers, size int, specs []module.JobSpec, m *platform.Metrics) (*Pool, error) {
	if workers < 1 || size < 1 {
		return nil, errors.New("invalid pool size")
	}
	seen := map[string]bool{}
	consumers := 0
	for _, j := range specs {
		if j.Every == 0 {
			consumers++
		}
		if !valid(j) || j.Every < 0 || seen[j.Name] {
			return nil, fmt.Errorf("invalid or duplicate job: %s", j.Name)
		}
		seen[j.Name] = true
	}
	slots := workers - consumers
	if slots < 0 || (slots == 0 && consumers < len(specs)) {
		return nil, errors.New("not enough worker slots")
	}
	root, cancel := context.WithCancel(context.Background())
	resident, stopConsumers := context.WithCancel(root)
	p := &Pool{stopConsumers: stopConsumers, noQueue: slots == 0, metrics: m, jobs: make(chan item, size), stop: make(chan struct{}), done: make(chan struct{}), cancel: cancel}
	var wg sync.WaitGroup
	for range slots {
		wg.Go(func() {
			for task := range p.jobs {
				m.Pending.Dec()
				m.QueueWait.Observe(time.Since(task.queued).Seconds())
				p.execute(root, task)
			}
		})
	}
	for _, j := range specs {
		wg.Go(func() {
			if j.Every == 0 {
				p.consume(resident, j)
				return
			}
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

// A resident consumer reserves one slot. Reset backoff after success, and
// always pause before restarting so a fast return cannot spin.
func (p *Pool) consume(ctx context.Context, j module.JobSpec) {
	for failures := 0; ctx.Err() == nil; {
		err := attempt(ctx, j)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			p.metrics.Failed.Inc()
			failures = min(failures+1, 6)
		} else {
			p.metrics.Jobs.Inc()
			failures = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(50 * time.Millisecond << max(0, failures-1)):
			if err != nil {
				p.metrics.Retries.Inc()
			}
		}
	}
}

func (p *Pool) Submit(ctx context.Context, j module.JobSpec) error {
	if !valid(j) || p.noQueue {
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
	case p.jobs <- item{time.Now(), ctx, j}:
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
		p.stopConsumers()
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
