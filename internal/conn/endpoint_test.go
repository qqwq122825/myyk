package conn

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/module/echo"
	"ykgo.local/core/internal/platform"
)

type paths struct {
	echo.Echo
	opened, closed chan module.Conn
}

func (p *paths) WebSockets(w module.WS) {
	p.Echo.WebSockets(w)
	w.Upgrade("/small", module.WSConfig{MaxFrameBytes: 32, Heartbeat: time.Second}, module.WSHooks{
		Accept: func(r *http.Request) error {
			if r.URL.Query().Get("kind") != "echo" || r.Header.Get("X-Test") != "local" {
				return errors.New("missing input")
			}
			return nil
		},
		OnConnect: func(c module.Conn) { p.opened <- c },
		OnClose:   func(c module.Conn, _ error) { p.closed <- c },
		OnBinary:  func(c module.Conn, b []byte) { _ = c.SendBinary(b) },
	})
	w.Upgrade("/idle", module.WSConfig{MaxFrameBytes: 1024, ReadTimeout: 60 * time.Millisecond, Heartbeat: time.Second}, module.WSHooks{})
}

func newPaths(t *testing.T) (string, *paths) {
	t.Helper()
	p := &paths{opened: make(chan module.Conn, 4), closed: make(chan module.Conn, 4)}
	mods := []module.Module{p}
	h, err := New(mods, platform.NewMetrics(), 4, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /ws", h)
	if err = h.Mount(mux, mods); err != nil {
		t.Fatal(err)
	}
	if h.Mount(mux, mods) == nil {
		t.Fatal("accepted duplicate path")
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		srv.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := h.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	return "ws" + strings.TrimPrefix(srv.URL, "http"), p
}

func connect(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.DefaultDialer.Dial(url, http.Header{"X-Test": {"local"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	return c
}

func TestCustomEchoAndLimits(t *testing.T) {
	url, _ := newPaths(t)
	c := connect(t, url+"/echo/ws")
	for _, op := range []int{websocket.TextMessage, websocket.BinaryMessage} {
		data := bytes.Repeat([]byte("a"), 65536)
		if err := c.WriteMessage(op, data); err != nil {
			t.Fatal(err)
		}
		got, b, err := c.ReadMessage()
		if err != nil || got != op || !bytes.Equal(b, data) {
			t.Fatal(op, got, len(b), err)
		}
	}
	for _, tc := range []struct {
		path           string
		op, size, want int
	}{
		{"/echo/ws", 2, 65537, 1009}, {"/small?kind=echo", 1, 1, 1003}, {"/small?kind=echo", 2, 33, 1009}, {"/ws", 1, 10, 1003}, {"/ws", 2, 4097, 1009},
	} {
		c := connect(t, url+tc.path)
		if err := c.WriteMessage(tc.op, make([]byte, tc.size)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.ReadMessage(); !websocket.IsCloseError(err, tc.want) {
			t.Fatal(tc, err)
		}
	}
}

func TestCustomLifecycle(t *testing.T) {
	url, p := newPaths(t)
	for _, headers := range []http.Header{nil, {"X-Test": {"local"}, "Origin": {"https://example.invalid"}}} {
		_, resp, err := websocket.DefaultDialer.Dial(url+"/small?kind=echo", headers)
		if err == nil || resp == nil || resp.StatusCode != 403 {
			t.Fatal("unexpected acceptance", resp)
		}
		resp.Body.Close()
	}
	c := connect(t, url+"/small?kind=echo")
	var peer module.Conn
	select {
	case peer = <-p.opened:
	case <-time.After(time.Second):
		t.Fatal("missing OnConnect")
	}
	if peer.RemoteAddr() == "" || peer.Context().Err() != nil || peer.SendText(nil) == nil || peer.SendBinary(make([]byte, 33)) == nil {
		t.Fatal("invalid connection or limits")
	}
	if err := peer.Close(1000, "finished"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.ReadMessage(); !websocket.IsCloseError(err, 1000) {
		t.Fatal(err)
	}
	select {
	case closed := <-p.closed:
		if closed != peer || peer.Context().Err() == nil || peer.SendBinary(nil) == nil {
			t.Fatal("lifetime")
		}
	case <-time.After(time.Second):
		t.Fatal("missing OnClose")
	}
	idle := connect(t, url+"/idle")
	start := time.Now()
	if _, _, err := idle.ReadMessage(); err == nil || time.Since(start) > time.Second {
		t.Fatal("idle read timeout", err)
	}
}

func TestFragmentedMessageLimit(t *testing.T) {
	url, _ := newPaths(t)
	for _, n := range []int{0, 1025, 65536, 65537} {
		c := connect(t, url+"/echo/ws")
		w, err := c.NextWriter(websocket.TextMessage)
		if err != nil {
			t.Fatal(err)
		}
		data := bytes.Repeat([]byte("a"), n)
		for pos := 0; pos < n; pos += 700 {
			if _, err = w.Write(data[pos:min(pos+700, n)]); err != nil {
				t.Fatal(err)
			}
		}
		if err = w.Close(); err != nil {
			t.Fatal(err)
		}
		_, got, err := c.ReadMessage()
		if n > 65536 {
			if !websocket.IsCloseError(err, 1009) {
				t.Fatal(n, err)
			}
		} else if err != nil || !bytes.Equal(got, data) {
			t.Fatal(n, len(got), err)
		}
	}
}

func TestOutputBuckets(t *testing.T) {
	for _, n := range []int{8193, 16000, 65000, 65546, 100000, 200000, 600000, 1048586} {
		b := getOutput(n)
		if len(b) != n || cap(b) < n {
			t.Fatal(n)
		}
		releaseOutput(b)
	}
}
