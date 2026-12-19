package routing

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func redisNode(t *testing.T, scope string) (*Router, func()) {
	t.Helper()
	socket := os.Getenv("YK_TEST_REDIS_SOCKET")
	if socket == "" {
		t.Skip("run scripts/verify-transports.py")
	}
	c := redis.NewClient(&redis.Options{Network: "unix", Addr: socket, MaxRetries: -1, ContextTimeoutEnabled: true})
	t.Cleanup(func() { _ = c.Close() })
	r, stop, err := NewRedis(t.Context(), c, scope)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	return r, stop
}

func TestRedisLeases(t *testing.T) {
	scope := uuid.NewString()
	a, stop := redisNode(t, scope)
	b, _ := redisNode(t, scope)
	other, _ := redisNode(t, scope+"-other")
	ctx := t.Context()
	var calls atomic.Int32
	cb := func(context.Context, []byte) error { calls.Add(1); return nil }
	old, err := a.Bind(ctx, "key", time.Second, cb)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Bind(ctx, "key", time.Second, cb); !errors.Is(err, ErrBound) {
		t.Fatal("duplicate", err)
	}
	if err = other.Send(ctx, "key", nil); !errors.Is(err, ErrOffline) {
		t.Fatal("namespace", err)
	}
	time.Sleep(1400 * time.Millisecond)
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			if err := b.Send(ctx, "key", []byte("x")); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 32 {
		t.Fatal("acknowledged count", calls.Load())
	}
	if err = a.Unbind(ctx, "key", old); err != nil {
		t.Fatal(err)
	}
	next, err := b.Bind(ctx, "key", time.Second, cb)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.directory.Renew(ctx, "key", old, time.Minute); !errors.Is(err, ErrOffline) {
		t.Fatal("stale renewal", err)
	}
	if err = a.Unbind(ctx, "key", old); err != nil {
		t.Fatal(err)
	}
	if got, e := b.directory.Lookup(ctx, "key"); e != nil || got != next {
		t.Fatal("stale release", got, e)
	}
	if err = a.forwarder.Forward(ctx, old, "key", nil); !errors.Is(err, ErrOffline) {
		t.Fatal("stale owner", err)
	}
	if _, err = a.Bind(ctx, "bad", time.Second, func(context.Context, []byte) error { return errors.New("test rejection") }); err != nil {
		t.Fatal(err)
	}
	if err = b.Send(ctx, "bad", nil); !errors.Is(err, ErrRejected) {
		t.Fatal("rejection", err)
	}
	stop()
	if err = b.Send(ctx, "bad", nil); !errors.Is(err, ErrOffline) {
		t.Fatal("cleanup", err)
	}
	t.Log("lease survived TTL; 32 concurrent receipts; stale renew/release and stale delivery fenced; close removes owner")
}

func TestRedisExpiry(t *testing.T) {
	scope := uuid.NewString()
	a, _ := redisNode(t, scope)
	b, _ := redisNode(t, scope)
	ctx := t.Context()
	cb := func(context.Context, []byte) error { return nil }
	_, err := a.Bind(ctx, "test", time.Second, cb)
	if err != nil {
		t.Fatal(err)
	}
	// Stop renewal without releasing; model a process disappearing.
	bus := a.directory.(*redisBus)
	bus.cancel()
	bus.wg.Wait()
	time.Sleep(1200 * time.Millisecond)
	if err = b.Send(ctx, "test", nil); !errors.Is(err, ErrOffline) {
		t.Fatal(err)
	}
	if _, err = b.Bind(ctx, "test", time.Second, cb); err != nil {
		t.Fatal("claim after expiry", err)
	}
}

func TestRedisUnconfirmed(t *testing.T) {
	scope := uuid.NewString()
	a, _ := redisNode(t, scope)
	b, _ := redisNode(t, scope)
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	_, err := a.Bind(t.Context(), "slow", time.Second, func(ctx context.Context, _ []byte) error {
		close(started)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reply := make(chan error, 1)
	go func() { reply <- b.Send(ctx, "slow", nil) }()
	select {
	case <-started:
		cancel()
	case <-time.After(3 * time.Second):
		t.Fatal("missing delivery")
	}
	if err = <-reply; !errors.Is(err, ErrUnconfirmed) || !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	bus := b.directory.(*redisBus)
	bus.mu.Lock()
	defer bus.mu.Unlock()
	if len(bus.pending) != 0 {
		t.Fatal("pending callback leak")
	}
}
