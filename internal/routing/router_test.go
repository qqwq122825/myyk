package routing

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fixture struct {
	owner Owner
	a     *Router
}

func (f *fixture) Claim(_ context.Context, _ string, o Owner, _ time.Duration) error {
	f.owner = o
	return nil
}
func (f *fixture) Renew(_ context.Context, _ string, o Owner, _ time.Duration) error {
	if o != f.owner {
		return ErrOffline
	}
	return nil
}
func (f *fixture) Release(_ context.Context, _ string, o Owner) error {
	if f.owner == o {
		f.owner = Owner{}
	}
	return nil
}
func (f *fixture) Lookup(context.Context, string) (Owner, error) {
	if f.owner.Instance == "" {
		return Owner{}, ErrOffline
	}
	return f.owner, nil
}
func (f *fixture) Forward(ctx context.Context, o Owner, k string, b []byte) error {
	return f.a.Deliver(ctx, o, k, b)
}
func TestLocalAndForward(t *testing.T) {
	ctx := t.Context()
	f := new(fixture)
	f.a = New("A", f, f)
	for _, nodes := range [][2]*Router{{f.a, New("B", f, f)}, {f.a, f.a}} {
		a, b := nodes[0], nodes[1]
		got := ""
		receive := func(_ context.Context, p []byte) error { got = string(p); return nil }
		o, err := a.Bind(ctx, "echo", time.Minute, receive)
		if err != nil || b.Send(ctx, "echo", []byte("ok")) != nil || got != "ok" {
			t.Fatal(err, got)
		}
		if a.Unbind(ctx, "echo", o) != nil || !errors.Is(b.Send(ctx, "echo", nil), ErrOffline) {
			t.Fatal("not offline")
		}
		newer, err := a.Bind(ctx, "echo", time.Minute, receive)
		if err != nil || !errors.Is(a.Deliver(ctx, o, "echo", nil), ErrOffline) {
			t.Fatal("stale owner")
		}
		_ = a.Unbind(ctx, "echo", newer)
	}
	solo := New("solo", nil, nil)
	if _, err := solo.Bind(ctx, "x", time.Minute, func(context.Context, []byte) error { return nil }); err != nil || solo.Send(ctx, "x", nil) != nil {
		t.Fatal(err)
	}
}
