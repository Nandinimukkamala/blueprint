-- +goose Up
-- Field-level access: a role must not see (hidden) or not change (readonly) one field of an entity.
-- Evidence rows point at it with subject_type = 'field_restriction'.
create table field_restrictions (
  id uuid primary key default gen_random_uuid(),
  run_id uuid not null references analysis_runs(id) on delete cascade,
  role_id uuid not null references roles(id) on delete cascade,
  entity_field_id uuid not null references entity_fields(id) on delete cascade,
  restriction text not null check (restriction in ('hidden','readonly')),
  status text not null default 'stated' check (status in ('stated','assumed')),
  assumption_reason text
);
create index field_restrictions_run_idx on field_restrictions (run_id);

alter table model_overrides drop constraint model_overrides_subject_type_check;
alter table model_overrides add constraint model_overrides_subject_type_check
  check (subject_type in ('module','entity','field','relationship','role','screen','permission','field_restriction'));

-- A question can be asked as a role: the agent then sees the model with that role's hidden fields removed.
alter table agent_runs add column as_role text not null default '';

-- +goose Down
alter table model_overrides drop constraint model_overrides_subject_type_check;
alter table model_overrides add constraint model_overrides_subject_type_check
  check (subject_type in ('module','entity','field','relationship','role','screen','permission'));
alter table agent_runs drop column as_role;
drop table field_restrictions;
