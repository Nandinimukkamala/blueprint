# 00 — Overview

## Goal
Given uploaded project documents, produce a trustworthy, inspectable model of the application being described, and let specialist agents answer questions about it ("how many entities are there?", "what does the PO form look like?", "draw the module diagram", "what are the security gaps?").

"Trustworthy" means: every item in the model links to a quote in a source document and is marked `stated` (the document says it) or `assumed` (the AI inferred it, with a reason).

## Users and flow
1. User registers/logs in and creates a project.
2. Uploads one or more documents (PDF, DOCX, MD, TXT).
3. Starts an analysis. A background job builds the project model, streaming progress.
4. User opens the Model view, or picks an agent (Backend, Frontend, Architecture, Security) and asks a question, or clicks "Run all" to generate every artifact.
5. Every answer and artifact shows citations; clicking one opens the source passage.
6. Re-uploading/changing documents and re-analyzing creates a new model version that can be diffed against the previous one.

## Architecture
```
React app  <--REST + SSE-->  Go API  --->  Postgres (data, chunks, jobs, cache)
                               |
                          Go worker (same binary or cmd/worker)
                               |-- parse + chunk
                               |-- analyst pipeline (map -> reduce -> validate -> persist)
                               |-- agent runner (tools over the project model)
                               `-- LLM client interface --> Gemini (default) | Fake (tests)
```

## Principles
1. The **project model** (SQL tables) is the source of truth. Agents read it through tools; they do not re-read raw documents for facts the model already holds.
2. **Code for exact things, LLM for interpretation.** Counts, diagrams (Mermaid), DDL and folder trees come from deterministic code.
3. **Evidence + status** on every model item (`stated` / `assumed` + reason).
4. **Validate everything** the LLM returns (JSON schema + referential checks + quote-is-substring check).
5. **Documents are untrusted data** (prompt-injection resistant).
6. **LLM behind an interface**, with a fake provider for tests.
7. **Skills on demand:** reusable instruction packs loaded by agents only when needed (spec 09), never user-uploaded in v1.
8. **Long work = a job** with persisted progress events (SSE).
9. **Efficient by default:** parallel extraction, content-hash caching, retries with backoff, per-project token budget.

## Stack (do not add more without recording a decision)
| Area | Choice |
|---|---|
| Go | 1.22+, `chi` router, `pgx/v5`, `sqlc`, `goose` migrations, `log/slog` |
| Auth | argon2id (`golang.org/x/crypto/argon2`), JWT HS256 (`golang-jwt/jwt/v5`) |
| Validation | `santhosh-tekuri/jsonschema` for LLM output schemas |
| Concurrency | `golang.org/x/sync/errgroup`, `golang.org/x/time/rate` |
| DB | Postgres 16, full-text search (`tsvector`) for `search_docs` (no vector DB in v1) |
| Parsing | MD/TXT native; DOCX via zip+XML; PDF via a pure-Go library or `pdftotext` in the Docker image (decide, record) |
| Frontend | React 18, TypeScript (strict), Vite, TanStack Query, AG Grid Community, Mermaid, Vitest + React Testing Library |
| Ops | Docker Compose (api, worker, postgres, web), `.env.example`, Makefile |
| LLM config | env: `LLM_PROVIDER` (`gemini`\|`fake`), `LLM_API_KEY`, `LLM_MODEL`, `LLM_RPM`, `PROJECT_TOKEN_BUDGET` |

## Repo layout
```
blueprint/
  CLAUDE.md
  specs/
  sample/                      sample doc + expected labels for evaluation
  backend/
    cmd/api/  cmd/worker/
    internal/
      config/ httpapi/ auth/ store/ parse/ jobs/
      llm/ analyst/ agents/ (prompts/, skills/) tools/ render/ security/ eval/
    migrations/
  frontend/
  docker-compose.yml  Makefile  .env.example
```

## Non-goals (v1)
Real code generation for the user's application, real vulnerability scanning of code, multi-tenant orgs/billing, OCR for scanned PDFs, vector embeddings.

## Work order (thin slice first)
01 foundation -> 02 llm layer -> 03 analyst (entities only first) -> answer "how many entities?" from SQL end to end. Only then the other agents and the full UI.

## Definition of done (whole project)
- `make up` starts everything; sample doc analyzes end to end with a real LLM.
- `make test` passes without network access.
- `make eval` prints precision/recall on the sample and writes `eval/results.md`.
- No secrets in the repo; `.env.example` complete.
