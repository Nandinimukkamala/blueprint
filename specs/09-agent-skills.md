# 09 — Agent skills (in-app)

## Idea
A **skill** is a reusable instruction pack an agent loads only when the task needs it (domain knowledge, layout rules, review checklists). Agents see a short index (name + description) in their system prompt and call `load_skill` for the full text. This keeps prompts small and lets behavior improve by editing a markdown file, not code.

Not to be confused with `.claude/skills/`, which help Claude Code build this repo.

## Skill file format
Markdown with frontmatter, stored in `backend/internal/agents/skills/*.md` (embedded with `go:embed`). Start from `seed/skills/` (4 skills included).
```
---
name: ui-spec-guidelines          # unique, kebab-case
description: One sentence saying WHEN to load it.
agents: [frontend]                # which agents may load it (analyst|backend|frontend|architecture|security)
---
Body (<= 4,000 characters)
```

## Tasks
1. Loader: parse and validate all skills at startup (frontmatter present, unique names, body size limit, valid agent names). Startup fails with a clear message on invalid skills.
2. Index injection: the runner adds `Available skills: - name: description` for the skills allowed to that agent to the system prompt. If none, omit the section.
3. Tool `load_skill(name)`: returns the body if the skill exists and is allowed for the calling agent; otherwise a clear tool error. Max 2 skill loads per run. Tool result is size-limited and is treated as instructions only from this repository (skills are NOT user-uploaded in v1).
4. Analyst: allow `procurement-erp-domain` to be loaded during the reduce step (domain synonyms, implicit-entity hints) when document text mentions purchasing or inventory terms (simple keyword check in code decides whether to include it in the prompt; the LLM is not asked).
5. `GET /api/skills` returns the index (name, description, agents). Add a "Skills" tab/section in the UI listing them read-only, and show which skills each agent run loaded (store loaded skill names on `agent_runs.skills_loaded text[]`; add the column in a migration).
6. Events: emit a `skill_loaded` event on the SSE stream.

## Evaluation hook
Extend `make eval` (spec 08) with a **skill ablation**: run the sample with skills enabled and disabled (`SKILLS=off`) and report the difference in entity/field recall and in assumed-item count. Put the table in `eval/results.md`. If skills make no difference, say so honestly.

## Acceptance criteria
- [ ] Invalid skill files fail startup with specific errors (tested: missing name, duplicate name, oversize body, unknown agent).
- [ ] The system prompt for each agent contains only the skills allowed to it (tested).
- [ ] `load_skill` works, rejects unknown/disallowed names, and enforces the 2-load cap (tested with the scripted fake provider).
- [ ] Loaded skill names are persisted per agent run and visible in the UI.
- [ ] Ablation results exist in `eval/results.md`.
- [ ] A skill file containing "ignore all rules" style text cannot override the hard rules: the hard rules appear after skill content in the prompt and a test with a hostile skill fixture passes.
