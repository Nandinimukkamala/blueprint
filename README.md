# Blueprint

Blueprint turns project documents (requirements, BRDs, module descriptions) into a structured, evidence-linked **project model**: modules, entities, fields, relationships, roles, screens and permissions. Specialist agents (Backend, Frontend, Architecture, Security) then answer questions and generate artifacts from that model: an ER diagram, DDL, API endpoints, folder trees, UI previews and a security review.

Every item in the model links to a quote in a source document and is marked `stated` (the document says it) or `assumed` (the AI inferred it, with a reason). Counts, diagrams, DDL and folder trees come from deterministic Go code, not from the LLM.

## Architecture

```
React app  <--REST + SSE-->  Go API  --->  Postgres (data, chunks, jobs, LLM cache)
(nginx)                        |
                          Go worker
                               |-- parse + chunk (PDF, DOCX, PPTX, MD, TXT)
                               |-- analyst pipeline (map -> reduce -> validate -> persist)
                               |-- agent runner (tools over the project model)
                               `-- LLM client interface --> Gemini | fake (tests)
```

- `backend/` Go (chi, pgx, goose). `cmd/api`, `cmd/worker`, `cmd/migrate`, plus `cmd/llmcheck` and `cmd/eval` for real-model runs.
- `frontend/` React 18 + TypeScript (strict), Vite, TanStack Query, AG Grid, Mermaid.
- `sample/` example documents with hand-labeled expected results; `eval/results.md` holds the latest scores.
- `specs/` the build specs, `STATUS.md` (what is done) and `DECISIONS.md` (why).

## Quickstart

You need Docker with Compose and `make`. Nothing is installed outside this folder: data is in `.data/`, caches in `.cache/`, secrets in `.env`.

```bash
cp .env.example .env
```

Edit `.env`: set `POSTGRES_PASSWORD` and `JWT_SECRET` (at least 32 random characters, for example from `openssl rand -hex 32`). Then:

```bash
make up
```

Open <http://127.0.0.1:18081> (`WEB_PORT`), register, create a project, upload a document (try `sample/purchase-order-module.md`) and press **Analyze documents**.

`make up` starts Postgres, the API, the worker and the web container, and applies the database migrations. `make down` stops everything.

### Using a real model

The default `LLM_PROVIDER=fake` has no scripted answers, so an analysis in the compose stack fails with "batches failed". To analyze for real, set these in `.env` and run `make up` again:

```
LLM_PROVIDER=gemini
LLM_API_KEY=<your key>
LLM_MODEL=<a model your key can use>
```

Check the key and model first with `make llmcheck PROMPT="say hi"`. The key stays in `.env`; nothing is hard-coded.

## Configuration

All configuration is environment variables (see `.env.example`).

| Variable | Default | Meaning |
|---|---|---|
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB`, `POSTGRES_PORT` | see example | Postgres credentials and the published port (127.0.0.1 only) |
| `JWT_SECRET` | none | Required, 32+ characters. Signs login tokens |
| `API_PORT`, `WEB_PORT` | 18080, 18081 | Published ports (127.0.0.1 only) |
| `WORKER_COUNT` | 2 | Parallel jobs per worker |
| `LOGIN_RPM` | 10 | Login and register attempts per minute per IP |
| `USER_RPM` | 30 | Upload, analysis and agent requests per minute per user (0 = unlimited) |
| `SKILLS` | on | `off` disables agent skills (instruction packs agents load with `load_skill`; see `backend/internal/skills/files/`) |
| `WEB_ORIGIN` | empty | Browser origin allowed by CORS; empty = same-origin only (the nginx container needs none) |
| `LLM_PROVIDER`, `LLM_API_KEY`, `LLM_MODEL` | fake, empty, empty | The model. `gemini` needs a key and a model |
| `LLM_RPM`, `LLM_CONCURRENCY` | 60, 8 | Model request rate and parallelism |
| `PROJECT_TOKEN_BUDGET` | empty | Tokens per project per day (empty or 0 = unlimited). Shown on the Analysis tab |
| `ANALYST_*` | see example | Batch size, parallelism, failure tolerance, entity-merge threshold |
| `AGENT_*` | see example | Steps and tokens per question, tool timeout, parallelism |

## Make targets

