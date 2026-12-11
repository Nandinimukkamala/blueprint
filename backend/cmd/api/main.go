package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"blueprint/internal/agents"
	"blueprint/internal/config"
	"blueprint/internal/debugsrv"
	"blueprint/internal/httpapi"
	"blueprint/internal/obs"
	"blueprint/internal/skills"
	"blueprint/internal/store"
)

func main() {
	log := slog.New(obs.LogHandler{Handler: slog.NewJSONHandler(os.Stdout, nil)})
	if err := run(log); err != nil {
		log.Error("api stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	debugsrv.Start(log)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	st, err := store.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	st.MaxActiveAnalyses = cfg.MaxActiveAnalyses
	mt := obs.NewMetrics()
	mt.QueueDepth(func() float64 {
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		n, _ := st.QueueDepth(c)
		return float64(n)
	})
	// No WriteTimeout: SSE streams are long-lived.
	var sk *skills.Set
	if !cfg.SkillsOff {
		if sk, err = skills.Default(); err != nil {
			return fmt.Errorf("invalid skills: %w", err)
		}
	}
	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: httpapi.NewObserved(cfg, st, log, agents.Default().Names(), sk, mt), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("api listening", "addr", cfg.HTTPAddr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
