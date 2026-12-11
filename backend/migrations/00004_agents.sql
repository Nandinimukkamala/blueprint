-- +goose Up
create table agent_runs (
  id uuid primary key default gen_random_uuid(),
  project_id uuid not null references projects(id) on delete cascade,
  run_id uuid references analysis_runs(id) on delete set null,
  job_id uuid references jobs(id) on delete set null,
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
create index agent_runs_project_idx on agent_runs (project_id, created_at desc);

-- name is '' (not null) for artifacts without a sub-name so the unique key works
create table artifacts (
  id uuid primary key default gen_random_uuid(),
  project_id uuid not null references projects(id) on delete cascade,
  run_id uuid not null references analysis_runs(id) on delete cascade,
  agent text not null,
  kind text not null,
  name text not null default '',
  content jsonb not null,
  created_at timestamptz not null default now(),
  unique (run_id, agent, kind, name)
);

-- +goose Down
drop table artifacts, agent_runs;
