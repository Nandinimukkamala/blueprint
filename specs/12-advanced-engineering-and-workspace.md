# 12 — Advanced engineering and workspace redesign

This file REPLACES the earlier `12-engineering-depth-and-efficiency.md`. Delete that file from `specs/`, add this one, and add `- [ ] 12 Advanced engineering and workspace` to `specs/STATUS.md`. There is no separate spec 13.

Prerequisite: spec 11 is complete (correct permissions, relationships and real evaluation numbers).

## Rules for the whole spec

- Measure first, claim only what you measured. Every efficiency change records a before/after number in `docs/performance.md`.
- Targeted changes, no rewrites. The Workspace is a NEW route (`/projects/:id/workspace`). Reuse the existing renderer, evidence drawer, model API, overrides, role switcher, exports and artifacts. The old tabs stay reachable behind `?legacy=1` until the parity checklist in Part B passes, then they are hidden (not deleted) in the navigation.
- One phase at a time. After each phase run `make test`, `make test-int`, `make e2e-web`, update `STATUS.md` and `DECISIONS.md`, then stop and summarize. Do not run git commands.
- No new agents, no multi-user collaboration, no extra caching layers (Redis etc.) unless a measurement justifies them.

Suggested stop points (each leaves a publishable project): after A1, after B3, after B5.

## Part A — Backend efficiency and depth

### A0 — Baseline (measurement only)

Record in `docs/performance.md`, on the three sample docs, with the real LLM and with the fake provider (to separate our code from LLM time): analysis wall time per stage (parse, map, verify, reduce, validate, persist); LLM calls, tokens, cache hit rate, retries, 429 count; API p50/p95 for `GET model`, `GET evidence`, `POST ask` (200 requests with vegeta or k6); peak memory of API and worker; frontend production bundle size and Lighthouse score. Add Go benchmarks for the chunker, quote verification and reduce/merge, and a pprof endpoint behind a debug flag.

- [ ] Baseline table exists with date and model.

### A1 — Analysis efficiency (biggest win)

1. Incremental analysis: chunks have stable content hashes. On re-analysis, diff against the previous run; reuse stored map outputs for unchanged chunks (keyed by chunk hash + prompt version), send only changed/new chunks to the LLM, then reduce, validate, persist as usual.
2. Token-aware batching: pack by estimated tokens, keep headings with content, never split a table or list.
3. Two-tier models: `LLM_MODEL_MAP` (bulk extraction) and `LLM_MODEL_REDUCE` (merge, permissions pass); record models per stage in the run summary.
4. Adaptive concurrency: AIMD controller (increase on success, halve on 429/timeout, honor `Retry-After`), capped by `ANALYST_CONCURRENCY_MAX`.
5. Retry budget per run so one bad batch cannot exhaust the token budget.

- [ ] Editing one paragraph and re-analyzing makes LLM calls only for affected batches (integration test counting calls with the fake provider).
- [ ] Incremental result equals full-run result on the same text (golden comparison).
- [ ] Adaptive limiter test: scripted 429 bursts reduce then recover concurrency.
- [ ] Before/after recorded for wall time, calls and tokens on a re-analysis.

### A2 — Durable jobs

Leases with heartbeats and a reaper for expired leases; dead-letter state after `max_attempts` with `POST /api/jobs/{id}/retry`; one active analysis per project and a global cap; `Idempotency-Key` on analysis, run-all and upload; graceful shutdown (stop claiming, finish or release in-flight jobs, flush events).

- [ ] Killing the worker mid-analysis: the job completes after lease expiry with no duplicate model version (integration test).
- [ ] Duplicate POST with the same key creates one job. Graceful shutdown test passes.

### A3 — Database and API efficiency

1. Remove N+1 queries in model reads; write an immutable model snapshot (JSONB) per completed run inside the persist transaction and serve `GET model` from it.
2. Versioned responses send `ETag` and `Cache-Control: private, max-age=31536000, immutable`; support `If-None-Match`.
3. `pgx.CopyFrom` for chunks and evidence; one transaction per persist; `EXPLAIN (ANALYZE, BUFFERS)` on the top 5 queries, add indexes where scans appear, record plans in `docs/performance.md`.
4. Keyset pagination, envelope `{items, next_cursor}`.
5. `openapi.yaml` for every endpoint (SSE shapes documented), served at `/api/openapi.yaml`, validated in contract tests.
6. Consistent errors `{error:{code,message,details}}`, request IDs, per-user rate limits with `429` + `Retry-After`.

- [ ] Query count for `GET model` is constant as entity count grows (test).
- [ ] Repeat `GET model?version=` returns `304`. Contract tests fail when responses drift from `openapi.yaml`.
- [ ] p95 for benchmarked endpoints improved or unchanged, numbers recorded.

### A4 — Observability

