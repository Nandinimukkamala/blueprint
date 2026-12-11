# 01 — Foundation: API, DB, auth, upload, parsing, jobs

## Scope
Go API skeleton, Postgres + migrations, auth, projects, document upload/parse/chunk, a Postgres-backed job queue with worker and persisted progress events, Docker Compose.

## Tasks
1. Project scaffold per `00-overview.md` layout. Config from env with validation at startup. `GET /healthz` (DB ping).
2. Migrations (goose) from `specs/schema.sql`: users, projects, documents, chunks, jobs, job_events first; add the rest in later specs.
3. Auth: `POST /api/auth/register`, `POST /api/auth/login`, `GET /api/me`. argon2id hashing, JWT access token (24h), middleware putting `user_id` in context. Generic error messages on login failure. Rate limit login per IP.
4. Projects: `POST /api/projects`, `GET /api/projects`, `GET /api/projects/{id}`, `DELETE /api/projects/{id}`. A user can only access their own projects (404, not 403, for others').
5. Documents: `POST /api/projects/{id}/documents` (multipart), `GET /api/projects/{id}/documents`, `DELETE /api/documents/{id}`, `GET /api/documents/{id}/chunks`.
   - Max 10 MB, allowed: pdf, docx, md, txt. Check content (magic bytes), not just extension. Reject duplicates by `content_hash` within a project.
   - Parse via `internal/parse` (`Parser` interface per type). Failure sets `status=failed` with a readable `error`.
6. Chunking: split by headings (MD/DOCX) or page + paragraph blocks (PDF). Target roughly 1,200–3,000 characters per chunk, never split mid-sentence if avoidable. Store `heading_path`, `page`, `ordinal`, `text`. Chunks must be reproducible (same file -> same chunks).
7. Jobs: table-backed queue. Worker claims with `SELECT ... FOR UPDATE SKIP LOCKED`, runs N goroutines (config), retries with backoff up to `max_attempts`, marks `done`/`failed`. Jobs write rows to `job_events` (`progress`, `log`, `error`, `done`).
8. SSE endpoint `GET /api/jobs/{id}/events` streaming `job_events` (supports `Last-Event-ID` resume). Only the project owner can subscribe.
9. Docker Compose (api, worker, postgres, web placeholder), Makefile targets, `.env.example`.

## Acceptance criteria
- [ ] `make up` brings up a healthy stack; `make migrate` is idempotent.
- [ ] Register -> login -> create project -> upload `sample/purchase-order-module.md` -> chunks visible via API.
- [ ] Uploading the same file twice returns a clear duplicate error.
- [ ] A user cannot read another user's project or documents (tested).
- [ ] A queued job is picked up by the worker, emits events, and the SSE stream shows them in order; a crashing job is retried then marked failed.
- [ ] Chunker has table-driven unit tests (headings, long paragraphs, empty input, unicode).
- [ ] `make test` passes with no network.
