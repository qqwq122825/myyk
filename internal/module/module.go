// Package module is the extension boundary. Register during package init only.
package module

import (
	"context"
	"net/http"
	"slices"
	"time"

	"ykgo.local/core/pkg/wire"
)

type Frame = wire.Frame
type Router interface {
	HandleFunc(string, func(http.ResponseWriter, *http.Request))
}
type Conn interface {
	ID() string
	// Send copies the frame into a bounded, latest-wins mailbox.
	Send(Frame) error
	Done() <-chan struct{}
}
type JobSpec struct {
	Name           string
	Every, Timeout time.Duration
	Retries        int
	Run            func(context.Context) error
}
type Module interface {
	Name() string
	Routes(Router)
	OnWSConnect(Conn)
	OnWSMessage(Conn, Frame)
	Commands() []string
	Jobs() []JobSpec
}

var registered []Module

func Register(m Module) {
	if m == nil || m.Name() == "" {
		panic("unnamed module")
	}
	for _, v := range registered {
		if v.Name() == m.Name() {
			panic("duplicate module: " + m.Name())
		}
	}
	registered = append(registered, m)
}

func Registered() []Module { return slices.Clone(registered) }
