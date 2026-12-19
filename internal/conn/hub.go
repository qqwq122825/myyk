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
	mods     []module.WireModule
	routes   map[string]module.WireModule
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
	h := &Hub{metrics: m, size: size, ping: ping, routes: make(map[string]module.WireModule), live: make(map[*peer]struct{})}
	for _, m := range mods {
		mod, ok := m.(module.WireModule)
		if !ok {
			continue
		}
		h.mods = append(h.mods, mod)
		for _, k := range mod.Commands() {
			if !wire.Valid(k) || h.routes[k] != nil {
				return nil, fmt.Errorf("invalid or duplicate command %q", k)
			}
			h.routes[k] = mod
		}
	}
	return h, nil
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.upgrade(w, r, nil) }
func (h *Hub) upgrade(w http.ResponseWriter, r *http.Request, ep *endpoint) {
	if h.stopping.Load() {
		h.metrics.RejectedWS.Inc()
		http.Error(w, "draining", 503)
		return
	}
	// Local, non-browser transport. Do not accept cross-origin browser upgrades.
	if r.Header.Get("Origin") != "" {
		h.metrics.RejectedWS.Inc()
		http.Error(w, "origin not allowed", 403)
		return
	}
	if ep != nil && ep.Accept != nil && ep.Accept(r) != nil {
		h.metrics.RejectedWS.Inc()
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	nc, rw, _, err := (ws.HTTPUpgrader{Timeout: 3 * time.Second}).Upgrade(r, w)
	if err != nil {
		h.metrics.RejectedWS.Inc()
		if nc != nil {
			nc.Close()
		}
		return
	}
	size, ping := h.size, h.ping
	if ep != nil {
		size = min(size, (8<<20)/int(ep.MaxFrameBytes))
		ping = ep.Heartbeat
	}
	c := &peer{ep: ep, ping: ping, socket: nc, hub: h, id: fmt.Sprintf("ws-%d", h.seq.Add(1)), out: make(chan []byte, size)}
	var initial []byte
	if n := rw.Reader.Buffered(); n > 0 {
		p, _ := rw.Reader.Peek(n)
		initial = append(initial, p...)
	}
	h.mu.Lock()
	if h.stopping.Load() {
		h.mu.Unlock()
		h.metrics.RejectedWS.Inc()
		nc.Close()
		return
	}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	h.live[c] = struct{}{}
	h.wg.Add(1)
	h.metrics.Active.Inc()
	h.mu.Unlock()
	slog.Debug("upgraded", "conn_id", c.id, "request_id", w.Header().Get("X-Request-ID"))
	// Return the HTTP goroutine and its handshake buffers immediately.
	go h.serve(c, initial)
}

func (h *Hub) serve(c *peer, initial []byte) {
	var err error
	defer h.wg.Done()
	defer func() {
		if recover() != nil {
			slog.Error("WS close callback panic", "conn_id", c.id)
		}
	}()
	defer func() {
		if recover() != nil {
			err = errors.New("WS callback panic")
			slog.Error("WS callback panic", "conn_id", c.id)
		}
		c.finish()
		c.socket.Close()
		h.mu.Lock()
		delete(h.live, c)
		h.mu.Unlock()
		h.metrics.Active.Dec()
		if c.ep != nil && c.ep.OnClose != nil {
			c.ep.OnClose(c, err)
		}
	}()
	if err = c.run(initial); err != nil {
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
