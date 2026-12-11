// Package debugsrv serves net/http/pprof on its own listener, only when PPROF_ADDR is set.
package debugsrv

import (
	"log/slog"
	"net/http"
	"net/http/pprof"
	"os"
	"time"
)

// Start does nothing unless PPROF_ADDR is set (e.g. 127.0.0.1:6060). It uses a private mux,
// so the profiling routes never appear on the public API port.
func Start(log *slog.Logger) {
	addr := os.Getenv("PPROF_ADDR")
	if addr == "" {
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	go func() {
		log.Warn("pprof enabled (debug only)", "addr", addr)
		srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
		if err := srv.ListenAndServe(); err != nil {
			log.Error("pprof stopped", "err", err)
		}
	}()
}
