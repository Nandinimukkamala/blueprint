# 04 — Agent runtime, tools, run-all, streaming

## Scope
A generic runner that executes an agent: a system prompt + a set of read-only tools over the project model + a validated output schema. Plus Q&A and "Run all".

## Agent definition
```go
type Agent struct {
    Name         string      // backend | frontend | architecture | security
    SystemPrompt string      // embedded file under internal/agents/prompts/
    Tools        []string    // allow-list of tool names
    Artifacts    []Artifact  // what "Run all" produces (see specs 05, 06)
}
```

## Tools (package `internal/tools`, read-only, all scoped by project/run from context)
`list_modules`, `list_entities`, `get_entity`, `count_entities`, `list_relationships`, `list_roles`, `list_screens`, `get_screen`, `list_permissions`, `search_docs` (full-text over chunks, returns chunk ids + snippets), `get_evidence`, `load_skill` (added in spec 09).
- Tool arguments never include project or run ids. Results are size-limited (paginate or truncate with a "more available" flag).
- Each tool has a JSON schema for its arguments, validated before execution.

## Runner
1. Build messages: system prompt, then the user question. Do not paste the whole model; the agent fetches what it needs through tools.
2. Loop: call LLM -> execute requested tools -> feed results back. Max 6 iterations, per-tool timeout, total token cap per run. On limit, return a clear partial answer.
3. Final output must be JSON: `{"answer_markdown": "...", "citations": [{"type":"entity|field|screen|role|evidence","id":"..."}], "assumptions": ["..."]}` validated with the schema. Every cited id must exist in the project's current model; invalid citations are removed and noted.
4. Counting questions ("how many entities/screens/roles") must be answered via a count tool. Test that the final number equals the SQL count even when the fake LLM tries to answer from "memory".
5. Persist each run in `agent_runs` with question, answer, tokens, status.

## Endpoints
- `POST /api/projects/{id}/agents/{agent}/ask` body `{question, version?}` -> `{run_id}`
- `GET /api/agent-runs/{id}` final result; `GET /api/agent-runs/{id}/events` SSE (`tool_call`, `tool_result` (summary only), `token` optional, `done`, `error`).
- `POST /api/projects/{id}/agents/run-all` -> `{job_id}`; runs all agents' default artifacts in parallel (`errgroup`, bounded), stores them in `artifacts`; progress via `GET /api/jobs/{id}/events`.
- `GET /api/projects/{id}/artifacts?version=` list; `GET /api/artifacts/{id}`.

## Acceptance criteria
- [ ] Scripted fake provider drives a tool loop: tool call -> result -> final answer; tested for happy path, invalid tool args, unknown tool, iteration limit, and invalid citations.
- [ ] A tool cannot read another project's data even if the model passes a foreign id (there is no id argument; tested by attempting via crafted arguments).
- [ ] The count rule above is enforced by a test.
- [ ] SSE stream shows tool calls in order and ends with `done`.
- [ ] Run-all with one failing artifact still completes the others and reports the failure.
