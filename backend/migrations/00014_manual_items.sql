-- +goose Up
-- Items a person adds from a selection in the document ('add'), or quotes they attach to an existing item ('attach').
-- Keyed by name like model_overrides, so they apply to every analysis. Evidence is [{id, chunk_id, quote, start, end}].
create table manual_items (
  id uuid primary key default gen_random_uuid(),
  project_id uuid not null references projects(id) on delete cascade,
  subject_type text not null check (subject_type in ('module','entity','field','relationship','role','screen','permission','field_restriction')),
  name text not null,
  action text not null check (action in ('add','attach')),
  new_value text not null default '',
  evidence jsonb not null default '[]',
  user_id uuid not null references users(id) on delete cascade,
  created_at timestamptz not null default now(),
  unique (project_id, subject_type, name, action)
);

-- A "possible gap" sentence the reviewer dismissed. The chunk id is stable while the document stays.
create table dismissed_gaps (
  project_id uuid not null references projects(id) on delete cascade,
  chunk_id uuid not null references chunks(id) on delete cascade,
  start_offset int not null,
  end_offset int not null,
  primary key (project_id, chunk_id, start_offset, end_offset)
);

-- +goose Down
drop table dismissed_gaps;
drop table manual_items;
