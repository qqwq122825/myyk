// Package conn owns upgraded sockets, including their shutdown after HTTP hijack.
package conn

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gobwas/ws"

	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/platform"
	"ykgo.local/core/pkg/wire"
)

type Hub struct {
	mods     []module.Module
	routes   map[string]module.Module
	metrics  *platform.Metrics
	size     int
	ping     time.Duration
	seq      atomic.Uint64
	stopping atomic.Bool
	mu       sync.Mutex // only membership changes, never frames
	live     map[*peer]struct{}
	wg       sync.WaitGroup
}

func New(mods []module.Module, m *platform.Metrics, size int, ping time.Duration) (*Hub, error) {
	if size < 1 || ping <= 0 {
		return nil, errors.New("invalid WS settings")
	}
	h := &Hub{mods: mods, metrics: m, size: size, ping: ping, routes: make(map[string]module.Module), live: make(map[*peer]struct{})}
	for _, mod := range mods {
		for _, k := range mod.Commands() {
			if !wire.Valid(k) || h.routes[k] != nil {
				return nil, fmt.Errorf("invalid or duplicate command %q", k)
			}
			h.routes[k] = mod
		}
	}
	return h, nil
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.stopping.Load() {
		http.Error(w, "draining", 503)
		return
	}
	// Local, non-browser transport. Do not accept cross-origin browser upgrades.
	if r.Header.Get("Origin") != "" {
		http.Error(w, "origin not allowed", 403)
		return
	}
	nc, rw, _, err := (ws.HTTPUpgrader{Timeout: 3 * time.Second}).Upgrade(r, w)
	if err != nil {
		if nc != nil {
			nc.Close()
		}
		return
	}
	c := &peer{socket: nc, hub: h, id: fmt.Sprintf("ws-%d", h.seq.Add(1)), out: make(chan []byte, h.size), done: make(chan struct{})}
	var initial []byte
	if n := rw.Reader.Buffered(); n > 0 {
		p, _ := rw.Reader.Peek(n)
		initial = append(initial, p...)
	}
	h.mu.Lock()
	if h.stopping.Load() {
		h.mu.Unlock()
		nc.Close()
		return
	}
	h.live[c] = struct{}{}
	h.wg.Add(1)
	h.metrics.Active.Inc()
	h.mu.Unlock()
	slog.Debug("upgraded", "conn_id", c.id, "request_id", w.Header().Get("X-Request-ID"))
	// Return the HTTP goroutine and its handshake buffers immediately.
	go h.serve(c, initial)
}

func (h *Hub) serve(c *peer, initial []byte) {
	defer func() {
		if recover() != nil {
			slog.Error("WS callback panic", "conn_id", c.id)
		}
		c.finish()
		c.socket.Close()
		h.mu.Lock()
		delete(h.live, c)
		h.mu.Unlock()
		h.metrics.Active.Dec()
		h.wg.Done()
	}()
	if err := c.run(initial); err != nil {
		slog.Debug("disconnected", "conn_id", c.id, "error", err)
	}
}

func (h *Hub) Shutdown(ctx context.Context) error {
	h.stopping.Store(true)
	h.mu.Lock()
	for c := range h.live {
		_ = c.socket.SetReadDeadline(time.Now())
	}
	h.mu.Unlock()
	done := make(chan struct{})
	go func() { h.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		h.mu.Lock()
		for c := range h.live {
			c.socket.Close()
		}
		h.mu.Unlock()
		return ctx.Err()
	}
}
