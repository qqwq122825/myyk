package task

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"ykgo.local/core/internal/store"
	"ykgo.local/core/internal/testdb"
)

func TestQueue(t *testing.T) {
	t.Run("memory", func(t *testing.T) { exercise(t, nil) })
	t.Run("postgres", func(t *testing.T) { pg, _ := testdb.Open(t, Schema); exercise(t, pg) })
}
func exercise(t *testing.T, pg *pgxpool.Pool) {
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	q := New("demo", pg, prometheus.NewRegistry())
	q2 := q
	if pg != nil {
		q2 = New("demo", pg, nil)
	}
	for range 2 {
		if err := q.Enqueue(ctx, "one", []byte("x"), 2); err != nil {
			t.Fatal(err)
		}
	}
	if !errors.Is(q.Enqueue(ctx, "one", nil, 2), ErrConflict) {
		t.Fatal("key conflict")
	}
	st, err := q.Stats(ctx)
	if err != nil || st.Pending != 1 {
		t.Fatal(st, err)
	}
	var wg sync.WaitGroup
	var wins atomic.Int32
	for _, worker := range []*Queue{q, q2} {
		wg.Go(func() {
			j, err := worker.claim(ctx, time.Second)
			if errors.Is(err, pgx.ErrNoRows) {
				return
			}
			if err != nil {
				t.Error(err)
				return
			}
			wins.Add(1)
			if err = worker.finish(ctx, j, true); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatal("claims", wins.Load())
	}
	if err := q.Forget(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if err := q.Enqueue(ctx, "two", nil, 1); err != nil {
		t.Fatal(err)
	}
	j, err := q.claim(ctx, time.Second)
	if err != nil || q.finish(ctx, j, false) != nil {
		t.Fatal(err)
	}
	st, err = q.Stats(ctx)
	if err != nil || st.Failed != 1 || q.Retry(ctx, "two") != nil {
		t.Fatal(st, err)
	}
	j, err = q.claim(ctx, 10*time.Millisecond)
	if err != nil || j.Attempts != 2 {
		t.Fatal(j, err)
	}
	if err = q.Cancel(ctx, "two"); err != nil || !errors.Is(q.finish(ctx, j, true), ErrState) {
		t.Fatal("cancel", err)
	}
	if err = q.Enqueue(ctx, "three", nil, 3); err != nil {
		t.Fatal(err)
	}
	first, err := q.claim(ctx, 5*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	next, err := q2.claim(ctx, time.Second)
	if err != nil || next.Attempts != 2 || !errors.Is(q.finish(ctx, first, true), ErrState) {
		t.Fatal(next, err)
	}
	if err = q2.finish(ctx, next, true); err != nil {
		t.Fatal(err)
	}
	if err = q.Enqueue(ctx, "four", nil, 3); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	c := Consumer{q, "run", 50 * time.Millisecond, func(ctx context.Context, j Job) error {
		switch calls.Add(1) {
		case 1:
			panic("first")
		case 2:
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}}
	ch := make(chan error, 1)
	go func() { ch <- c.Run(ctx) }()
	for {
		cur, err := q.Get(ctx, "four")
		if err != nil {
			t.Fatal(err)
		}
		if cur.State == "done" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if !errors.Is(<-ch, context.Canceled) || calls.Load() != 3 {
		t.Fatal(calls.Load())
	}
	t.Log("two workers: 1 claim; stale lease fenced; panic + timeout + retry: done")
}

// Only a child of this test exits, after its claim has been committed.
func TestProcessRecovery(t *testing.T) {
	if os.Getenv("YK_QUEUE_CHILD") == "1" {
		s, err := store.Open(t.Context(), os.Getenv("YK_TEST_POSTGRES"), "", os.Getenv("YK_QUEUE_SCHEMA"))
		if err != nil {
			t.Fatal(err)
		}
		q := New("crash", s.DB.(*pgxpool.Pool), nil)
		if _, err = q.claim(t.Context(), 100*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		os.Exit(23)
	}
	pg, schema := testdb.Open(t, Schema)
	q := New("crash", pg, nil)
	if err := q.Enqueue(t.Context(), "a", nil, 2); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestProcessRecovery$")
	cmd.Env = append(os.Environ(), "YK_QUEUE_CHILD=1", "YK_QUEUE_SCHEMA="+schema)
	output, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState.ExitCode() != 23 {
		t.Fatal(err, string(output))
	}
	time.Sleep(125 * time.Millisecond)
	j, err := q.claim(t.Context(), time.Second)
	if err != nil || j.Attempts != 2 || q.finish(t.Context(), j, true) != nil {
		t.Fatal(j, err)
	}
	t.Log("child exit 23 -> reclaimed attempt 2 -> done")
}
