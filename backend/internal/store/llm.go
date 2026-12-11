package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// LLMCacheGet returns the cached response JSON for key.
func (s *Store) LLMCacheGet(ctx context.Context, key string) ([]byte, bool, error) {
	var b []byte
	err := s.pool.QueryRow(ctx, `select response from llm_cache where key=$1`, key).Scan(&b)
	if err == pgx.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("reading llm cache: %w", err)
	}
	return b, true, nil
}

func (s *Store) LLMCachePut(ctx context.Context, key string, response []byte) error {
	_, err := s.pool.Exec(ctx, `insert into llm_cache (key, response) values ($1,$2)
		on conflict (key) do update set response=excluded.response, created_at=now()`, key, response)
	if err != nil {
		return fmt.Errorf("writing llm cache: %w", err)
	}
	return nil
}

// LLMAddUsage adds tokens to the project's counters for today (UTC).
func (s *Store) LLMAddUsage(ctx context.Context, projectID string, in, out int64) error {
	_, err := s.pool.Exec(ctx, `insert into llm_usage (project_id, day, tokens_in, tokens_out)
		values ($1, (now() at time zone 'utc')::date, $2, $3)
		on conflict (project_id, day) do update
		set tokens_in = llm_usage.tokens_in + excluded.tokens_in, tokens_out = llm_usage.tokens_out + excluded.tokens_out`,
		projectID, in, out)
	if err != nil {
		return fmt.Errorf("recording llm usage: %w", err)
	}
	return nil
}

// LLMTokensToday returns input+output tokens used by the project today (UTC).
func (s *Store) LLMTokensToday(ctx context.Context, projectID string) (int64, error) {
	var n int64
	err := s.pool.QueryRow(ctx, `select coalesce(sum(tokens_in + tokens_out),0) from llm_usage
		where project_id=$1 and day=(now() at time zone 'utc')::date`, projectID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("reading llm usage: %w", err)
	}
	return n, nil
}

// MapOutputGet returns the stored map output of a batch, if any (see migration 00010).
func (s *Store) MapOutputGet(ctx context.Context, projectID, key string) ([]byte, bool, error) {
	var b []byte
	err := s.pool.QueryRow(ctx, `select output from map_outputs where project_id=$1 and key=$2`, projectID, key).Scan(&b)
	if err == pgx.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("reading map output: %w", err)
	}
	return b, true, nil
}

func (s *Store) MapOutputPut(ctx context.Context, projectID, key string, output []byte) error {
	_, err := s.pool.Exec(ctx, `insert into map_outputs (project_id, key, output) values ($1,$2,$3) on conflict (project_id, key) do nothing`, projectID, key, output)
	if err != nil {
		return fmt.Errorf("writing map output: %w", err)
	}
	return nil
}
