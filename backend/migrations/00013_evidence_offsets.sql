-- +goose Up
-- Where the quote sits in its chunk, as rune offsets [start,end). NULL when the quote could not be located
-- exactly (then approximate is true). Rows from before this migration stay NULL/false and are located on read.
alter table evidence add column start_offset int, add column end_offset int, add column approximate boolean not null default false;

-- +goose Down
alter table evidence drop column start_offset, drop column end_offset, drop column approximate;
