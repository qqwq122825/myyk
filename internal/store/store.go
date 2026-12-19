// Package store owns pools, never application SQL.
package store

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type Database interface {
	Begin(context.Context) (pgx.Tx, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Ping(context.Context) error
	Close()
}
type Cache interface {
	redis.Cmdable
	Close() error
}
type Stores struct {
	DB     Database
	Cache  Cache
	Schema string
}

func Open(ctx context.Context, dsn, uri, schema string) (*Stores, error) {
	s := &Stores{Schema: schema}
	if !regexp.MustCompile("^[a-z][a-z0-9_]{0,62}$").MatchString(schema) || schema == "public" || schema == "information_schema" || strings.HasPrefix(schema, "pg_") {
		return nil, errors.New("invalid schema")
	}
	if dsn != "" {
		cfg, err := pgxpool.ParseConfig(dsn)
		if err != nil {
			return nil, errors.New("invalid PostgreSQL configuration")
		}
		cfg.ConnConfig.RuntimeParams["search_path"] = pgx.Identifier{schema}.Sanitize() + ",pg_catalog"
		cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
		cfg.ConnConfig.RuntimeParams["statement_timeout"] = "15000"
		cfg.ConnConfig.ConnectTimeout = 3 * time.Second
		cfg.MaxConns = 16
		db, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			return nil, errors.New("cannot open PostgreSQL pool")
		}
		s.DB = db
	}
	if uri != "" {
		opt, err := redis.ParseURL(uri)
		if err != nil {
			s.Close()
			return nil, errors.New("invalid Redis configuration")
		}
		opt.MaxRetries = -1
		opt.ContextTimeoutEnabled = true
		opt.DialTimeout = time.Second
		opt.ReadTimeout = time.Second
		opt.WriteTimeout = time.Second
		s.Cache = redis.NewClient(opt)
	}
	return s, nil
}

func (s *Stores) Ping(ctx context.Context) error {
	if s.DB != nil {
		if err := s.DB.Ping(ctx); err != nil {
			return err
		}
	}
	if s.Cache != nil {
		return s.Cache.Ping(ctx).Err()
	}
	return nil
}

func (s *Stores) Close() {
	if s.DB != nil {
		s.DB.Close()
	}
	if s.Cache != nil {
		s.Cache.Close()
	}
}
