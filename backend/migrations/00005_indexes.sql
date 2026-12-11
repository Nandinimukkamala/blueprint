-- +goose Up
-- Found with EXPLAIN: the model fetch filters these tables by run_id, and project deletes cascade through them.
create index relationships_run_idx on relationships (run_id);
create index relationships_from_idx on relationships (from_entity_id);
create index relationships_to_idx on relationships (to_entity_id);
create index permissions_run_idx on permissions (run_id);
create index jobs_project_idx on jobs (project_id, kind, status);

-- +goose Down
drop index relationships_run_idx, relationships_from_idx, relationships_to_idx, permissions_run_idx, jobs_project_idx;