Prometheus `/metrics` (job duration by stage, queue depth, LLM latency and tokens by model, cache hit ratio, retries, 429s, SSE connections, HTTP latency by route); OpenTelemetry traces (one per analysis, spans per stage and batch, LLM calls as children with model/tokens/cache-hit, never prompt text); structured logs with `request_id`, `job_id`, `project_id`, trace id; a Diagnostics view in the UI per analysis (stage timeline, calls, tokens, cache hits, warnings) read from the run summary and events.

- [ ] Metrics update after an analysis (test). Diagnostics shows a real timeline.
- [ ] No document text or API keys in logs, metrics or traces (sentinel-string test).

## Part B — Workspace redesign (the product feel)

Why: the current UI mirrors the backend (Documents, Analysis, Agents, Artifacts pages). The Workspace organizes around the object the user is working on and the job they are doing.

```
[ Source document ]        [ Canvas: entity graph / screens ]       [ Inspector ]
  highlighted text            selected item in context              Data | Screen | Access | Risks | Evidence
                       ---- Review queue / timeline / diagnostics ----
```

### B0 — Foundations (fold-in of frontend engineering)

1. URL is state: deep links for project, selected item, lens, role view, version, and document position, e.g. `/projects/:id/workspace?item=entity:PurchaseOrder&lens=access&role=Storekeeper&version=3`. Back/forward and shared links restore the same view.
2. Generated API types from `openapi.yaml` (`openapi-typescript`) plus zod validation at the boundary for critical endpoints; remove hand-written duplicates; CI fails when types and spec are out of sync.
3. Code splitting: lazy-load Mermaid, React Flow, AG Grid modules, the UI-spec editor and the prototype player. Bundle budget enforced in CI (fail if initial JS grows more than 10% over the recorded baseline).
4. Web Worker for version diff, export generation and large JSON parsing.
5. Error boundaries per panel with a consistent retry UI.
6. `dependency-cruiser` rules: feature folders may import only from `shared`.

- [ ] Opening a copied deep link in a fresh tab restores the same view (Playwright).
- [ ] Bundle size and Lighthouse score improved vs baseline, numbers recorded. Diff and export no longer cause long tasks above 100 ms.

### B1 — Source mapping (backend, enables the document view)

1. Migration: add `start_offset`, `end_offset` (character offsets within the chunk text) to `evidence`; compute them in the verify stage from the normalized quote match (store NULL if the match is fuzzy and mark `approximate`).
2. `GET /api/projects/{id}/annotations?version=` returns spans `{chunk_id, start, end, subject_type, subject_id, status}` grouped by document and chunk, and `GET /api/documents/{id}/content` returns ordered chunks with text and heading path.
3. Uncovered normative sentences: in code, split chunk text into sentences; a sentence is "uncovered" if no annotation overlaps it AND it contains normative cues (must, shall, should, can, cannot, only, not be visible, approve, required, at least, up to, above, below). Expose them as `possible_gaps` with chunk id and offsets. This is a deterministic heuristic; document its limits in the UI tooltip.

- [ ] Offsets are correct for the sample: a test slices the chunk text at the offsets and recovers the quote (normalized).
- [ ] Sentences like "Prices and amounts must not be visible to the Storekeeper" are either annotated (after spec 11) or listed as uncovered; assert on the sample.

### B2 — Document pane (document-first)

1. Render the source document (virtualized) with annotations underlined by type (entity, field, role, screen, permission) and a distinct dotted style for `assumed`-linked items; text is rendered as escaped text nodes (never HTML).
2. Hover shows a compact card (what it became, status, reason). Click selects the item everywhere (URL `item=`), scrolls the canvas to it, and opens the Inspector.
3. Uncovered normative sentences are marked with a subtle gap indicator; click offers "Create item from this sentence" (manual override) or "Dismiss".
4. Select any text -> "Add as entity / field / role / rule / restriction" or "Attach as evidence to selected item" (stored as overrides with evidence).
5. Keyboard: next/previous annotation, filter by type, jump to an item's first mention.

- [ ] Clicking a highlight selects the item in the graph and Inspector; clicking a graph node scrolls the document to its first quote (Playwright).
- [ ] Manual add-from-selection survives re-analysis (override test).

### B3 — Canvas and Inspector with lenses (agents become lenses)

1. Canvas: entity graph (React Flow, automatic layout with ELK or dagre), grouped by module, minimap, hover highlights neighbors, assumed items amber, filters by module/status; a Screens mode shows thumbnails rendered from UI specs. Keyboard accessible with a list fallback.
2. Inspector lenses for the selected object, one segmented control: Data (fields, relationships, DDL and endpoints for this entity), Screen (UI-spec previews of screens bound to the entity, with the role switcher), Access (permission rows, field restrictions, who can do what), Risks (security findings and gaps filtered to this object), Evidence (all quotes, status, reason). Each lens reads existing artifacts/tools; no new LLM calls on selection.
3. Selecting a role anywhere (URL `role=`) filters Screen and Access lenses and shows "Hidden for <role>: ...".

- [ ] Every artifact formerly reachable only via the Agents/Artifacts tabs is reachable through a lens or the command bar (parity checklist in `DECISIONS.md`).
- [ ] Graph renders the largest sample smoothly; list fallback is keyboard operable.

