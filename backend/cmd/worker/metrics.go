package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"blueprint/internal/obs"
)

// serveMetrics exposes the worker's metrics on METRICS_ADDR (default :9100, not published by compose).
func serveMetrics(log *slog.Logger, m *obs.Metrics) {
	addr := os.Getenv("METRICS_ADDR")
	if addr == "" {
		addr = ":9100"
	}
	mux := http.NewServeMux()
	mux.Handle("/metrics", m.Handler())
	go func() {
		srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
		if err := srv.ListenAndServe(); err != nil {
			log.Error("metrics server stopped", "err", err)
		}
	}()
}
