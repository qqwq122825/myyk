package conn

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"

	"ykgo.local/core/internal/module"
)

type endpoint struct {
	module.WSConfig
	module.WSHooks
}
type registrar struct {
	hub *Hub
	mux *http.ServeMux
}

func (h *Hub) Mount(mux *http.ServeMux, mods []module.Module) (err error) {
	// ServeMux panics on conflicting or malformed patterns. Fail startup before listening.
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("WS registration: %v", r)
		}
	}()
	for _, m := range mods {
		if ext, ok := m.(module.WSModule); ok {
			ext.WebSockets(registrar{h, mux})
		}
	}
	return nil
}

func (r registrar) Upgrade(path string, cfg module.WSConfig, hooks module.WSHooks) {
	if !strings.HasPrefix(path, "/") || cfg.MaxFrameBytes < 1 || cfg.MaxFrameBytes > 1<<20 || cfg.Heartbeat < 0 || cfg.ReadTimeout < 0 {
		panic("invalid WS path, limits or durations")
	}
	if cfg.Heartbeat == 0 {
		cfg.Heartbeat = r.hub.ping
	}
	ep := &endpoint{cfg, hooks}
	r.mux.HandleFunc("GET "+path, func(w http.ResponseWriter, req *http.Request) {
		r.hub.upgrade(w, req, ep)
	})
}

func (c *peer) Context() context.Context { return c.ctx }
func (c *peer) RemoteAddr() string       { return c.socket.RemoteAddr().String() }
func (c *peer) SendText(data []byte) error {
	if c.ep == nil || !c.ep.TextFrames || !utf8.Valid(data) {
		return errors.New("invalid or disabled WS text")
	}
	return c.raw(ws.OpText, data)
}
func (c *peer) SendBinary(data []byte) error { return c.raw(ws.OpBinary, data) }
func (c *peer) raw(op ws.OpCode, data []byte) error {
	if c.ep == nil {
		return errors.New("use Send for /ws")
	}
	if int64(len(data)) > c.ep.MaxFrameBytes {
		return wsutil.ErrFrameTooLarge
	}
	packet, err := ws.CompileFrame(ws.NewFrame(op, true, data))
	if err != nil {
		return err
	}
	return c.enqueue(packet)
}

// Close schedules the final frame on the single socket owner, including when
// invoked by a callback or while the reader is blocked on a partial header.
func (c *peer) Close(code int, reason string) error {
	if code < 1000 || code > 4999 || len(reason) > 123 {
		return errors.New("invalid WS close")
	}
	if err := ws.CheckCloseFrameData(ws.StatusCode(code), reason); err != nil {
		return err
	}
	b := ws.MustCompileFrame(ws.NewCloseFrame(ws.NewCloseFrameBody(ws.StatusCode(code), reason)))
	if c.closed.Load() || !c.closing.CompareAndSwap(nil, &b) {
		return net.ErrClosed
	}
	return c.socket.SetReadDeadline(time.Now())
}
func (c *peer) deadline() time.Time {
	if !c.idle.IsZero() && c.idle.Before(c.next) {
		return c.idle
	}
	return c.next
}

var buffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}
var invalidText = errors.New("invalid UTF-8")

func (c *peer) dispatch(op ws.OpCode, r io.Reader) error {
	ep := c.ep
	buf := buffers.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if buf.Cap() <= 128<<10 {
			buffers.Put(buf)
		}
	}()
	n, err := buf.ReadFrom(io.LimitReader(r, ep.MaxFrameBytes+1))
	if err != nil {
		return err
	}
	if n > ep.MaxFrameBytes {
		return wsutil.ErrFrameTooLarge
	}
	start := time.Now()
	cb := ep.OnBinary
	if op == ws.OpText {
		if !utf8.Valid(buf.Bytes()) {
			return invalidText
		}
		cb = ep.OnText
	}
	if cb == nil {
		return wireUnsupported
	}
	if ep.ReadTimeout > 0 {
		c.idle = start.Add(ep.ReadTimeout)
	}
	c.hub.metrics.In.Inc()
	cb(c, buf.Bytes())
	err = c.flush()
	c.hub.metrics.Latency.Observe(time.Since(start).Seconds())
	return err
}

var wireUnsupported = errors.New("unsupported message type")
