package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"blueprint/internal/jobs"
	"blueprint/internal/llm"
	"blueprint/internal/scope"
	"blueprint/internal/skills"
	"blueprint/internal/store"
	"blueprint/internal/tools"
)

// Handlers runs agent jobs. Register Ask for kind "agent_ask" and RunAll for kind "run_all".
type Handlers struct {
	Store       *store.Store
	LLM         llm.Client
	Registry    Registry
	Skills      *skills.Set // nil = skills off
	Limits      Limits
	ToolTimeout time.Duration
	Concurrency int
	Log         *slog.Logger
}

// Ask answers one stored question and persists the result on its agent run.
func (h *Handlers) Ask(ctx context.Context, j store.Job, emit jobs.Emit) error {
	var p struct {
		AgentRunID string `json:"agent_run_id"`
	}
	if err := json.Unmarshal(j.Payload, &p); err != nil || p.AgentRunID == "" {
		return jobs.Permanent(errors.New("agent_ask job has no agent_run_id"))
	}
	in, err := h.Store.AgentRunInput(ctx, p.AgentRunID)
	if err != nil {
		return jobs.Permanent(fmt.Errorf("loading agent run: %w", err))
	}
	if in.ProjectID != j.ProjectID {
		return jobs.Permanent(errors.New("agent run does not belong to the job's project"))
	}
	if in.Status != "running" {
		return nil
	}
	fail := func(msg string) error {
		if ferr := h.Store.FailAgentRun(context.WithoutCancel(ctx), in.ID, msg); ferr != nil {
			h.Log.Error("marking agent run failed", "agent_run", in.ID, "err", ferr)
		}
		return jobs.Permanent(errors.New(msg))
	}
	agent, ok := h.Registry.Agent(in.Agent)
	if !ok {
		return fail(fmt.Sprintf("unknown agent %q", in.Agent))
	}
	if in.RunID == "" {
		return fail("the model version this question was asked about no longer exists")
	}
	ctx = scope.WithProjectID(ctx, in.ProjectID)
	evt := func(typ string, data any) { emit(ctx, typ, data) }
	var loaded []string
	var choices []string
	tb := tools.New(tools.AsRole(h.Store, in.AsRole), in.ProjectID, in.RunID, h.ToolTimeout, skillTool(h.Skills, agent.Name, &loaded, evt),
		uiSpecTool(h.Store, h.LLM, in.ProjectID, in.RunID, &choices))
	deps := Deps{ProjectID: in.ProjectID, RunID: in.RunID, Store: h.Store, LLM: h.LLM, Tools: tb}
	tb.Generate = h.makeArtifact(deps)
	runner := &Runner{LLM: h.LLM, Limits: h.Limits, Skills: h.Skills}
	if agent.Name == "security" {
		runner.Preload = h.securityPreload(ctx, tb, deps, &loaded, evt)
	}
	out, err := runner.Ask(ctx, agent, tb, in.Question, evt)
	if err != nil {
		msg := "the agent could not answer: " + err.Error()
		if errors.Is(err, llm.ErrBudgetExceeded) {
			msg = "the daily token budget for this project is used up; try again tomorrow or raise PROJECT_TOKEN_BUDGET"
		}
		return fail(msg)
	}
	if !hasKind(out.Answer.Attachments, "ui_spec") && len(choices) > 0 {
		out.Answer.Choices = choices
	}
	if agent.AnswerNote != "" && !strings.Contains(out.Answer.AnswerMarkdown, agent.AnswerNote) {
		out.Answer.AnswerMarkdown += "\n\n_" + agent.AnswerNote + "_"
	}
	if err := h.Store.FinishAgentRun(ctx, in.ID, out.Answer, out.TokensIn, out.TokensOut, loaded); err != nil {
		return err
	}
	return nil
}

// RunAll generates every registered artifact for one model version, a bounded number in
// parallel. One failing artifact does not stop the others: it is reported as an
// "artifact_failed" event and the rest are stored. The job fails only if every artifact failed.
func (h *Handlers) RunAll(ctx context.Context, j store.Job, emit jobs.Emit) error {
	var p struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(j.Payload, &p); err != nil || p.RunID == "" {
		return jobs.Permanent(errors.New("run_all job has no run_id"))
	}
	projectID, status, err := h.Store.RunProject(ctx, p.RunID)
	if err != nil || projectID != j.ProjectID || status != "done" {
		return jobs.Permanent(errors.New("run_all needs a finished model version of the job's project"))
	}
	ctx = scope.WithProjectID(ctx, projectID)
	tb := tools.New(h.Store, projectID, p.RunID, h.ToolTimeout)
	deps := Deps{ProjectID: projectID, RunID: p.RunID, Store: h.Store, LLM: h.LLM, Tools: tb}

	type task struct {
		agent string
		art   Artifact
	}
	var all []task
	for _, a := range h.Registry.All() {
		for _, art := range a.Artifacts {
			all = append(all, task{a.Name, art})
		}
	}
	var mu sync.Mutex
	done, failed := 0, 0
	var g errgroup.Group
	g.SetLimit(max(h.Concurrency, 1))
	for _, t := range all {
		g.Go(func() error {
			err := h.generate(ctx, deps, t.agent, t.art)
			mu.Lock()
			defer mu.Unlock()
			done++
			if err != nil {
				failed++
				h.Log.Warn("artifact failed", "agent", t.agent, "kind", t.art.Kind, "err", err)
				emit(ctx, "artifact_failed", map[string]any{"agent": t.agent, "kind": t.art.Kind, "msg": err.Error()})
			} else {
				emit(ctx, "artifact_done", map[string]any{"agent": t.agent, "kind": t.art.Kind})
			}
			emit(ctx, "progress", map[string]any{"stage": "artifacts", "done": done, "total": len(all)})
			return nil
		})
	}
	_ = g.Wait()
	emit(ctx, "progress", map[string]any{"stage": "summary", "ok": len(all) - failed, "failed": failed, "total": len(all)})
	if len(all) > 0 && failed == len(all) {
		return fmt.Errorf("all %d artifacts failed", failed)
	}
	return nil
}

// generate runs one artifact generator (panics become errors) and stores its outputs.
func (h *Handlers) generate(ctx context.Context, d Deps, agent string, art Artifact) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("artifact generator panicked: %v", r)
		}
	}()
	outs, err := art.Generate(ctx, d)
	if err != nil {
		return err
	}
	for _, o := range outs {
		if !json.Valid(o.Content) {
			return fmt.Errorf("artifact %s produced invalid JSON", art.Kind)
		}
		if err := h.Store.UpsertArtifact(ctx, d.ProjectID, d.RunID, agent, art.Kind, o.Name, o.Content); err != nil {
			return err
		}
	}
	return nil
}
