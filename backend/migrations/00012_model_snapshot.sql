-- +goose Up
-- The model of a finished run never changes (overrides are applied on read), so it is stored once, at persist time.
alter table analysis_runs add column model_snapshot jsonb;

-- EXPLAIN: the model build reads screen_fields by screen, and deleting a run cascades through evidence by run.
create index screen_fields_screen_idx on screen_fields (screen_id);
create index evidence_run_idx on evidence (run_id);

-- +goose Down
drop index screen_fields_screen_idx, evidence_run_idx;
alter table analysis_runs drop column model_snapshot;