### B4 — Command bar (Ctrl+K)

1. Navigation: jump to entity, screen, role, document passage.
2. Ask: `POST /ask` accepts `agent: "auto"`. A deterministic router in code picks the agent from the selected lens/object and keyword rules (screen/layout/form -> frontend, count/entity/table/endpoint -> backend, module/diagram -> architecture, risk/permission/secure -> security); ties fall back to the lens of the current selection. The answer opens in an inline panel with attachments (existing attachment kinds) and citations; the answering agent shows as a small tag. History is kept per project.
3. Follow-up chips after answers; recently asked questions listed.

- [ ] "Show me the PO form" renders the screen inline; "how many entities" returns a stat from SQL; routing table is unit tested including ambiguous cases.

### B5 — Review queue and approved baseline

1. Queue: one list of items needing a decision: assumed entities/fields/relationships/permissions/restrictions, cross-document conflicts, gaps (rule-based gaps from spec 11 plus uncovered normative sentences). Each has Accept / Edit / Reject with undo (spec 11 history). Keyboard: J/K move, A/E/R act.
2. Progress: "N of M reviewed" overall and per module; confirmed items become Stated (by reviewer).
3. Approve baseline: table `model_baselines(run_id, approved_by, approved_at, note)`; the header shows the approved version; later analyses show a diff against the baseline (added/changed/removed) and highlight unreviewed new items.

- [ ] A decision persists across re-analysis; baseline approval blocks nothing but is shown in header, diff and exports (test).
- [ ] Queue count equals the number of assumed items plus gaps minus decided ones (test with the sample).

### B6 — Live workspace

During analysis, emit `model_partial` after each saved batch; the graph and document highlights fill in progressively (read-only, labelled "building"). Apply SSE events to the TanStack Query cache instead of refetching; prefetch likely next views on hover; resilient SSE hook (reconnect with `Last-Event-ID`, "reconnecting" state, no duplicate events). Partial data is never used for answers.

- [ ] Playwright with an artificially delayed fake provider: items appear incrementally and final counts match the saved version. Killing and restoring SSE loses and duplicates nothing.

### B7 — Clickable prototype (optional, only after B5)

Derived entirely from the model and labelled "Derived from the document, not real behavior".

1. Flow links: actions in UI specs link to target screens using declared flows when present, else name matching (Submit -> approval screen), else no link.
2. State machine: from status enum values and any transitions stated in the documents (extend analysis with `transitions` + evidence; if none are stated, assume forward order and mark them assumed).
3. Sample data: generated in code from field types with a seeded generator (no LLM).
4. Scenarios: generated by code from permissions + state machine, for example "Create and submit a PO as Requester, then approve as Approver". Step player shows the permission-aware screen for the current role and step; blocked actions explain why with the source quote.
5. Export scenarios as Markdown test cases.

- [ ] On the PO sample the scenario "Requester creates PO, Approver approves" plays end to end; as Storekeeper, price fields stay hidden and Approve is blocked with a quote.

### Parity checklist before hiding legacy tabs

Documents upload/delete, analysis start/cancel/progress, model browse, Ask with attachments, run-all artifacts, exports, versions/diff, security findings, gaps/overrides, skills list, diagnostics. Hide legacy navigation only when every row is verified in the Workspace.

## Part C — Testing, CI and documentation

1. Go fuzz tests for chunker and parsers; property tests for reduce/merge (idempotent, order independent, never loses evidence); integration tests against real Postgres including incremental analysis and lease recovery.
2. Load tests (vegeta or k6): 50 concurrent SSE subscribers and 200 concurrent model reads; no goroutine or connection growth after the run.
3. Playwright: Workspace happy path (upload sample, analyze, document highlights, select item, switch lens and role, command bar ask, review a queue item, approve baseline), plus visual-regression screenshots of a `/design` page (tokens and shared components, light and dark) and axe checks with no serious/critical violations.
4. GitHub Actions workflow file (do not run git; tell the user): Go lint/tests, integration, web lint/build/unit, Playwright, `govulncheck`, `npm audit --omit=dev`, bundle budget; status badge for README.
5. Multi-stage Docker builds, non-root, healthchecks.
6. `ARCHITECTURE.md` and `docs/adr/` with five short records (incremental analysis, evidence verification and offsets, deterministic generators, immutable model snapshots, lenses over agent pages).
7. README: Workspace screenshots/GIF, architecture diagram, evaluation table (from `eval/results.md`), performance table (from `docs/performance.md`), known limitations (reviews documented design not code; heuristics for gaps and prototype; accuracy from small samples). Update `docs/demo.md` with a 2-minute path through the Workspace.

- [ ] CI steps pass locally with documented commands; README numbers match the docs; no claim in the README lacks evidence in the repo.

## Quality bar

No hard-coded colors outside tokens; no console errors on the happy path; every new behavior has a test; no real LLM in `make test`; no `dangerouslySetInnerHTML` with document or model text; every efficiency claim backed by a recorded measurement.
