-- +goose Up
alter table agent_runs add column skills_loaded text[] not null default '{}';

-- +goose Down
alter table agent_runs drop column skills_loaded;
