// Package task provides named, leased, at-least-once work. Handlers must
// deduplicate external side effects by (scope, key), not by attempt number.
package task

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

//go:embed schema.sql
var Schema string
var ErrState = errors.New("task state changed or lease lost")
var ErrConflict = errors.New("different payload for existing key")

type Job struct {
	generation               int64
	Key                      string
	Payload                  []byte
	State                    string
	Attempts, MaxAttempts    int
	queued, available, lease time.Time
}
type Stats struct {
	Pending, Failed int
	Oldest          time.Duration
}
type Handler func(context.Context, Job) error
type Backend interface {
	Forget(context.Context, string) error
	Enqueue(context.Context, string, []byte, int) error
	Get(context.Context, string) (Job, error)
	Retry(context.Context, string) error
	Cancel(context.Context, string) error
	Stats(context.Context) (Stats, error)
}

type Queue struct {
	generation            int64
	memoryBytes           int
	scope                 string
	pg                    *pgxpool.Pool
	mu                    sync.Mutex
	memory                map[string]*Job
	depth, failed, oldest prometheus.Gauge
	wait                  prometheus.Histogram
}

func New(scope string, pg *pgxpool.Pool, reg prometheus.Registerer) *Queue {
	q := &Queue{scope: scope, pg: pg, memory: make(map[string]*Job)}
	if reg != nil {
		reg = prometheus.WrapRegistererWith(prometheus.Labels{"module": scope}, reg)
		gauge := func(name, help string) prometheus.Gauge {
			g := prometheus.NewGauge(prometheus.GaugeOpts{Name: "yk_tasks_" + name, Help: help})
			reg.MustRegister(g)
			return g
		}
		q.depth = gauge("pending", "Pending tasks at last consumer poll.")
		q.failed = gauge("failed", "Terminal failures at last consumer poll.")
		q.oldest = gauge("oldest_seconds", "Age of oldest pending task.")
		q.wait = prometheus.NewHistogram(prometheus.HistogramOpts{Name: "yk_task_wait_seconds", Help: "Time in pending state before claim."})
		reg.MustRegister(q.wait)
	}
	return q
}

