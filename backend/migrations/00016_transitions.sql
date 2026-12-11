-- +goose Up
-- A state change of an entity's status field, stated in the documents ("a Requester submits a Draft PO for approval").
-- Evidence rows point at it with subject_type = 'transition'. Transitions that no document states are never stored: the prototype assumes them on read.
create table transitions (
  id uuid primary key default gen_random_uuid(),
  run_id uuid not null references analysis_runs(id) on delete cascade,
  entity_field_id uuid not null references entity_fields(id) on delete cascade,
  from_state text not null,
  to_state text not null,
  action text not null default '',
  role_id uuid references roles(id) on delete set null,
  status text not null default 'stated' check (status in ('stated','assumed')),
  assumption_reason text
);
create index transitions_run_idx on transitions (run_id);

-- +goose Down
drop table transitions;
