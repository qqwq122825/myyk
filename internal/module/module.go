// Package module is the extension boundary. Register during package init only.
package module

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"ykgo.local/core/internal/object"
	"ykgo.local/core/internal/routing"
	"ykgo.local/core/internal/task"
	"ykgo.local/core/pkg/wire"
)

type Module interface {
	Name() string
	Init(Deps) error
	Routes(Router)
	Workers() []Worker
	Migrations() []Migration
}

type Counter interface{ Inc() }
type Deps struct {
	Tasks   *task.Queue
	Objects object.Store
	Routing *routing.Router
	Config  func(module, key string) string
	PG      *pgxpool.Pool
	Redis   *redis.Client
	Logger  *slog.Logger
	Metrics func(name string) Counter
}

type Migration struct{ Version, SQL string }
type Worker interface {
	Name() string
	Every() time.Duration // zero reserves a slot for a resident consumer
	Timeout() time.Duration
	Run(context.Context) error
}

// JobSpec is the queue's internal executable description.
type JobSpec struct {
	Name           string
	Every, Timeout time.Duration
	Retries        int
	Run            func(context.Context) error
}

type Frame = wire.Frame

// WireModule is optional; only this protocol uses the /ws command registry.
type WireModule interface {
	OnWSConnect(Conn)
	OnWSMessage(Conn, Frame)
	Commands() []string
}

type WSModule interface{ WebSockets(WS) }
type WS interface {
	Upgrade(path string, cfg WSConfig, hooks WSHooks)
}
type WSConfig struct {
	MaxFrameBytes          int64
	TextFrames             bool
	ReadTimeout, Heartbeat time.Duration
}

// Accept runs before upgrade. Message buffers are borrowed until callback return.
type WSHooks struct {
	Accept           func(*http.Request) error
	OnConnect        func(Conn)
	OnText, OnBinary func(Conn, []byte)
	OnClose          func(Conn, error)
}
type Conn interface {
	ID() string
	Send(Frame) error // /ws only
	SendText([]byte) error
	SendBinary([]byte) error
	Close(code int, reason string) error
	RemoteAddr() string
	Context() context.Context
	Done() <-chan struct{}
}

var registered []Module
var validName = regexp.MustCompile("^[a-z][a-z0-9_]{0,62}$")

func Register(m Module) {
	if m == nil || !validName.MatchString(m.Name()) {
		panic("invalid module name")
	}
	for _, v := range registered {
		if v.Name() == m.Name() {
			panic("duplicate module: " + m.Name())
		}
	}
	registered = append(registered, m)
}

func Registered() []Module { return slices.Clone(registered) }
