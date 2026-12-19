package echo

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/platform"
)

func TestRegistered(t *testing.T) {
	mods := module.Registered()
	if len(mods) != 1 || mods[0].Name() != "echo" || mods[0].(module.WireModule).Commands()[0] != "echo" {
		t.Fatal("registration")
	}
	mux := http.NewServeMux()
	metrics := platform.NewMetrics()
	if err := mods[0].Init(module.Deps{Logger: slog.Default(), Metrics: func(string) module.Counter { return metrics.In }}); err != nil {
		t.Fatal(err)
	}
	mods[0].Routes(module.NewRouter(mux))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/echo?q=hello", nil))
	if w.Header().Get("X-Echo-Module") != "echo" || w.Code != 200 || w.Body.String() != "hello" {
		t.Fatal(w.Code)
	}
	if err := mods[0].Workers()[0].Run(t.Context()); err != nil {
		t.Fatal(err)
	}
}

type capture struct{ hooks module.WSHooks }

func (c *capture) Upgrade(_ string, _ module.WSConfig, h module.WSHooks) { c.hooks = h }

type echoPeer struct {
	module.Conn
	id string
}

func (c echoPeer) ID() string          { return c.id }
func (echoPeer) SendText([]byte) error { return nil }

func TestEchoStateIsPerConnection(t *testing.T) {
	e := &Echo{}
	var reg capture
	e.WebSockets(&reg)
	h := reg.hooks
	a, b := echoPeer{id: "a"}, echoPeer{id: "b"}
	h.OnConnect(a)
	h.OnConnect(b)
	h.OnText(a, []byte("ok"))
	for id, want := range map[string]uint64{"a": 1, "b": 0} {
		state, ok := e.active.Load(id)
		if !ok || state.(*atomic.Uint64).Load() != want {
			t.Fatal(id, state)
		}
	}
	h.OnClose(a, nil)
	if _, ok := e.active.Load("a"); ok {
		t.Fatal("stale connection")
	}
	if _, ok := e.active.Load("b"); !ok {
		t.Fatal("unrelated connection removed")
	}
	h.OnClose(b, nil)
}
