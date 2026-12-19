// Package routing defines a transport-independent owner lookup and local delivery.
// It does not create a network listener. A successful delivery means acceptance
// by the local receiver, not acknowledgement by a remote endpoint.
package routing

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"sync"
	"time"
)

var ErrOffline = errors.New("offline or stale owner")

type Owner struct{ Instance, Generation string }
type Directory interface {
	Claim(context.Context, string, Owner, time.Duration) error
	Renew(context.Context, string, Owner, time.Duration) error
	Lookup(context.Context, string) (Owner, error)
	Release(context.Context, string, Owner) error
}
type Forwarder interface {
	Forward(context.Context, Owner, string, []byte) error
}
type Sender interface {
	Send(context.Context, string, []byte) error
}
type Receive func(context.Context, []byte) error
type binding struct {
	owner   Owner
	receive Receive
}
type Router struct {
	instance  string
	directory Directory
	forwarder Forwarder
	mu        sync.RWMutex
	local     map[string]binding
}

func New(instance string, d Directory, f Forwarder) *Router {
	return &Router{instance: instance, directory: d, forwarder: f, local: make(map[string]binding)}
}
func (r *Router) Bind(ctx context.Context, key string, ttl time.Duration, receive Receive) (Owner, error) {
	if key == "" || ttl <= 0 || receive == nil || r.instance == "" {
		return Owner{}, errors.New("invalid binding")
	}
	owner := Owner{r.instance, uuid.NewString()}
	r.mu.Lock()
	if _, ok := r.local[key]; ok {
		r.mu.Unlock()
		return Owner{}, errors.New("already bound")
	}
	r.local[key] = binding{owner, receive}
	r.mu.Unlock()
	if r.directory != nil {
		if err := r.directory.Claim(ctx, key, owner, ttl); err != nil {
			r.remove(key, owner)
			return Owner{}, err
		}
	}
	return owner, nil
}
func (r *Router) remove(key string, owner Owner) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.local[key].owner == owner {
		delete(r.local, key)
	}
}
func (r *Router) Unbind(ctx context.Context, key string, owner Owner) error {
	r.remove(key, owner)
	if r.directory != nil {
		return r.directory.Release(ctx, key, owner)
	}
	return nil
}
func (r *Router) Send(ctx context.Context, key string, b []byte) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if r.directory == nil {
		r.mu.RLock()
		v, ok := r.local[key]
		r.mu.RUnlock()
		if !ok {
			return ErrOffline
		}
		return v.receive(ctx, b)
	}
	owner, err := r.directory.Lookup(ctx, key)
	if err != nil {
		return err
	}
	if owner.Instance == r.instance {
		return r.Deliver(ctx, owner, key, b)
	}
	if r.forwarder == nil {
		return ErrOffline
	}
	return r.forwarder.Forward(ctx, owner, key, b)
}
func (r *Router) Deliver(ctx context.Context, owner Owner, key string, b []byte) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	r.mu.RLock()
	v, ok := r.local[key]
	r.mu.RUnlock()
	if !ok || v.owner != owner {
		return ErrOffline
	}
	return v.receive(ctx, b)
}
