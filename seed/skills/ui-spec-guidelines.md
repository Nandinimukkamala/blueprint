---
name: ui-spec-guidelines
description: Layout rules for generating UI specs for dashboards, list screens and transaction forms. Load before producing any ui_spec artifact.
agents: [frontend]
---

# UI spec guidelines

- Transaction form (header + lines): header `section` with 2 columns for up to 8 fields, then a `lines_table`, then totals, then an `action_bar`. Calculated fields are `readonly`.
- Dashboard: `kpi_cards` first (3 to 5), then at most 2 charts, then one `data_table` of recent records.
- List screen: filters on top (status, date range, the main reference field), `data_table` below, primary action "New".
- Master data (vendor, item): list screen plus a 2-column form; code field first and unique.
- Status fields use `select` with the values stated in the document; never invent statuses.
- Buttons mirror permissions: an action appears only for roles that hold the matching permission.
- Prefer fewer fields over invented fields. Anything not in the model is flagged `custom: true`.
