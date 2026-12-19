package platform

import (
	"context"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Metrics struct {
	RejectedWS                                                  prometheus.Counter
	QueueWait                                                   prometheus.Histogram
	Registry                                                    *prometheus.Registry
	Active, Pending                                             prometheus.Gauge
	In, Out, Dropped, Timeouts, Jobs, Failed, Retries, Rejected prometheus.Counter
	Latency                                                     prometheus.Histogram
}

func NewMetrics() *Metrics {
	r := prometheus.NewRegistry()
	gauge := func(name, help string) prometheus.Gauge {
		g := prometheus.NewGauge(prometheus.GaugeOpts{Name: "yk_" + name, Help: help})
		r.MustRegister(g)
		return g
	}
	counter := func(name, help string) prometheus.Counter {
		c := prometheus.NewCounter(prometheus.CounterOpts{Name: "yk_" + name + "_total", Help: help})
		r.MustRegister(c)
		return c
	}
	m := &Metrics{Registry: r, Active: gauge("connections", "Active WebSockets."), Pending: gauge("queue_depth", "Queued jobs."),
		In: counter("messages_in", "Valid messages received."), Out: counter("messages_out", "Messages written."), Dropped: counter("dropped", "Evicted outbound frames."),
		Timeouts: counter("pong_timeouts", "Missing pong."), Jobs: counter("jobs", "Successful jobs."), Failed: counter("failed", "Failed jobs."), Retries: counter("retries", "Retry attempts."), Rejected: counter("rejected", "Rejected schedules."),
		Latency: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "yk_dispatch_seconds", Help: "Handler and immediate flush time (not network RTT).", Buckets: []float64{.00001, .00005, .0001, .0005, .001, .005, .01, .025, .05, .1, .5, 1}})}
	m.RejectedWS = counter("ws_rejected", "Rejected WebSocket upgrades.")
	m.QueueWait = prometheus.NewHistogram(prometheus.HistogramOpts{Name: "yk_queue_wait_seconds", Help: "Time in the in-process worker queue."})
	r.MustRegister(m.QueueWait, m.Latency, prometheus.NewGoCollector(), prometheus.NewProcessCollector(prometheus.ProcessCollectorOpts{}))
	return m
}

func (m *Metrics) Mount(mux *http.ServeMux, ready func(context.Context) error) {
	mux.Handle("GET /metrics", promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"data":{"status":"ready"}}`))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if ready(ctx) != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ready\n"))
	})
}
