package app

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/platform"
	"ykgo.local/core/internal/store"
)

type initProbe struct {
	module.Module
	deps module.Deps
	err  error
}

func (*initProbe) Name() string               { return "probe" }
func (p *initProbe) Init(d module.Deps) error { p.deps = d; return p.err }

func TestModuleDependencies(t *testing.T) {
	p := new(initProbe)
	cfg := platform.Config{Modules: map[string]map[string]string{"probe": {"x": "ok"}, "other": {"x": "hidden"}}}
	stores := &store.Stores{DB: new(pgxpool.Pool), Cache: new(redis.Client)}
	metrics := platform.NewMetrics()
	init := func() error { return initModules([]module.Module{p}, cfg, stores, metrics) }
	if err := init(); err != nil {
		t.Fatal(err)
	}
	d := p.deps
	if d.Tasks == nil || d.Objects == nil || d.Routing == nil || d.PG != stores.DB || d.Redis != stores.Cache || d.Logger == nil || d.Config("probe", "x") != "ok" || d.Config("other", "x") != "" {
		t.Fatal("dependency isolation")
	}
	d.Metrics("seen").Inc()
	d.Metrics("seen").Inc()
	families, err := metrics.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, f := range families {
		if f.GetName() == "yk_module_probe_seen_total" && f.Metric[0].Counter.GetValue() == 2 {
			found = true
		}
	}
	if !found {
		t.Fatal("missing module counter")
	}
	p.err = errors.New("init failed")
	metrics = platform.NewMetrics()
	if !errors.Is(init(), p.err) {
		t.Fatal("init failure not propagated")
	}
}
