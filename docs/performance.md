# Performance baseline (spec 12, A0)

Measured on 2026-12-03. Machine: Intel i5-6200U (2 cores/4 threads), Docker Compose stack, Postgres 18.
Real model: `gemini-3.5-flash-lite`, `LLM_RPM=60`, `LLM_CONCURRENCY=8`, 2 worker slots. The LLM cache was emptied first, so these are cold runs.
Reproduce: `make perf` (real model, costs tokens), `make bench` (no network).

Nothing here is an optimisation yet: it is the "before" for A1-A3.

## 1. Analysis, real model, per stage

One batch per sample (each sample fits in one batch), so `map` is one LLM call. Stage times are the gaps between `progress` events in `job_events`.
There is no separate `verify` stage: quote verification runs inside the map step and is far below the timer resolution of the events (see the benchmark in section 2).

| Sample | Upload + parse | plan | map (LLM + verify) | reduce | validate | permissions (LLM) | persist | Total |
|---|---|---|---|---|---|---|---|---|
| purchase-order-module | 11 ms | 24 ms | 11.27 s | 4 ms | 2 ms | 2.46 s | 69 ms | 14.1 s |
| hr-leave | 11 ms | 17 ms | 8.43 s | 3 ms | 1 ms | 2.45 s | 56 ms | 11.1 s |
| inventory | 4 ms | 5 ms | 6.98 s | 1 ms | 2 ms | 2.13 s | 42 ms | 10.1 s |

Totals above are what a client sees (they include up to 0.5 s polling). Share of time in the LLM: about 99%. Our own code (plan + reduce + validate + persist) is under 0.1 s per sample.

| Sample | LLM calls | Tokens in | Tokens out | Cache hits | Failed batches | Warnings |
|---|---|---|---|---|---|---|
| purchase-order-module | 2 | 1,962 | 4,485 | 0 | 0 | 1 (permission downgraded: quote not verifiable) |
| hr-leave | 2 | 1,655 | 4,826 | 0 | 0 | 0 |
| inventory | 2 | 1,484 | 3,544 | 0 | 0 | 0 |

Cache hit rate on these cold runs: 0%. Retries and LLM 429 counts were **not measured** in this A0 run (the counters were added in A1, section 7). `failed_batches` was 0, so no batch was skipped.

## 2. Our code only (fake provider, Go benchmarks)

`make bench`, Intel i5-6200U, purchase-order-module sample with the fake provider and an in-memory cache.

| Benchmark | Time/op | Memory/op | Notes |
|---|---|---|---|
| `parse.BenchmarkParseAndChunk` | 87 µs | 33 KB, 91 allocs | 34.6 MB/s |
| `model.BenchmarkFindQuote` | 1.70 ms | 3.1 MB, 52 allocs | quote at the end of a 60 KB chunk; allocates 50x the input, a candidate for A1 |
| `analyst.BenchmarkRunFake` (whole pipeline) | 9.1 ms | 5.7 MB, 43k allocs | plan 0.05 ms, map+verify 5.7 ms, reduce 0.70 ms, validate 0.03 ms, permissions about 2.7 ms |

Conclusion: with a real model, wall time is the LLM. A1 should therefore cut LLM calls and tokens (incremental analysis, batching), not Go code.

## 3. API latency (real stack, 200 requests, 8 concurrent)