func (q *Queue) Enqueue(ctx context.Context, key string, payload []byte, maxAttempts int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if key == "" || !utf8.ValidString(key) || strings.ContainsRune(key, 0) || len(key) > 256 || len(payload) > 1<<20 || maxAttempts < 1 || maxAttempts > 100 {
		return errors.New("invalid task")
	}
	if payload == nil {
		payload = []byte{}
	}
	if q.pg != nil {
		tag, err := q.pg.Exec(ctx, "INSERT INTO yk_tasks(scope,key,payload,max_attempts) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", q.scope, key, payload, maxAttempts)
		if err != nil || tag.RowsAffected() == 1 {
			return err
		}
		old, err := q.Get(ctx, key)
		if err != nil {
			return err
		}
		if !bytes.Equal(old.Payload, payload) {
			return ErrConflict
		}
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if old := q.memory[key]; old != nil {
		if !bytes.Equal(old.Payload, payload) {
			return ErrConflict
		}
		return nil
	}
	if len(q.memory) >= 4096 || q.memoryBytes+len(payload) > 64<<20 {
		return errors.New("in-memory task history full")
	}
	q.memoryBytes += len(payload)
	now := time.Now()
	q.generation++
	q.memory[key] = &Job{generation: q.generation, Key: key, Payload: bytes.Clone(payload), State: "pending", MaxAttempts: maxAttempts, available: now, queued: now}
	return nil
}

// Forget successful jobs, once the caller no longer needs idempotency.
func (q *Queue) Forget(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if q.pg != nil {
		tag, err := q.pg.Exec(ctx, "DELETE FROM yk_tasks WHERE scope=$1 AND key=$2 AND state='done'", q.scope, key)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrState
		}
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	old := q.memory[key]
	if old == nil || (old.State != "done") {
		return ErrState
	}
	q.memoryBytes -= len(old.Payload)
	delete(q.memory, key)
	return nil
}

func scan(row pgx.Row) (Job, error) {
	var j Job
	err := row.Scan(&j.Key, &j.Payload, &j.State, &j.Attempts, &j.MaxAttempts, &j.queued, &j.generation)
	return j, err
}
func clone(j *Job) Job { v := *j; v.Payload = bytes.Clone(v.Payload); return v }
func (q *Queue) Get(ctx context.Context, key string) (Job, error) {
	if err := ctx.Err(); err != nil {
		return Job{}, err
	}
	if q.pg != nil {
		return scan(q.pg.QueryRow(ctx, "SELECT key,payload,state,attempts,max_attempts,queued,generation FROM yk_tasks WHERE scope=$1 AND key=$2", q.scope, key))
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if j := q.memory[key]; j != nil {
		return clone(j), nil
	}
	return Job{}, pgx.ErrNoRows
}

// Retry grants one additional attempt without resetting the fencing counter.
func (q *Queue) Retry(ctx context.Context, key string) error  { return q.change(ctx, key, true) }
func (q *Queue) Cancel(ctx context.Context, key string) error { return q.change(ctx, key, false) }
func (q *Queue) change(ctx context.Context, key string, retry bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if q.pg != nil {
		sql := "UPDATE yk_tasks SET state='cancelled',lease_until=NULL WHERE scope=$1 AND key=$2 AND state IN ('running','pending')"
		if retry {
			sql = "UPDATE yk_tasks SET state='pending',max_attempts=attempts+1,queued=now(),available=now() WHERE scope=$1 AND key=$2 AND state='failed'"
		}
		tag, err := q.pg.Exec(ctx, sql, q.scope, key)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrState
		}
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	j := q.memory[key]
	if j != nil && retry && j.State == "failed" {
		j.State = "pending"
		j.MaxAttempts = j.Attempts + 1
		j.queued = time.Now()
		j.available = j.queued
		return nil
	}
	if j != nil && !retry && (j.State == "running" || j.State == "pending") {
		j.State = "cancelled"
		return nil
	}
	return ErrState
}

func (q *Queue) claim(ctx context.Context, ttl time.Duration) (Job, error) {
	if err := ctx.Err(); err != nil {
		return Job{}, err
	}
	if q.pg != nil {
		// A bounded sweep avoids a full-queue lock storm after a restart.
		_, err := q.pg.Exec(ctx, `WITH expired AS (
   SELECT key FROM yk_tasks WHERE scope=$1 AND state='running' AND lease_until<=now()
   ORDER BY lease_until LIMIT 64 FOR UPDATE SKIP LOCKED)
   UPDATE yk_tasks t SET state=CASE WHEN attempts>=max_attempts THEN 'failed' ELSE 'pending' END,
   available=now(),queued=now(),lease_until=NULL FROM expired WHERE t.scope=$1 AND t.key=expired.key`, q.scope)
		if err != nil {
			return Job{}, err
		}
		return scan(q.pg.QueryRow(ctx, `WITH next AS (
   SELECT key FROM yk_tasks WHERE scope=$1 AND state='pending' AND available<=now()
   ORDER BY available,key LIMIT 1 FOR UPDATE SKIP LOCKED)
   UPDATE yk_tasks t SET state='running', attempts=attempts+1,lease_until=now()+$2::bigint*interval '1 millisecond'
   FROM next WHERE t.scope=$1 AND t.key=next.key RETURNING t.key,payload,state,attempts,max_attempts,queued,generation`, q.scope, ttl.Milliseconds()))
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now()
	var pick *Job
	for _, j := range q.memory {
		if j.State == "running" && !now.Before(j.lease) {
			j.State = "pending"
			j.available = now
			j.queued = now
			if j.Attempts >= j.MaxAttempts {
				j.State = "failed"
			}
		}
		if j.State == "pending" && !j.available.After(now) && (pick == nil || j.available.Before(pick.available) || (j.available.Equal(pick.available) && j.Key < pick.Key)) {
			pick = j
		}
	}
	if pick == nil {
		return Job{}, pgx.ErrNoRows
	}
	pick.State = "running"
	pick.Attempts++
	pick.lease = now.Add(ttl)
	return clone(pick), nil
}

func (q *Queue) finish(ctx context.Context, j Job, ok bool) error {
	state := "done"
	if !ok {
		state = "pending"
		if j.Attempts >= j.MaxAttempts {
			state = "failed"
		}
	}
	delay := 50 * time.Millisecond << min(6, j.Attempts-1)
	if q.pg != nil {
		tag, err := q.pg.Exec(ctx, `UPDATE yk_tasks SET state=$4,lease_until=NULL,queued=now(),
   available=now()+$5::bigint*interval '1 millisecond'
   WHERE scope=$1 AND key=$2 AND attempts=$3 AND generation=$6 AND state='running' AND lease_until>now()`, q.scope, j.Key, j.Attempts, state, delay.Milliseconds(), j.generation)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrState
		}
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	old := q.memory[j.Key]
	if old == nil || old.State != "running" || old.generation != j.generation || old.Attempts != j.Attempts || !time.Now().Before(old.lease) {
		return ErrState
	}
	old.State = state
	old.queued = time.Now()
	old.available = old.queued.Add(delay)
	return nil
}

func (q *Queue) Stats(ctx context.Context) (Stats, error) {
	var s Stats
	if q.pg != nil {
		var age float64
		err := q.pg.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state='pending'),count(*) FILTER (WHERE state='failed'),
   coalesce(extract(epoch FROM now()-min(queued) FILTER (WHERE state='pending')),0)::float8
   FROM yk_tasks WHERE scope=$1 AND state IN ('pending','failed')`, q.scope).Scan(&s.Pending, &s.Failed, &age)
		s.Oldest = time.Duration(age * float64(time.Second))
		return s, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.memory {
		switch j.State {
		case "pending":
			s.Pending++
			s.Oldest = max(s.Oldest, time.Since(j.queued))
		case "failed":
			s.Failed++
		}
	}
	return s, nil
}

// Consumer satisfies module.Worker. Its outer lifetime and per-attempt
// timeout are separate; loss of a process is recovered by the next poll.
type Consumer struct {
	Queue          *Queue
	ID             string
	AttemptTimeout time.Duration
	Handle         Handler
}

func (c Consumer) Name() string         { return c.Queue.scope + "." + c.ID }
func (Consumer) Every() time.Duration   { return 0 }
func (Consumer) Timeout() time.Duration { return 24 * time.Hour }
func (c Consumer) Run(ctx context.Context) error {
	if c.AttemptTimeout < time.Millisecond || c.AttemptTimeout > time.Hour || c.Handle == nil {
		return errors.New("invalid consumer")
	}
	q := c.Queue
	var refresh time.Time
	for ctx.Err() == nil {
		if q.depth != nil && time.Now().After(refresh) {
			s, err := q.Stats(ctx)
			if err != nil {
				return err
			}
			q.depth.Set(float64(s.Pending))
			q.failed.Set(float64(s.Failed))
			q.oldest.Set(s.Oldest.Seconds())
			refresh = time.Now().Add(time.Second)
		}
		job, err := q.claim(ctx, c.AttemptTimeout+time.Second)
		if errors.Is(err, pgx.ErrNoRows) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
				continue
			}
		}
		if err != nil {
			return err
		}
		if q.wait != nil {
			q.wait.Observe(max(0, time.Since(job.queued).Seconds()))
		}
		result := c.invoke(ctx, job)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err = q.finish(ctx, job, result == nil); err != nil && !errors.Is(err, ErrState) {
			return err
		}
	}
	return ctx.Err()
}
func (c Consumer) invoke(parent context.Context, j Job) (err error) {
	ctx, cancel := context.WithTimeout(parent, c.AttemptTimeout)
	defer cancel()
	defer func() {
		if recover() != nil {
			err = errors.New("handler panic")
		}
	}()
	// Observe cancellation from another process for long-running handlers.
	if c.AttemptTimeout > 250*time.Millisecond {
		go func() {
			ticker := time.NewTicker(250 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if !c.Queue.live(ctx, j) {
						cancel()
						return
					}
				}
			}
		}()
	}
	if err = c.Handle(ctx, j); err != nil {
		return err
	}
	return ctx.Err()
}

func (q *Queue) live(ctx context.Context, j Job) bool {
	if q.pg != nil {
		var ok bool
		err := q.pg.QueryRow(ctx, "SELECT EXISTS(SELECT FROM yk_tasks WHERE scope=$1 AND key=$2 AND state='running' AND attempts=$3 AND generation=$4 AND lease_until>now())", q.scope, j.Key, j.Attempts, j.generation).Scan(&ok)
		return err == nil && ok
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	cur := q.memory[j.Key]
	return cur != nil && cur.State == "running" && cur.generation == j.generation && cur.Attempts == j.Attempts && time.Now().Before(cur.lease)
}
