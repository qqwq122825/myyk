package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"ykgo.local/core/internal/conn"
	"ykgo.local/core/internal/module"
	"ykgo.local/core/internal/panelpg"
	"ykgo.local/core/internal/platform"
	"ykgo.local/core/internal/queue"
	"ykgo.local/core/internal/store"
)

type Setup interface {
	Setup(string, *http.ServeMux, *store.Stores) error
	Ready(context.Context, *store.Stores) error
}

func Main(role string, setup Setup) {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)).With("role", role))
	if err := run(role, setup); err != nil {
		slog.Error("stopped", "error", err)
		os.Exit(1)
	}
}

func run(role string, setup Setup) error {
	config := flag.String("config", os.Getenv("YK_CONFIG"), "JSON config path")
	flag.Parse()
	cfg, err := platform.Load(*config)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	schema := os.Getenv("YK_SCHEMA")
	if schema == "" {
		schema = "ykgo"
	}
	if path := os.Getenv("YK_PG_FILE"); path != "" {
		if cfg.Postgres != "" {
			return errors.New("choose either YK_PG_FILE or YK_POSTGRES")
		}
		if (role == "api" || role == "panel") && flag.Arg(0) == "pg-backup" {
			return panelpg.Dump(path)
		}
		d, loadErr := panelpg.Load(path)
		if errors.Is(loadErr, os.ErrNotExist) && flag.NArg() == 0 {
			d, loadErr = waitForDatabase(ctx, cfg, role, schema, path, setup)
			if errors.Is(loadErr, context.Canceled) {
				return nil
			}
		}
		if loadErr != nil {
			return loadErr
		}
		cfg.Postgres = d.DSN()
	}
	if (role == "api" || role == "panel") && setup != nil {
		if cfg.Postgres == "" {
			return errors.New("API requires YK_POSTGRES or postgres in config")
		}
		if flag.Arg(0) == "" && cfg.Redis == "" {
			return errors.New("API requires YK_REDIS or redis in config")
		}
	}
	s, err := store.Open(ctx, cfg.Postgres, cfg.Redis, schema)
	if err != nil {
		return err
	}
	defer s.Close()
	if role == "panel" && setup != nil {
		// The single-project mode has no separate deployment/migration service.
		if err := setup.Setup("migrate", http.NewServeMux(), s); err != nil {
			return err
		}
	}
	metrics := platform.NewMetrics()
	mods := module.Registered()
	var links transports
	defer links.Close()
	// Keep routing available while the HTTP and worker shutdown paths drain.
	if err := links.initModules(context.WithoutCancel(ctx), mods, cfg, s, metrics); err != nil {
		return err
	}
	mux := http.NewServeMux()
	if setup != nil {
		if err = setup.Setup(flag.Arg(0), mux, s); err != nil {
			return err
		}
		if flag.Arg(0) != "" {
			return nil
		}
	} else if flag.NArg() > 0 {
		return errors.New("unexpected argument")
	}
	var ready atomic.Bool
	metrics.Mount(mux, func(ctx context.Context) error {
		if !ready.Load() {
			return errors.New("draining")
		}
		if setup != nil {
			if err := setup.Ready(ctx, s); err != nil {
				return err
			}
		}
		return s.Ping(ctx)
	})
	var drain func(context.Context) error
	var addr string
	switch role {
	case "api":
		addr = cfg.API
		for _, mod := range mods {
			mod.Routes(module.NewRouter(mux))
		}
	case "panel":
		// One real process/port for a panel-managed project, not four wrappers.
		addr = cfg.API
		for _, mod := range mods {
			mod.Routes(module.NewRouter(mux))
		}
		h, e := conn.New(mods, metrics, cfg.Mailbox, cfg.Ping())
		if e != nil {
			return e
		}
		mux.Handle("GET /ws", h)
		if e = h.Mount(mux, mods); e != nil {
			return e
		}
		var jobs []module.Worker
		for _, mod := range mods {
			jobs = append(jobs, mod.Workers()...)
		}
		p, e := queue.NewWorkers(cfg.Workers, cfg.Queue, jobs, metrics)
		if e != nil {
			return e
		}
		drain = func(ctx context.Context) error { return errors.Join(h.Shutdown(ctx), p.Shutdown(ctx)) }
	case "ws":
		addr = cfg.WS
		h, err := conn.New(mods, metrics, cfg.Mailbox, cfg.Ping())
		if err != nil {
			return err
		}
		mux.Handle("GET /ws", h)
		if err := h.Mount(mux, mods); err != nil {
			return err
		}
		drain = h.Shutdown
	case "worker":
		addr = cfg.Worker
		var jobs []module.Worker
		for _, mod := range mods {
			jobs = append(jobs, mod.Workers()...)
		}
		p, err := queue.NewWorkers(cfg.Workers, cfg.Queue, jobs, metrics)
		if err != nil {
			return err
		}
		drain = p.Shutdown
	default:
		return errors.New("unknown role")
	}
	var seq atomic.Uint64
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if role == "panel" && r.URL.Path == "/metrics" {
			http.NotFound(w, r)
			return
		}
		n := seq.Add(1)
		id := fmt.Sprintf("%s-%d", role, n)
		w.Header().Set("X-Request-ID", id)
		if !ready.Load() && r.URL.Path != "/healthz" && r.URL.Path != "/metrics" {
			http.Error(w, "draining", 503)
			return
		}
		if role != "api" {
			mux.ServeHTTP(w, r)
			return
		}
		response := &observedResponse{ResponseWriter: w, code: http.StatusOK}
		mux.ServeHTTP(response, r)
		if response.code >= 400 || (n-1)%uint64(cfg.LogEvery) == 0 {
			level := slog.LevelInfo
			if response.code >= 400 {
				level = slog.LevelWarn
			}
			slog.Log(r.Context(), level, "request", "request_id", id, "method", r.Method, "pattern", r.Pattern, "status", response.code)
		}
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
	var listeners []net.Listener
	for _, a := range strings.Split(addr, ",") {
		l, err := net.Listen("tcp", a)
		if err != nil {
			for _, v := range listeners {
				v.Close()
			}
			if drain != nil {
				_ = drain(context.Background())
			}
			return err
		}
		listeners = append(listeners, l)
	}
	ready.Store(true)
	errs := make(chan error, len(listeners))
	for _, l := range listeners {
		go func() { errs <- server.Serve(l) }()
	}
	slog.Info("listening", "addr", addr)
	select {
	case <-ctx.Done():
	case err = <-errs:
	}
	ready.Store(false)
	timeout, cancel := context.WithTimeout(context.Background(), cfg.Drain())
	defer cancel()
	finished := make(chan error, 1)
	go func() { finished <- server.Shutdown(timeout) }()
	if drain != nil {
		err = errors.Join(err, drain(timeout))
	}
	if e := <-finished; e != nil {
		server.Close()
		err = errors.Join(err, e)
	}
	slog.Info("shutdown", "drained", err == nil)
	return err
}

// Only wraps the HTTP API. Leave the WebSocket hijacker untouched.
type observedResponse struct {
	http.ResponseWriter
	code int
	sent bool
}

func (w *observedResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *observedResponse) WriteHeader(code int) {
	if !w.sent && code >= 200 {
		w.code = code
		w.sent = true
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *observedResponse) Write(b []byte) (int, error) {
	if !w.sent {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}
