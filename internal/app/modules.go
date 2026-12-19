package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/aws/aws-sdk-go-v2/credentials"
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

type transports struct{ close []func() }

func (t *transports) Close() {
	for i := len(t.close) - 1; i >= 0; i-- {
		t.close[i]()
	}
	t.close = nil
}

func (t *transports) initModules(ctx context.Context, mods []module.Module, cfg platform.Config, s *store.Stores, metrics *platform.Metrics) error {
	pg, ok := s.DB.(*pgxpool.Pool)
	if s.DB != nil && !ok {
		return fmt.Errorf("module dependencies require pgxpool")
	}
	cache, ok := s.Cache.(*redis.Client)
	if s.Cache != nil && !ok {
		return fmt.Errorf("module dependencies require redis.Client")
	}
	var bucket interface {
		object.Store
		Register(prometheus.Registerer)
	}
	if cfg.ObjectBackend == "s3" {
		id, secret := os.Getenv("YK_S3_ACCESS_KEY"), os.Getenv("YK_S3_SECRET_KEY")
		if id == "" || secret == "" {
			return fmt.Errorf("S3 requires YK_S3_ACCESS_KEY and YK_S3_SECRET_KEY")
		}
		adapter, err := object.NewS3(object.S3Options{Region: cfg.S3Region, Bucket: cfg.S3Bucket, Scope: s.Schema, Endpoint: cfg.S3Endpoint,
			Credentials: credentials.NewStaticCredentialsProvider(id, secret, os.Getenv("YK_S3_SESSION_TOKEN"))})
		if err != nil {
			return err
		}
		bucket = adapter
	} else if pg != nil {
		bucket = object.Shared(pg)
	}
	if bucket != nil {
		bucket.Register(metrics.Registry)
	}
	for _, m := range mods {
		name := m.Name()
		router := routing.New(name, nil, nil)
		if cfg.Routing == "redis" {
			shared, closeBus, err := routing.NewRedis(ctx, cache, s.Schema+"/"+name)
			if err != nil {
				return fmt.Errorf("routing %s: %w", name, err)
			}
			t.close = append(t.close, closeBus)
			router = shared
		}
		deps := module.Deps{
			Tasks:   task.New(name, pg, metrics.Registry),
			Routing: router,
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
