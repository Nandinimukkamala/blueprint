-- +goose Up
-- A person's decision on an item of the model. Keyed by name (not row id) so it still applies after the next analysis.
create table model_overrides (
  id uuid primary key default gen_random_uuid(),
  project_id uuid not null references projects(id) on delete cascade,
  subject_type text not null check (subject_type in ('module','entity','field','relationship','role','screen','permission')),
  name text not null,
  action text not null check (action in ('confirm','edit','reject')),
  new_value text not null default '',
  user_id uuid not null references users(id) on delete cascade,
  created_at timestamptz not null default now(),
  unique (project_id, subject_type, name)
);

-- +goose Down
drop table model_overrides;
