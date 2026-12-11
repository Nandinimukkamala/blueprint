-- +goose Up
create table analysis_runs (
  id uuid primary key default gen_random_uuid(),
  project_id uuid not null references projects(id) on delete cascade,
  version int not null,
  status text not null check (status in ('running','done','failed')),
  summary jsonb not null default '{}',
  error text,
  created_at timestamptz not null default now(),
  unique (project_id, version)
);

create table modules (
  id uuid primary key default gen_random_uuid(),
  run_id uuid not null references analysis_runs(id) on delete cascade,
  name text not null,
  description text,
  status text not null default 'stated' check (status in ('stated','assumed')),
  assumption_reason text,
  unique (run_id, name)
);

create table entities (
  id uuid primary key default gen_random_uuid(),
  run_id uuid not null references analysis_runs(id) on delete cascade,
  module_id uuid references modules(id) on delete set null,
  name text not null,
  aliases text[] not null default '{}',
  description text,
  status text not null check (status in ('stated','assumed')),
  assumption_reason text,
  unique (run_id, name)
);

create table entity_fields (
  id uuid primary key default gen_random_uuid(),
  entity_id uuid not null references entities(id) on delete cascade,
  name text not null,
  type text not null check (type in ('string','int','decimal','bool','date','datetime','enum','reference')),
  required boolean not null default false,
  enum_values text[],
  status text not null check (status in ('stated','assumed')),
  assumption_reason text,
  unique (entity_id, name)
);

create table relationships (
  id uuid primary key default gen_random_uuid(),
  run_id uuid not null references analysis_runs(id) on delete cascade,
  from_entity_id uuid not null references entities(id) on delete cascade,
  to_entity_id uuid not null references entities(id) on delete cascade,
  cardinality text not null check (cardinality in ('one_to_one','one_to_many','many_to_many')),
  label text,
  status text not null check (status in ('stated','assumed')),
  assumption_reason text
);

create table roles (
  id uuid primary key default gen_random_uuid(),
  run_id uuid not null references analysis_runs(id) on delete cascade,
  name text not null,
  description text,
  status text not null default 'stated' check (status in ('stated','assumed')),
  assumption_reason text,
  unique (run_id, name)
);

create table screens (
  id uuid primary key default gen_random_uuid(),
  run_id uuid not null references analysis_runs(id) on delete cascade,
  module_id uuid references modules(id) on delete set null,
  entity_id uuid references entities(id) on delete set null,
  name text not null,
  kind text not null check (kind in ('dashboard','list','form','detail','report','other')),
  description text,
  status text not null check (status in ('stated','assumed')),
  assumption_reason text,
  unique (run_id, name)
);

create table screen_fields (
  id uuid primary key default gen_random_uuid(),
  screen_id uuid not null references screens(id) on delete cascade,
  label text not null,
  entity_field_id uuid references entity_fields(id) on delete set null,
  widget text,
  required boolean not null default false,
  position int not null default 0
);

create table permissions (
  id uuid primary key default gen_random_uuid(),
  run_id uuid not null references analysis_runs(id) on delete cascade,
  role_id uuid not null references roles(id) on delete cascade,
  subject_type text not null check (subject_type in ('screen','entity')),
  subject_id uuid not null,
  action text not null check (action in ('view','create','edit','delete','approve')),
  status text not null default 'stated' check (status in ('stated','assumed')),
  assumption_reason text
);

create table evidence (
  id uuid primary key default gen_random_uuid(),
  run_id uuid not null references analysis_runs(id) on delete cascade,
  subject_type text not null,
  subject_id uuid not null,
  chunk_id uuid not null references chunks(id) on delete cascade,
  quote text not null
);
create index evidence_subject_idx on evidence (subject_type, subject_id);
create index evidence_chunk_idx on evidence (chunk_id);

-- +goose Down
drop table evidence, permissions, screen_fields, screens, roles, relationships, entity_fields, entities, modules, analysis_runs;
