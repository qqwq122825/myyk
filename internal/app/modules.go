package app

import (
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"

	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/object"
	"ykgo.local/core/internal/platform"
	"ykgo.local/core/internal/routing"
	"ykgo.local/core/internal/store"
	"ykgo.local/core/internal/task"
)

func initModules(mods []module.Module, cfg platform.Config, s *store.Stores, metrics *platform.Metrics) error {
	pg, ok := s.DB.(*pgxpool.Pool)
	if s.DB != nil && !ok {
		return fmt.Errorf("module dependencies require pgxpool")
	}
	cache, ok := s.Cache.(*redis.Client)
	if s.Cache != nil && !ok {
		return fmt.Errorf("module dependencies require redis.Client")
	}
	var bucket *object.Bucket
	if pg != nil {
		bucket = object.Shared(pg)
		bucket.Register(metrics.Registry)
	}
	for _, m := range mods {
		name := m.Name()
		deps := module.Deps{
			Tasks:   task.New(name, pg, metrics.Registry),
			Routing: routing.New(name, nil, nil),
			PG:      pg, Redis: cache, Logger: slog.Default().With("module", name),
			Config: func(owner, key string) string {
				if owner != name {
					return ""
				}
				return cfg.Modules[name][key]
			},
			Metrics: func(key string) module.Counter {
				counter := prometheus.NewCounter(prometheus.CounterOpts{
					Namespace: "yk_module", Subsystem: name, Name: key + "_total", Help: "Module event counter.",
				})
				if err := metrics.Registry.Register(counter); err != nil {
					if dup, ok := err.(prometheus.AlreadyRegisteredError); ok {
						return dup.ExistingCollector.(prometheus.Counter)
					}
					panic(err)
				}
				return counter
			},
		}
		if bucket != nil {
			deps.Objects = bucket
		}
		if err := m.Init(deps); err != nil {
			return fmt.Errorf("init %s: %w", name, err)
		}
	}
	return nil
}
