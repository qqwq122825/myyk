package conn

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"

	"ykgo.local/core/pkg/wire"
)

var readers = sync.Pool{New: func() any { return bufio.NewReaderSize(nil, 512) }}
var messages = sync.Pool{New: func() any { return new([wire.MaxSize + 1]byte) }}

type peer struct {
	socket          net.Conn
	hub             *Hub
	id              string
	out             chan []byte
	done            chan struct{}
	closed, reading atomic.Bool
	senders         atomic.Int32
	// Only the connection goroutine accesses the following fields.
	next    time.Time
	waiting bool
	token   [8]byte
}

func (c *peer) ID() string            { return c.id }
func (c *peer) Done() <-chan struct{} { return c.done }
func (c *peer) finish() {
	if c.closed.Swap(true) {
		return
	}
	close(c.done)
	for c.senders.Load() != 0 {
		runtime.Gosched()
	}
}

// The caller may reuse Payload immediately. Reserve the short, unmasked
// server header in the same allocation so flush needs just one socket write.
func packet(f wire.Frame) ([]byte, error) {
	n := len(f.Command) + 1 + len(f.Payload)
	if n > wire.MaxSize {
		return nil, wire.ErrFrame
	}
	offset := 2
	if n >= 126 {
		offset = 4
	}
	b, err := f.AppendTo(make([]byte, offset, offset+n))
	if err != nil {
		return nil, err
	}
	b[0] = 0x82
	if offset == 2 {
		b[1] = byte(n)
	} else {
		b[1] = 126
		binary.BigEndian.PutUint16(b[2:], uint16(n))
	}
	return b, nil
}

func (c *peer) Send(f wire.Frame) error {
	if c.hub.routes[f.Command] == nil {
		return wire.ErrFrame
	}
	b, err := packet(f)
	if err != nil {
		return err
	}
	c.senders.Add(1)
	defer c.senders.Add(-1)
	if c.closed.Load() {
		return net.ErrClosed
	}
	for {
		select {
		case c.out <- b:
			// Wake only an idle owner. No producer ever writes to the socket.
			if c.reading.Load() {
				_ = c.socket.SetReadDeadline(time.Now())
			}
			return nil
		default:
			select {
			case <-c.out:
				c.hub.metrics.Dropped.Inc()
			default:
			}
		}
	}
}

func (c *peer) write(p []byte) error {
	if err := c.socket.SetWriteDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return err
	}
	_, err := c.socket.Write(p)
	return err
}

// Batch only already-queued frames; never wait to fill a batch.
var blocks = sync.Pool{New: func() any { return new([8192]byte) }}

func (c *peer) flush() error {
	remaining := len(c.out)
	if remaining == 0 {
		return nil
	}
	if remaining == 1 {
		select {
		case b := <-c.out:
			if err := c.write(b); err != nil {
				return err
			}
			c.hub.metrics.Out.Inc()
		default:
		}
		return nil
	}
	block := blocks.Get().(*[8192]byte)
	defer blocks.Put(block)
	b, count := block[:0], 0
	send := func() error {
		if len(b) == 0 {
			return nil
		}
		if err := c.write(b); err != nil {
			return err
		}
		c.hub.metrics.Out.Add(float64(count))
		b = b[:0]
		count = 0
		return nil
	}
	for range remaining {
		select {
		case frame := <-c.out:
			if len(b)+len(frame) > cap(b) {
				if err := send(); err != nil {
					return err
				}
			}
			b = append(b, frame...)
			count++
		default:
			return send()
		}
	}
	return send()
}

func (c *peer) tick(now time.Time) error {
	if now.Before(c.next) {
		return nil
	}
	if c.waiting {
		c.hub.metrics.Timeouts.Inc()
		return os.ErrDeadlineExceeded
	}
	c.waiting = true
	binary.BigEndian.PutUint64(c.token[:], uint64(now.UnixNano()))
	if err := c.socket.SetWriteDeadline(now.Add(3 * time.Second)); err != nil {
		return err
	}
	if err := wsutil.WriteServerMessage(c.socket, ws.OpPing, c.token[:]); err != nil {
		return err
	}
	c.next = now.Add(c.hub.ping)
	return c.socket.SetReadDeadline(c.next)
}

