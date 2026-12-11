-- Draft schema for Blueprint (Postgres 16). Refine via goose migrations.
-- Later specs add tables; this file shows the intended shape.

create table users (
  id uuid primary key default gen_random_uuid(),
  email text not null unique,
  password_hash text not null,
  created_at timestamptz not null default now()
);

create table projects (
  id uuid primary key default gen_random_uuid(),
  owner_id uuid not null references users(id) on delete cascade,
  name text not null,
  description text,
  created_at timestamptz not null default now()
);

create table documents (
  id uuid primary key default gen_random_uuid(),
  project_id uuid not null references projects(id) on delete cascade,
  filename text not null,
  mime text not null,
  size_bytes bigint not null,
  content_hash text not null,
  status text not null check (status in ('uploaded','parsed','failed')),
  error text,
  created_at timestamptz not null default now(),
  unique (project_id, content_hash)
);

create table chunks (
  id uuid primary key default gen_random_uuid(),
  document_id uuid not null references documents(id) on delete cascade,
  ordinal int not null,
  heading_path text,
  page int,
  text text not null,
  tsv tsvector generated always as (to_tsvector('english', text)) stored,
  unique (document_id, ordinal)
);
create index chunks_tsv_idx on chunks using gin (tsv);

create table jobs (
  id uuid primary key default gen_random_uuid(),
  project_id uuid references projects(id) on delete cascade,
  kind text not null,
  payload jsonb not null default '{}',
  status text not null check (status in ('queued','running','done','failed','cancelled')),
  attempts int not null default 0,
  max_attempts int not null default 3,
  error text,
  locked_at timestamptz,
  run_after timestamptz not null default now(),
  created_at timestamptz not null default now(),
  finished_at timestamptz
);
create index jobs_claim_idx on jobs (status, run_after);

create table job_events (
  id bigserial primary key,
  job_id uuid not null references jobs(id) on delete cascade,
  ts timestamptz not null default now(),
  type text not null,           -- progress | log | warning | error | done
  data jsonb not null default '{}'
);
create index job_events_job_idx on job_events (job_id, id);

-- Analysis runs = model versions
create table analysis_runs (
  id uuid primary key default gen_random_uuid(),
  project_id uuid not null references projects(id) on delete cascade,
  version int not null,
  status text not null check (status in ('running','done','failed')),
  summary jsonb not null default '{}',
  created_at timestamptz not null default now(),
  unique (project_id, version)
);

create table modules (
  id uuid primary key default gen_random_uuid(),
  run_id uuid not null references analysis_runs(id) on delete cascade,
  name text not null,
  description text,
  status text not null default 'stated' check (status in ('stated','assumed')),
  assumption_reason text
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
  status text not null default 'stated' check (status in ('stated','assumed'))
);

-- added in spec 11 (migration 00008): a role must not see ('hidden') or not change ('readonly') one field
create table field_restrictions (
  id uuid primary key default gen_random_uuid(),
  run_id uuid not null references analysis_runs(id) on delete cascade,
  role_id uuid not null references roles(id) on delete cascade,
  entity_field_id uuid not null references entity_fields(id) on delete cascade,
  restriction text not null check (restriction in ('hidden','readonly')),
  status text not null default 'stated' check (status in ('stated','assumed')),
  assumption_reason text
);

create table evidence (
  id uuid primary key default gen_random_uuid(),
  run_id uuid not null references analysis_runs(id) on delete cascade,
  subject_type text not null,   -- module|entity|field|relationship|role|screen|permission
  subject_id uuid not null,
  chunk_id uuid not null references chunks(id) on delete cascade,
  quote text not null
);
create index evidence_subject_idx on evidence (subject_type, subject_id);

create table artifacts (
  id uuid primary key default gen_random_uuid(),
  project_id uuid not null references projects(id) on delete cascade,
  run_id uuid not null references analysis_runs(id) on delete cascade,
  agent text not null,          -- backend|frontend|architecture|security
  kind text not null,           -- entity_catalog|er_diagram|ddl|endpoints|folder_tree|module_diagram|module_summary|ui_spec|screen_list|security_findings
  name text,                    -- e.g. screen name for ui_spec
  content jsonb not null,
  created_at timestamptz not null default now(),
  unique (run_id, agent, kind, name)
);

create table agent_runs (
  id uuid primary key default gen_random_uuid(),
  project_id uuid not null references projects(id) on delete cascade,
  run_id uuid references analysis_runs(id) on delete set null,
  agent text not null,
  question text not null,
  status text not null check (status in ('running','done','failed')),
  answer jsonb,
  error text,
  tokens_in bigint not null default 0,
  tokens_out bigint not null default 0,
  created_at timestamptz not null default now(),
  finished_at timestamptz
);

create table llm_cache (
  key text primary key,
  response jsonb not null,
  created_at timestamptz not null default now()
);

create table llm_usage (
  project_id uuid not null references projects(id) on delete cascade,
  day date not null,
  tokens_in bigint not null default 0,
  tokens_out bigint not null default 0,
  primary key (project_id, day)
);
