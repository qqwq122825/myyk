package echo

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"ykgo.local/core/internal/module"
)

type Echo struct{ connections, ticks atomic.Uint64 }

func init()                { module.Register(&Echo{}) }
func (*Echo) Name() string { return "echo" }
func (*Echo) Routes(r module.Router) {
	r.HandleFunc("GET /echo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(r.URL.Query().Get("q")))
	})
}

func (e *Echo) OnWSConnect(c module.Conn) {
	e.connections.Add(1)
	slog.Debug("echo connected", "conn_id", c.ID())
}

func (*Echo) OnWSMessage(c module.Conn, f module.Frame) {
	if err := c.Send(f); err != nil {
		slog.Debug("echo send", "conn_id", c.ID(), "error", err)
	}
}

func (*Echo) Commands() []string { return []string{"echo"} }
func (e *Echo) Jobs() []module.JobSpec {
	return []module.JobSpec{{Name: "echo.tick", Every: 10 * time.Second, Timeout: time.Second, Retries: 1, Run: func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		slog.Info("echo.tick", "count", e.ticks.Add(1))
		return nil
	}}}
}
