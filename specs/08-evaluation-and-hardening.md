# 08 — Evaluation, versioning diff, hardening

## Evaluation (what makes the project credible)
- `sample/purchase-order-module.md` has hand-labeled ground truth in `sample/purchase-order-module.expected.json`. Add 1–2 more sample docs (written by the user, not from any employer) with their own expected files.
- `make eval` (explicitly runs the real LLM) analyzes each sample and computes:
  - entity precision / recall / F1 (match by normalized name + aliases),
  - field recall (for labeled key fields), relationship recall, role recall, screen recall,
  - percentage of items with verified evidence, count of `assumed` items, hallucinated items (not in expected and not in `optional_*`).
- Output `eval/results.md` (table per sample + totals + model name + date). Treat this file as README material.
- Default `make test` uses the fake provider and golden outputs only.

## Version diff
- `GET /api/projects/{id}/model/diff?from=&to=` returns added / changed / removed for entities, fields, relationships, roles, screens, permissions (match by normalized name; changed = attribute differences listed).
- UI: diff view with colored badges and a filter (all / added / changed / removed). Model items link back to evidence in each version.

## Hardening checklist
- Upload: size limits, magic-byte checks, zip-bomb guard for DOCX (max decompressed size, entry count), parse timeouts.
- Rate limits per user on auth, upload, analysis and agent endpoints; one active analysis per project.
- Request IDs in logs and error responses; structured logs; no document text in logs.
- Graceful shutdown for API and worker (finish or requeue jobs).
- Security headers, CORS restricted to the web origin, password length policy, constant-time compare where relevant.
- Database: indexes verified with `EXPLAIN` on `search_docs`, evidence lookups and model fetch; transaction around each persist.
- Cost controls visible in UI (tokens used vs budget).
- Docs: `README.md` (what it is, architecture diagram, quickstart, env vars, how to run eval, limitations), `.env.example`, `specs/DECISIONS.md` current.

## Acceptance criteria
- [ ] `make eval` produces `eval/results.md` with real numbers for at least 2 samples.
- [ ] Diff endpoint and UI tested with a modified sample doc (one entity added, one field changed, one relationship removed).
- [ ] DOCX zip-bomb and oversized upload tests pass.
- [ ] A clean clone-equivalent setup (fresh folder, `.env` from example, `make up`) works from the README alone.
