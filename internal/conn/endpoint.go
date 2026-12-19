package conn

import (
	"bufio"
	"context"
	"encoding/binary"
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
	// A single owned allocation; callback storage may be reused immediately.
	n := len(data)
	h := 2
	if n > 65535 {
		h = 10
	} else if n >= 126 {
		h = 4
	}
	packet := getOutput(h + n)
	packet[0] = 0x80 | byte(op)
	switch h {
	case 2:
		packet[1] = byte(n)
	case 4:
		packet[1] = 126
		binary.BigEndian.PutUint16(packet[2:], uint16(n))
	case 10:
		packet[1] = 127
		binary.BigEndian.PutUint64(packet[2:], uint64(n))
	}
	copy(packet[h:], data)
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

// Keep the 1 MiB pool off the small-frame path. Fragmented messages
// grow only as data arrives, and are still limited across all fragments.
var messagePools = [...]sync.Pool{
	{New: func() any { b := make([]byte, 1025); return &b }},
	{New: func() any { b := make([]byte, (64<<10)+1); return &b }},
	{New: func() any { b := make([]byte, (1<<20)+1); return &b }},
}
var invalidText = errors.New("invalid UTF-8")

func (c *peer) dispatch(h ws.Header, r io.Reader, br *bufio.Reader) error {
	ep := c.ep
	if h.Length > ep.MaxFrameBytes {
		return wsutil.ErrFrameTooLarge
	}
	level := 0
	if h.Length > 64<<10 {
		level = 2
	} else if h.Length > 1024 {
		level = 1
	}
	buf := messagePools[level].Get().(*[]byte)
	defer func() { messagePools[level].Put(buf) }()
	n := 0
	for {
		end := min(len(*buf), int(ep.MaxFrameBytes)+1)
		k, err := r.Read((*buf)[n:end])
		n += k
		if int64(n) > ep.MaxFrameBytes {
			return wsutil.ErrFrameTooLarge
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if n == end {
			next := messagePools[level+1].Get().(*[]byte)
			copy(*next, (*buf)[:n])
			messagePools[level].Put(buf)
			level++
			buf = next
		}
	}
	data := (*buf)[:n:n]
	start := time.Now()
	cb := ep.OnBinary
	if h.OpCode == ws.OpText {
		if !utf8.Valid(data) {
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
	cb(c, data)
	var err error
	if br.Buffered() == 0 || len(c.out) >= min(8, cap(c.out)) || n >= 8192 {
		err = c.flush()
	}
	c.hub.metrics.Latency.Observe(time.Since(start).Seconds())
	return err
}

var wireUnsupported = errors.New("unsupported message type")

// Bounded reuse for bulk replies. Small packets keep the allocator fast path;
// do not reserve a large buffer per connection, or cache arbitrary sizes.
type outputClass struct {
	size int
	free chan []byte
}

var classes = [...]outputClass{
	{(16 << 10) + 4, make(chan []byte, 16)},
	{(64 << 10) + 10, make(chan []byte, 8)},
	{(256 << 10) + 10, make(chan []byte, 4)},
	{(1 << 20) + 10, make(chan []byte, 2)},
}

func outputCache(n int) *outputClass {
	if n <= 8192 {
		return nil
	}
	for i := range classes {
		if n <= classes[i].size {
			return &classes[i]
		}
	}
	return nil
}
func getOutput(n int) []byte {
	if cache := outputCache(n); cache != nil {
		select {
		case b := <-cache.free:
			return b[:n]
		default:
			return make([]byte, n, cache.size)
		}
	}
	return make([]byte, n)
}
func releaseOutput(b []byte) {
	if cache := outputCache(cap(b)); cache != nil && cache.size == cap(b) {
		select {
		case cache.free <- b:
		default:
		}
	}
}
