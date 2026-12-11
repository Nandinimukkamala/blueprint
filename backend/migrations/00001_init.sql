-- +goose Up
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
create index projects_owner_idx on projects (owner_id);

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
  type text not null,
  data jsonb not null default '{}'
);
create index job_events_job_idx on job_events (job_id, id);

-- +goose Down
drop table job_events, jobs, chunks, documents, projects, users;
