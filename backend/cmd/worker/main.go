package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"blueprint/internal/agents"
	"blueprint/internal/analyst"
	"blueprint/internal/config"
	"blueprint/internal/debugsrv"
	"blueprint/internal/jobs"
	"blueprint/internal/llm"
	"blueprint/internal/obs"
	"blueprint/internal/skills"
	"blueprint/internal/store"
)

func main() {
	log := slog.New(obs.LogHandler{Handler: slog.NewJSONHandler(os.Stdout, nil)})
	if err := run(log); err != nil {
		log.Error("worker stopped", "err", err)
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
	client, err := llm.New(cfg.LLM, st, log)
	if err != nil {
		return err
	}
	var sk *skills.Set
	if !cfg.SkillsOff {
		if sk, err = skills.Default(); err != nil {
			return fmt.Errorf("invalid skills: %w", err)
		}
	}
	mt := obs.NewMetrics()
	an := &analyst.Handler{Store: st, LLM: client, Log: log, Cfg: analyst.Config{
		Concurrency: cfg.Analyst.Concurrency, BatchTokens: cfg.Analyst.BatchTokens,
		MaxFailedFraction: cfg.Analyst.MaxFailedFraction, MergeThreshold: cfg.Analyst.MergeThreshold, Skills: sk, Model: cfg.LLM.Provider + ":" + cfg.LLM.Model,
	}}
	ag := &agents.Handlers{Store: st, LLM: client, Registry: agents.Default(), Skills: sk, Log: log,
		Limits:      agents.Limits{MaxIterations: cfg.Agent.MaxIterations, TokenCap: cfg.Agent.TokenCap},
		ToolTimeout: cfg.Agent.ToolTimeout, Concurrency: cfg.Agent.Concurrency}
	w := &jobs.Worker{
		Store:        st,
		Handlers:     map[string]jobs.Handler{"analyze": an.Handle, "agent_ask": ag.Ask, "run_all": ag.RunAll},
		Concurrency:  cfg.WorkerCount,
		PollInterval: cfg.PollInterval,
		BackoffBase:  5 * time.Second,
		Lease:        5 * time.Minute,
		Grace:        20 * time.Second,
		Log:          log,
		Metrics:      mt,
	}
	serveMetrics(log, mt)
	log.Info("worker started", "concurrency", cfg.WorkerCount)
	return w.Run(ctx)
}