Single user, localhost. The first table is the A0 baseline (inventory sample's model, 2026-12-03, real provider). The second is the corrected run (2026-12-04) on the large model that the stress document produces (144 entities, section 7), with `LLM_PROVIDER=fake` and `USER_RPM=100000` so that `POST ask` is not throttled and enqueues jobs that cost nothing.

| Endpoint | Model | 2xx | p50 | p95 |
|---|---|---|---|---|
| GET model | small (A0) | 200 | 21.8 ms | 43.2 ms |
| GET evidence | small (A0) | 200 | 2.7 ms | 8.1 ms |
| GET model | stress, 144 entities | 200 | 89.8 ms | 147.3 ms |
| GET evidence | stress | 200 | 4.0 ms | 10.9 ms |
| POST ask (enqueue only) | stress, fake provider | 200 of 200 (all 202) | 8.7 ms | 13.4 ms |

The A0 `POST ask` row (30 of 200 accepted, 170 x 429 from the per-user limit) is superseded by the last row.

**Full answer time, real model** (`gemini-3.5-flash-lite`, stress model, 10 different questions asked one at a time, 8 s apart, polled every 250 ms):
10 of 10 answered, p50 **5.8 s**, p95 **11.9 s** (range 0.3 s for a count question that needs no model, to 11.9 s). Per question: 0.3, 3.6, 3.8, 5.3, 5.6, 5.8, 7.1, 8.1, 10.6, 11.9 s.
Without the 8 s pause, a first attempt answered 5 of 10 and the other 5 failed: the provider answered "quota exceeded" (HTTP 429) for longer than the 4 tries (about 3.5 s of backoff in total) last. The provider's own limit is lower than `LLM_RPM=60`, so a user who asks questions in quick succession can see failures. Not fixed in A1.

Tool: `backend/cmd/perf` (standard library only; `-answers`, `-pause`, `-project`, `-email`, `-password`, `-incremental` flags).

## 4. Memory

Sampled once per second with `docker stats` during the whole run above (3 analyses plus the load test).

| Process | Peak |
|---|---|
| api | 71.9 MiB |
| worker | 8.9 MiB (sampling stopped right after the load test, while the 30 ask runs may still have been running, so treat as a lower bound) |

## 5. Frontend

`npm run build` (Vite), 2026-12-03.

| Item | Size | gzip |
|---|---|---|
| Initial JS (`index-*.js`, the only script in `index.html`), A0 measurement | 1,514,053 B (1.44 MiB) | 430,534 B |
| Initial CSS | 12,738 B | 3,546 B |
| Whole `dist/` | 7,188 KB, 86 files | |

Mermaid, ELK, cytoscape and the diagrams already load as separate chunks. This is the A0 measurement (2026-12-03). By the start of B0 (2026-12-04), right before the code split, the same entry chunk measured **1,602,433 B**; that is the pre-split size used everywhere else in this file (the 88 KB difference was not attributed to a change). **The bundle budget is not based on either number**: its baseline is the post-split size (section 9), 329,514 B, so it guards against regrowth after the split, not against the pre-split size.

### Page load, measured in Chromium with Playwright (replaces Lighthouse)

`make e2e-perf` (`frontend/e2e/perf.spec.ts`). Headless Chromium on the same machine, no CPU or network throttling, built bundle served by nginx in the web container, 5 runs, median. LCP, long tasks (over 50 ms) and load times come from the browser's own `PerformanceObserver` and Navigation Timing.
Run-to-run spread is real: the login page's LCP was 152 ms in one run and 179 ms in the next.

| Page | FCP | LCP | DOMContentLoaded | load | Long tasks |
|---|---|---|---|---|---|
| Login, cold (new browser context) | 179 ms | 179 ms | 139 ms | 139 ms | 0 |
| Project page after reload, warm HTTP cache | 206 ms | 254 ms | 181 ms | 181 ms | 0 |
| Open the Explore tab with a 40-entity fixture model (click to first entity visible) | | | | | 124 ms median, no long task |

These numbers say the page loads fast on a developer machine with the 1.4 MiB bundle; they do not say anything about a slow phone. The 5-run medians are small samples. The Explore row uses a fixture model (no analysis, no LLM). Lighthouse itself was not used because it is not a project dependency.

## 6. Debug profiling

Set `PPROF_ADDR=127.0.0.1:6060` in `.env` and run `make up`. The api and worker then serve `/debug/pprof/` on that address inside the container only (the port is not published). Example:

    docker compose exec api wget -qO /tmp/cpu.out 'http://127.0.0.1:6060/debug/pprof/profile?seconds=10'

It is off when `PPROF_ADDR` is empty (the default).

## 7. A1: incremental re-analysis, token-aware batching, adaptive concurrency

**Test document:** `perf/stress-document.md`, 136 KB, 144 entities, 24 modules, **synthetic and for performance testing only** (generated by `go run ./cmd/stressdoc`; see `perf/README.md`). `perf/stress-document.edited.md` differs in one paragraph (the middle entity). The measurement: analyse the first file cold (LLM cache emptied), delete it, upload the edited file, analyse again. `go run ./cmd/perf -incremental a,b`.
Real model, 2026-12-04, one run each (LLM output and provider rate limits vary from run to run: treat differences under about 20% as noise).

| Run | Wall | LLM calls | Tokens in | Tokens out | Batches | Reused | Retries | 429s | Limit halved |
|---|---|---|---|---|---|---|---|---|---|
| **Before** (greedy 24,000-character batches; LLM cache only), cold | 110.8 s | 20 | 238,000 | 117,615 | 7 | 0 | 1* | 0* | n/a |
| **Before**, re-analysis of the edited file | 75.1 s | 16 | 174,482 | 84,706 | 7 | 0 (2 cache hits) | | | n/a |
| **After**, cold | 143.0 s | 29 | 301,583 | 185,300 | 10 | 0 | 6 | 4 | 3 |
| **After**, re-analysis of the edited file | **52.9 s** | **5** | **54,788** | **25,181** | 10 | **9** | 0 | 0 | 0 |

\* the "before" code had no counters; these two come from the worker log (`llm call failed, retrying`) over both runs.

Re-analysis after one edited paragraph: wall time -30%, LLM calls -69% (16 to 5), input tokens -69%, output tokens -70%.
**Cold analysis got worse**: wall time +29%, calls +45%, input tokens +27%, output tokens +58%. Two causes, not separated by a controlled run: batches are smaller on average (about 60% of the limit, 10 instead of 7), so more entities are merged across batches and the merge step asks the model about more pairs; and the "after" cold run met 4 provider 429s (quota) where the "before" run met none, so part of the wall-time difference is the provider's mood on the day, not our code. It is the price of batches whose boundaries survive an edit.

Why the old code reused almost nothing: the LLM cache keys on the whole prompt, so it only helps when a batch has exactly the same chunks. With greedy packing one edit moves every later boundary, so only 2 of 16 calls were cache hits.

**Batching, simulated without the model** (the stress document, 6,000-token limit, one edit of +20 words in each of 21 different chunks, one at a time; how many batches change):

| Rule | Batches | Average size | Batches changed by one edit |
|---|---|---|---|
| Greedy (first-fit, the "before" code) | 7 (real run) | up to 6,000 | not simulated; in the real run 14 of 16 calls were new after the edit |
| Cut at 1/3 of the limit, hash digit 0-5 | 14 | 2,765 | avg 1.43, worst 3 |
| Cut at 1/2 of the limit, hash digit 0-3 | 10 | 3,871 | avg 1.43, worst 7 |
| **Cut at 1/2 of the limit, hash digit 0-7 (used)** | 11 | 3,519 | avg 1.43, worst 4 |

Real runs of two of these rules on the stress document: the 1/3, 0-5 rule gave 15 batches, cold 140.0 s / 31 calls, and a re-analysis of 31.3 s / 3 calls / 14 of 15 batches reused. The rule in use gave the table above. A first real run used a cut at 1/2 of the limit with hash digits 0, 3, 6, 9, c (5 of 16): 9 batches, only 6 reused (3 changed instead of 1), 11 calls, 85.9 s on re-analysis.

**Adaptive concurrency:** in the "after" cold run the provider answered 4 times with 429; the limit was halved 3 times (a burst counts once per second), every batch still finished (0 failed batches), and the 6 retries all succeeded. Whether this beats the old fixed limit on wall time was **not measured**: there was no 429 in the "before" run to compare. The behaviour itself (8 to 4 to 2 to 1 on a burst, back to 8 on success, Retry-After honoured by every caller) is covered by unit tests with scripted 429s.

**Not done in A1:** two-tier models (`LLM_MODEL_MAP` / `LLM_MODEL_REDUCE`) and the per-run retry budget (items 3 and 5 of the spec) were not part of this step.

## Not measured

- Verify as its own stage (it is not a separate step in the pipeline).
- Lighthouse score (replaced by the Playwright numbers above).
- A cold analysis under identical provider conditions before and after A1 (see the note above).
- Whether adaptive concurrency shortens wall time when the provider throttles.

## 8. A3: database and API efficiency (measured 2026-12-04)

Same machine as above. Synthetic model of 144 entities (6 fields, 2 evidence each, 143 relationships, 144 permissions; `bigModel` in `backend/internal/store/bench_integration_test.go`, **performance testing only**). It is not the stress document's model, so compare these numbers with each other, not with section 3.

**What changed:** the model of a finished run is stored as one JSONB snapshot in the same transaction that persists the run; `GET model` reads it and applies overrides. Evidence rows (and chunks on upload) go in with `COPY`. Two indexes were added after `EXPLAIN` (`screen_fields(screen_id)`, `evidence(run_id)`).

| Measurement | Before | After | How |
|---|---|---|---|
| Read the model, DB layer only | 57.4 ms | 6.7 ms | `go test -tags integration -bench ReadModel144 -benchtime 30x ./internal/store` ("before" = the old build-in-SQL path) |
| `GET model`, p50 / p95, 200 requests, 8 concurrent, real stack | 240.5 / 367.6 ms and 237.1 / 329.5 ms (two runs) | 38.1 / 55.1 ms and 43.1 / 67.3 ms (two runs) | `go run ./cmd/perf -project ... -ask-load=false`; "before" was produced on the same build by a trigger that discards the snapshot, so it includes one extra small UPDATE per request |
| `GET evidence`, p95 | 4.4 and 7.3 ms | 13.7 and 8.2 ms | same runs; unchanged within noise (the endpoint was not touched) |
| `PersistRun`, 144 entities | 702 ms | 634 ms | `-bench PersistRun144 -benchtime 30x`; "before" = per-row evidence inserts and no snapshot; "after" includes building the snapshot (about 57 ms) |

`PersistRun` is still about 0.6 s: the time is the per-row `INSERT ... RETURNING` of fields, entities and permissions (about 2,000 statements), which need their generated ids. Not changed.

**Query count of a model read** is constant (test `TestModelReadQueryCountIsConstant`: same count for a 5-entity and a 150-entity model). It was already one SQL statement before A3 (correlated subqueries, not an N+1 in Go), so there is no "before" count to improve on.

**ETag:** `GET model` sends a strong ETag (hash of the body) and answers `If-None-Match` with 304. The response cannot be `immutable`: overrides apply to every version, so the body can change (see DECISIONS). The saving of a 304 is the transfer and JSON parse, not the database read. Not measured separately.

**EXPLAIN (ANALYZE, BUFFERS)** on the dev database (small: 332 chunks, 963 evidence rows, 25 runs), for the five queries that run most: latest run lookup, `ChunksForProject`, evidence detail, job claim, evidence per entity inside the model build. All five execute in under 1 ms. The job claim uses `jobs_claim_idx`, the evidence lookups use `evidence_subject_idx`, the chunk fetch uses `chunks_document_id_ordinal_key`. The two seq scans in the plans (`analysis_runs`, `entities` by run) are on tables of 25 and 713 rows, where the planner prefers a scan; both have a covering unique index (`(project_id, version)`, `(run_id, name)`) that it will use as they grow. Two columns had no index at all and were added: `screen_fields.screen_id` (read for every screen, and for cascades) and `evidence.run_id` (run deletes). Their effect was **not measured**, the tables are too small here. Full plans are in `docs/explain-a3.txt`.

**Not measured:** p95 of the list endpoints after pagination; behaviour with more than one user; the cost of the idempotency middleware.

## 9. B0 frontend foundations (2026-12-04)

Entry chunk (`dist/assets/index-*.js`): **1,602,433 B -> 329,514 B** (-79%) after the project sections became lazy chunks (AG Grid moved out of the first load; Mermaid and React Flow were already lazy). `make build-web` now fails if the entry chunk exceeds 110% of `frontend/scripts/bundle-baseline.txt` (post-split baseline 329,514 B, limit 362,465 B). The entry chunk measured 338,461 B on 2026-12-07 (after B1 to B7), 2.7% over the baseline and inside the limit.

Same `make e2e-perf` setup as section 5, one run of 5 after the change:

| Page | FCP | LCP | Long tasks | Before |
|---|---|---|---|---|
| Login, cold | 196 ms | 196 ms | 1 (52 ms) | 179 / 179 ms, 0 |
| Project page after reload | 169 ms | 292 ms | 0 | 206 / 254 ms, 0 |
| Explore tab click to first entity | | | | **328 ms median, was 124 ms** |

Read it plainly: the first load carries less code, but on localhost with a warm cache that does not show up as a faster login or project page (the differences are inside the run-to-run spread noted above), and opening a section now pays for a chunk fetch, so Explore got slower (124 -> 328 ms). The saving is real for a cold network or a slow device; this setup does not measure that. Lighthouse was not used (not a dependency).

Not measured: long tasks from export before and after the worker move. The export code now runs in a Web Worker (`src/export/export.worker.ts`), but I did not time it against the old inline version, so "no long tasks above 100 ms" is not claimed. Version diff is computed by the Go API, not in the browser, so it has nothing to move.

