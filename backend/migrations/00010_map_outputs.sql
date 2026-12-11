-- +goose Up
-- Raw (schema-validated, not yet quote-verified) map output of one batch, so a re-analysis does not send an
-- unchanged batch to the model again. The key hashes the prompt version, the model and the batch's chunk
-- hashes. Scoped to the project, so one user's text never produces another user's result.
create table map_outputs (
  project_id uuid not null references projects(id) on delete cascade,
  key text not null,
  output jsonb not null,
  created_at timestamptz not null default now(),
  primary key (project_id, key)
);

-- +goose Down
drop table map_outputs;