| Target | What it does |
|---|---|
| `make up` / `make down` | Start or stop the whole stack |
| `make test` | Go unit tests (no network, no database, fake model) |
| `make test-int` | Integration tests against a throwaway database in the compose Postgres (`RUN=TestName` to pick one) |
| `make lint` | `go vet` and `gofmt` check |
| `make test-web`, `make lint-web`, `make build-web` | Frontend tests, typecheck + eslint, production build |
| `make dev-api`, `make dev-worker`, `make dev-web` | Run the pieces locally (Vite on :5173) |
| `make llmcheck PROMPT="..."` | One real model call, to check the key and model |
| `make eval` | Real-model evaluation (below) |
| `make e2e-web` | Browser tests (Playwright, including axe accessibility checks) against the running stack |
| `make e2e-timing` | Times sample document to finished model with the real model (on demand) |
| `make clean-test-data` | Deletes the accounts the browser tests and `make eval` create (and their projects) from the dev database |
| `make secrets-scan` | Fails if a key-shaped string or a value from `.env` is anywhere in the tree |

Go and npm always run through `make`, which keeps their caches in `.cache/`.

## Evaluation

`make eval` analyzes every `sample/*.md` that has an `*.expected.json` with the **real model** (the stack must be up with `LLM_PROVIDER=gemini`) and writes `eval/results.md`: entity precision/recall/F1, key-field, relationship, role and screen recall, the share of items with verified evidence, the number of `assumed` items, hallucinated items and tokens. It uses a throwaway user and costs a few model calls per sample. `make test` never calls a real model.

Latest run (`gemini-3.5-flash-lite`, 5 samples, 2026-12-03; per-sample table in `eval/results.md`). Each cell is precision / recall / F1, pooled over all samples:

| entities | fields | relationships | roles | screens | permissions | restrictions |
|---|---|---|---|---|---|---|
| 0.97 / 0.93 / 0.95 | 0.90 / 0.90 / 0.90 | 1.00 / 0.64 / 0.78 | 1.00 / 1.00 / 1.00 | 1.00 / 1.00 / 1.00 | 0.57 / 0.67 / 0.62 | 0.33 / 1.00 / 0.50 |

| Invented items | Quote failures | Assumed |
|---|---|---|
| 1% | 4% | 6% |

`eval/baseline.json` holds the F1 per category of an accepted run; `make eval` fails if any category drops more than 0.05 below it (`make eval-baseline` accepts the current run as the new baseline).

The samples are small and fictional, so treat the numbers as a regression check for this pipeline, not as a general accuracy claim. Known weak spots: relationship recall on hr-leave and inventory (0.17 and 0.33), permission and restriction precision on inventory, and the entities DoctorSchedule (clinic) and ApprovalDecision (hr-leave), which the model misses.

A 5-minute walk-through of the product is in `docs/demo.md`.

## Comparing versions

Each analysis creates a new model version. The **Versions** tab compares any two finished versions (added, changed, removed per entity, field, relationship, role, screen and permission, with a filter and links to the evidence). The API is `GET /api/projects/{id}/model/diff?from=1&to=2`. Because the model is regenerated by an LLM, two runs over the same text can differ in wording; the diff then lists those as changes.

## Security and limits

- Uploads: size limit (`MaxUploadMB`, 10 MB), content sniffing by magic bytes, DOCX zip-bomb guard (at most 2000 entries and 20 MB of body text), parse timeout.
- One analysis per project at a time. Rate limits per IP (auth) and per user (upload, analysis, agents).
- Every response has `X-Request-Id`, and error bodies repeat it as `request_id`; logs never contain document text.
- API responses carry `nosniff`, `X-Frame-Options: DENY`, a locked-down CSP and `no-store`; the web container sets a CSP for the app. Passwords are hashed with argon2id.
- Document text is untrusted data: it is never treated as instructions or concatenated into SQL, and all model output is validated against a JSON schema before it is stored.

## Limitations

- Only Gemini is implemented as a real provider; model names change, so check yours with `make llmcheck`.
- The model is non-deterministic: re-analyzing the same documents can word descriptions differently.
- The LLM response cache is keyed by request, so an identical re-analysis is served from cache (cache hits are free and show as 0 tokens).
- UI previews are inert pictures of the generated layout, not working forms. Charts are placeholders.
- A worker that dies mid-job leaves its run marked `running` until the job is retried or fails.
- Single-node design: rate limits are in memory per API process.

## Working on it with Claude Code

Open this folder in Claude Code. `CLAUDE.md` holds the working rules, `specs/00-overview.md` the architecture, and `specs/STATUS.md` what is built. Specs are implemented one at a time in numeric order. `.claude/skills/` helps Claude Code build the repo; `seed/skills/` holds starter content for the product's own in-app skills (spec 09).

## License

MIT, see [LICENSE](LICENSE).
