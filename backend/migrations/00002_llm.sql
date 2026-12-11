-- +goose Up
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

-- +goose Down
drop table llm_usage, llm_cache;
