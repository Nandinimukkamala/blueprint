-- +goose Up
alter table jobs drop constraint jobs_status_check;
alter table jobs add constraint jobs_status_check check (status in ('queued','running','done','failed','cancelled','dead'));

create table idempotency_keys (
  owner_id uuid not null references users(id) on delete cascade,
  route text not null,
  key text not null,
  status int,            -- null while the first request is still running
  body bytea,
  created_at timestamptz not null default now(),
  primary key (owner_id, route, key)
);

-- +goose Down
drop table idempotency_keys;
update jobs set status='failed' where status='dead';
alter table jobs drop constraint jobs_status_check;
alter table jobs add constraint jobs_status_check check (status in ('queued','running','done','failed','cancelled'));
