# 06 — Frontend agent and Security agent

## Frontend agent: UI specs, not generated HTML
The agent produces a **UI spec JSON** per screen. A fixed React renderer draws it. Generated HTML/JS is never executed.

### UI spec schema (v1)
```json
{
  "screen": "PurchaseOrderForm",
  "title": "Purchase Order",
  "layout": [
    {"type":"section","title":"Header","columns":2,"fields":[
      {"label":"PO Number","widget":"text","readonly":true,"entity_field":"PurchaseOrder.poNumber"},
      {"label":"Vendor","widget":"select","required":true,"entity_field":"PurchaseOrder.vendor"}
    ]},
    {"type":"lines_table","title":"Items","columns":[
      {"label":"Item","widget":"select"},{"label":"Quantity","widget":"number"}
    ],"totals":["Total"]},
    {"type":"action_bar","actions":[{"label":"Save draft"},{"label":"Submit for approval","role":"Requester"}]}
  ]
}
```
Block types: `section`, `lines_table`, `kpi_cards`, `chart` (bar|line, series labels only, sample data shown as placeholder), `data_table` (list screens with filters), `action_bar`. Widgets: `text,number,decimal,date,select,textarea,checkbox,readonly`.

### Rules
- Generation per screen: input = screen + its entity and fields (from SQL) + permissions; LLM decides layout, grouping, and actions. Validate against the schema.
- Every `entity_field` must resolve to a real field. Unresolvable ones are kept but flagged `custom: true` and shown with an "assumed" badge.
- Artifacts: `ui_spec` per screen; `screen_list` (name, kind, entity, roles that can view).
- Q&A: "What does the dashboard look like?" / "How does the PO form look?" returns a markdown description plus a link to the rendered preview, with citations.

## Security agent
Combines **rules in code** with a bounded **LLM review**. It reviews the *design in the documents*, not application code. It must never claim to find code vulnerabilities.

### Rule engine (`internal/security`), each rule returns findings `{rule, severity, subject_type, subject_id, message, recommendation}`
- R1 Every screen is viewable by at least one role.
- R2 No entity is writable by every role (flag unless it is Admin-only by design).
- R3 Fields whose names suggest sensitive data (email, phone, tax id, salary, bank, password, address) are flagged for access control/masking review.
- R4 Transactional entities (those with status/amount/date fields) lack audit fields (`created_by`, `created_at`, approval record) -> recommend audit trail.
- R5 Approval-like actions exist in permissions but only one role holds both create and approve (segregation of duties).
- R6 Roles mentioned in text but absent from permissions.
- R7 Authentication/session/password rules not mentioned anywhere in the docs (`search_docs` finds nothing) -> note as a documentation gap.
- R8 Explicit restrictions in docs (e.g. "prices must not be visible to X") not reflected in permissions.

### LLM review
One pass over the model summary + `search_docs` hits to propose at most N additional findings. Each must reference an existing subject id and cite evidence; otherwise dropped. Severity enum: `high|medium|low|info`.

### Artifacts
`security_findings` (list, sorted by severity, deduplicated), plus a count summary.

## Acceptance criteria
- [ ] UI spec schema validation tests (valid, missing field, unknown widget).
- [ ] The renderer-contract test fixtures (JSON) are shared with the frontend tests.
- [ ] For the sample model, rules R3 (email/phone on Vendor), R5 and R8 (storekeeper must not see prices) each produce the expected finding (golden test).
- [ ] LLM findings that reference unknown ids are dropped (tested).
- [ ] Security agent output includes the disclaimer that it reviews documented design, not code.
