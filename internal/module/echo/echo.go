package echo

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"ykgo.local/core/internal/module"
)

type Echo struct {
	connections, ticks atomic.Uint64
	active             sync.Map
	large              bool
	requests           module.Counter
	log                *slog.Logger
}

func init()                { module.Register(&Echo{}) }
func (*Echo) Name() string { return "echo" }
func (e *Echo) Init(d module.Deps) error {
	e.requests = d.Metrics("http_requests")
	e.log = d.Logger
	e.large = d.Config != nil && d.Config("echo", "large_echo") == "true"
	return nil
}
func (e *Echo) Routes(r module.Router) {
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			e.requests.Inc()
			w.Header().Set("X-Echo-Module", "echo")
			next.ServeHTTP(w, r)
		})
	})
	r.HandleFunc("GET /echo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(r.URL.Query().Get("q")))
	})
}

func (e *Echo) OnWSConnect(c module.Conn) { e.connections.Add(1) }
func (*Echo) OnWSMessage(c module.Conn, f module.Frame) {
	if err := c.Send(f); err != nil {
		slog.Debug("echo send", "conn_id", c.ID(), "error", err)
	}
}
func (*Echo) Commands() []string { return []string{"echo"} }

func (e *Echo) WebSockets(ws module.WS) {
	hooks := module.WSHooks{
		OnConnect: func(c module.Conn) { e.active.Store(c.ID(), new(atomic.Uint64)) },
		OnClose:   func(c module.Conn, _ error) { e.active.Delete(c.ID()) },
		OnText:    func(c module.Conn, b []byte) { e.count(c); _ = c.SendText(b) },
		OnBinary:  func(c module.Conn, b []byte) { e.count(c); _ = c.SendBinary(b) },
	}
	cfg := module.WSConfig{MaxFrameBytes: 64 << 10, TextFrames: true, ReadTimeout: time.Minute}
	ws.Upgrade("/echo/ws", cfg, hooks)
	if e.large {
		cfg.MaxFrameBytes = 1 << 20
		ws.Upgrade("/echo/large", cfg, hooks)
	}
}
func (e *Echo) count(c module.Conn) {
	v, _ := e.active.Load(c.ID())
	v.(*atomic.Uint64).Add(1)
}

func (*Echo) Migrations() []module.Migration {
	return []module.Migration{{Version: "001.sql", SQL: "CREATE TABLE echo_events (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, created_at timestamptz NOT NULL DEFAULT now())"}}
}

type tick struct{ e *Echo }

func (t tick) Name() string           { return "echo.tick" }
func (t tick) Every() time.Duration   { return 10 * time.Second }
func (t tick) Timeout() time.Duration { return time.Second }
func (t tick) Run(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t.e.log.Info("echo.tick", "count", t.e.ticks.Add(1))
	return nil
}
func (e *Echo) Workers() []module.Worker { return []module.Worker{tick{e}} }
