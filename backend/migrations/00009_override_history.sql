-- +goose Up
-- Every change to a decision, with the state before it, so the latest change can be undone and the history read.
-- A null action means "no decision" (cleared, or none before).
create table override_history (
  id bigserial primary key,
  project_id uuid not null references projects(id) on delete cascade,
  user_id uuid not null references users(id) on delete cascade,
  subject_type text not null,
  name text not null,
  prev_action text,
  prev_value text not null default '',
  action text,
  new_value text not null default '',
  undone boolean not null default false,
  created_at timestamptz not null default now()
);
create index override_history_project_idx on override_history (project_id, id desc);

-- +goose Down
drop table override_history;