// Read handles deadline wakes below the frame parser: even a partial header
// survives an outbound notification or a heartbeat tick.
func (c *peer) Read(p []byte) (int, error) {
	for !c.hub.stopping.Load() {
		if err := c.tick(time.Now()); err != nil {
			return 0, err
		}
		c.reading.Store(true)
		if c.hub.stopping.Load() {
			c.reading.Store(false)
			break
		}
		if len(c.out) != 0 {
			c.reading.Store(false)
			if err := c.flush(); err != nil {
				return 0, err
			}
			continue
		}
		n, err := c.socket.Read(p)
		c.reading.Store(false)
		if n == 0 && errors.Is(err, os.ErrDeadlineExceeded) {
			if err = c.socket.SetReadDeadline(c.next); err != nil {
				return 0, err
			}
			continue
		}
		return n, err
	}
	return 0, net.ErrClosed
}

func (c *peer) control(h ws.Header, r io.Reader) error {
	if h.OpCode == ws.OpPong {
		var b [125]byte
		if _, err := io.ReadFull(r, b[:h.Length]); err != nil {
			return err
		}
		if bytes.Equal(b[:h.Length], c.token[:]) {
			c.waiting = false
		}
		return nil
	}
	if err := c.socket.SetWriteDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return err
	}
	return (wsutil.ControlHandler{Src: r, Dst: c.socket, State: ws.StateServerSide, DisableSrcCiphering: true}).Handle(h)
}

func (c *peer) message(r io.Reader, br *bufio.Reader) error {
	buf := messages.Get().(*[wire.MaxSize + 1]byte)
	defer messages.Put(buf)
	n := 0
	for {
		k, err := r.Read(buf[n:])
		n += k
		if n > wire.MaxSize {
			return wsutil.ErrFrameTooLarge
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	start := time.Now()
	f, err := wire.Parse(buf[:n])
	if err != nil {
		return err
	}
	mod := c.hub.routes[f.Command]
	if mod == nil {
		return wire.ErrFrame
	}
	c.hub.metrics.In.Inc()
	mod.OnWSMessage(c, f)
	if br.Buffered() == 0 || len(c.out) >= min(8, cap(c.out)) {
		err = c.flush()
	}
	c.hub.metrics.Latency.Observe(time.Since(start).Seconds())
	return err
}

func (c *peer) run(initial []byte) error {
	br := readers.Get().(*bufio.Reader)
	defer func() { br.Reset(nil); readers.Put(br) }()
	br.Reset(c)
	var src io.Reader = br
	if len(initial) > 0 {
		src = io.MultiReader(bytes.NewReader(initial), br)
	}
	r := wsutil.Reader{Source: src, State: ws.StateServerSide, MaxFrameSize: wire.MaxSize, OnIntermediate: c.control}
	// Stagger the first ping after mass reconnects; subsequent deadlines
	// still give every peer the full interval to respond.
	initialDelay := c.hub.ping/8 + time.Duration(rand.Int64N(int64(c.hub.ping-c.hub.ping/8)))
	c.next = time.Now().Add(initialDelay)
	if err := c.socket.SetReadDeadline(c.next); err != nil {
		return err
	}
	for _, m := range c.hub.mods {
		m.OnWSConnect(c)
	}
	if err := c.flush(); err != nil {
		return err
	}
	for !c.hub.stopping.Load() {
		if err := c.tick(time.Now()); err != nil {
			return err
		}
		h, err := r.NextFrame()
		if err == nil {
			switch {
			case h.OpCode.IsControl():
				if err = c.flush(); err == nil {
					err = c.control(h, &r)
				}
			case h.OpCode == ws.OpBinary:
				err = c.message(&r, br)
			default:
				return c.write(ws.CompiledCloseUnsupportedData)
			}
		}
		if err != nil {
			if c.hub.stopping.Load() {
				break
			}
			switch {
			case errors.Is(err, wire.ErrFrame):
				return c.write(ws.CompiledClosePolicyViolation)
			case errors.Is(err, wsutil.ErrFrameTooLarge):
				return c.write(ws.CompiledCloseMessageTooBig)
			}
			return err
		}
	}
	c.finish()
	if err := c.flush(); err != nil {
		return err
	}
	return c.write(ws.CompiledCloseGoingAway)
}
