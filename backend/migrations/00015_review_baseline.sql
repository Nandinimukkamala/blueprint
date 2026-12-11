-- +goose Up
-- A decision on a rule-based gap (accept = "known, fine as is", reject = "not a real gap"). Keyed by the gap id
-- (rule:type:subject), which is stable across analyses.
create table gap_decisions (
  project_id uuid not null references projects(id) on delete cascade,
  gap_id text not null,
  action text not null check (action in ('accept','reject')),
  user_id uuid not null references users(id) on delete cascade,
  created_at timestamptz not null default now(),
  primary key (project_id, gap_id)
);

-- A reviewer approving one analysis as the baseline. The newest row of a project is the current baseline.
create table model_baselines (
  id bigserial primary key,
  project_id uuid not null references projects(id) on delete cascade,
  run_id uuid not null references analysis_runs(id) on delete cascade,
  approved_by uuid not null references users(id) on delete cascade,
  approved_at timestamptz not null default now(),
  note text not null default ''
);
create index model_baselines_project_idx on model_baselines (project_id, id desc);

-- +goose Down
drop table model_baselines;
drop table gap_decisions;
