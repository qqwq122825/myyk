package conn

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/module/echo"
	"ykgo.local/core/internal/platform"
	"ykgo.local/core/pkg/wire"
)

type recorder struct {
	echo.Echo
	capture chan module.Conn
}

func (m *recorder) OnWSConnect(c module.Conn) { m.capture <- c }
func serve(t *testing.T, period time.Duration) (*Hub, *websocket.Conn, module.Conn) {
	t.Helper()
	m := &recorder{capture: make(chan module.Conn, 1)}
	h, err := New([]module.Module{m}, platform.NewMetrics(), 2, period)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.Close()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := h.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	select {
	case conn := <-m.capture:
		return h, c, conn
	case <-time.After(time.Second):
		t.Fatal("missing connect")
	}
	return nil, nil, nil
}

func TestEchoAndAsyncWake(t *testing.T) {
	h, c, peer := serve(t, time.Second)
	for _, size := range []int{0, 120, 121, wire.MaxSize - 5} {
		data := append([]byte("echo\n"), bytes.Repeat([]byte("z"), size)...)
		if err := c.WriteMessage(websocket.BinaryMessage, data); err != nil {
			t.Fatal(err)
		}
		op, b, e := c.ReadMessage()
		if e != nil || op != websocket.BinaryMessage || !bytes.Equal(data, b) {
			t.Fatal("echo", size, e)
		}
	}
	time.Sleep(5 * time.Millisecond)
	if e := peer.Send(module.Frame{Command: "echo", Payload: []byte("wake")}); e != nil {
		t.Fatal(e)
	}
	if _, b, e := c.ReadMessage(); e != nil || string(b) != "echo\nwake" {
		t.Fatal("wake", e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := h.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, e := c.ReadMessage(); !websocket.IsCloseError(e, websocket.CloseGoingAway) {
		t.Fatal(e)
	}
	if peer.Send(module.Frame{Command: "echo"}) == nil {
		t.Fatal("send after drain")
	}
}

func TestNoPong(t *testing.T) {
	_, c, p := serve(t, 40*time.Millisecond)
	c.SetPingHandler(func(string) error { return nil })
	_, _, err := c.ReadMessage()
	if err == nil {
		t.Fatal("expected close")
	}
	select {
	case <-p.Done():
	case <-time.After(time.Second):
		t.Fatal("missing timeout")
	}
}

func TestPongKeepsConnection(t *testing.T) {
	_, c, p := serve(t, 100*time.Millisecond)
	go func() { time.Sleep(350 * time.Millisecond); _ = p.Send(module.Frame{Command: "echo"}) }()
	if _, _, e := c.ReadMessage(); e != nil {
		t.Fatal(e)
	}
}

func TestLatestWins(t *testing.T) {
	h, e := New(module.Registered(), platform.NewMetrics(), 2, time.Second)
	if e != nil {
		t.Fatal(e)
	}
	c := &peer{hub: h, out: make(chan []byte, 2)}
	for _, v := range []string{"a", "b", "c"} {
		if err := c.Send(module.Frame{Command: "echo", Payload: []byte(v)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []string{"b", "c"} {
		if string((<-c.out)[2:]) != "echo\n"+v {
			t.Fatal("wrong eviction")
		}
	}
}

func TestRejectDuplicateAndOrigin(t *testing.T) {
	m := module.Registered()
	if _, e := New(append(m, m...), platform.NewMetrics(), 1, time.Second); e == nil {
		t.Fatal("duplicate")
	}
	h, _ := New(m, platform.NewMetrics(), 1, time.Second)
	r := httptest.NewRequest("GET", "/ws", nil)
	r.Header.Set("Origin", "https://example.invalid")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatal(w.Code)
	}
}
