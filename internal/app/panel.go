package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ykgo.local/core/internal/panelpg"
	"ykgo.local/core/internal/platform"
	"ykgo.local/core/internal/store"
)

// Before the user selects a database, only serve the restricted installer.
// Business handlers, background jobs and WS listeners start with real pools.
func waitForDatabase(ctx context.Context, cfg platform.Config, role, schema, path string, setup Setup) (panelpg.Database, error) {
	var empty panelpg.Database
	if cfg.Redis == "" || schema != "ykgo" {
		return empty, errors.New("installer requires Redis and schema ykgo")
	}
	if info, err := os.Lstat(filepath.Join(filepath.Dir(path), "install.lock")); err == nil {
		if !info.Mode().IsRegular() || info.Size() > 4096 {
			return empty, errors.New("invalid install lock")
		}
		b, e := os.ReadFile(filepath.Join(filepath.Dir(path), "install.lock"))
		if e != nil || !strings.HasPrefix(string(b), "state=pending\n") {
			return empty, errors.New("installed database configuration missing; restore the private file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return empty, err
	}
	s, err := store.Open(ctx, "", cfg.Redis, schema)
	if err != nil {
		return empty, err
	}
	defer s.Close()
	mux := http.NewServeMux()
	addr := cfg.API
	switch role {
	case "api", "panel":
		if setup == nil || os.Getenv("YK_INSTALL_DIR") != filepath.Dir(path) || os.Getenv("YK_INSTALL_ORIGIN") == "" {
			return empty, errors.New("missing installer settings")
		}
		if err := setup.Setup("panel-install", mux, s); err != nil {
			return empty, err
		}
	case "ws":
		addr = cfg.WS
	case "worker":
		addr = cfg.Worker
	}
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "database setup pending", 503) })
	mux.HandleFunc("GET /install-readyz", func(w http.ResponseWriter, r *http.Request) {
		if s.Ping(r.Context()) != nil {
			http.Error(w, "not ready", 503)
			return
		}
		w.WriteHeader(200)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32768}
	defer func() {
		deadline, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if srv.Shutdown(deadline) != nil {
			srv.Close()
		}
	}()
	errs := make(chan error, len(strings.Split(addr, ",")))
	for _, a := range strings.Split(addr, ",") {
		ln, err := net.Listen("tcp", a)
		if err != nil {
			return empty, err
		}
		go func() { errs <- srv.Serve(ln) }()
	}
	timer := time.NewTicker(150 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return empty, ctx.Err()
		case err := <-errs:
			return empty, err
		case <-timer.C:
			d, err := panelpg.Load(path)
			if !errors.Is(err, os.ErrNotExist) {
				return d, err
			}
		}
	}
}
