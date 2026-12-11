package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type Job struct {
	ID          string
	ProjectID   string // "" when not tied to a project
	Kind        string
	Payload     json.RawMessage
	Status      string
	Attempts    int
	MaxAttempts int
	Error       string
}

type Event struct {
	ID   int64           `json:"id"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// QueueDepth counts jobs that are queued and due.
func (s *Store) QueueDepth(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from jobs where status='queued' and run_after <= now()`).Scan(&n)
	return n, err
}

// Enqueue adds a queued job. projectID may be "" for system jobs.
func (s *Store) Enqueue(ctx context.Context, projectID, kind string, payload any, maxAttempts int) (string, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encoding payload: %w", err)
	}
	var pid any
	if projectID != "" {
		pid = projectID
	}
	var id string
	err = s.pool.QueryRow(ctx, `insert into jobs (project_id, kind, payload, status, max_attempts) values ($1,$2,$3,'queued',$4) returning id`,
		pid, kind, b, maxAttempts).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("enqueueing job: %w", err)
	}
	return id, nil
}

// Claim atomically takes one runnable job (or returns ErrNotFound when idle).
// Jobs left 'running' longer than lease (worker crash) are recovered, or
// failed once their attempts are used up.
func (s *Store) Claim(ctx context.Context, lease time.Duration) (Job, error) {
	// Reap: abandoned jobs with no attempts left go to the dead-letter state, and the run they served is failed with them.
	if _, err := s.pool.Exec(ctx, `with d as (
			update jobs set status='dead', error=coalesce(error,'worker lost'), locked_at=null, finished_at=now()
			where status='running' and locked_at < now() - $1::interval and attempts >= max_attempts returning id, payload),
		a as (update analysis_runs set status='failed', error='worker lost' where status='running' and id::text in (select payload->>'run_id' from d)),
		g as (update agent_runs set status='failed', error='worker lost', finished_at=now() where status='running' and job_id in (select id from d))
		select 1`, lease.String()); err != nil {
		return Job{}, fmt.Errorf("reaping stale jobs: %w", err)
	}
	var j Job
	err := s.pool.QueryRow(ctx, `update jobs set status='running', attempts=attempts+1, locked_at=now()
		where id = (select id from jobs
			where ((status='queued' and run_after <= now()) or (status='running' and locked_at < now() - $1::interval))
			  and attempts < max_attempts
			order by run_after, created_at limit 1 for update skip locked)
		returning id, coalesce(project_id::text,''), kind, payload, status, attempts, max_attempts`, lease.String()).
		Scan(&j.ID, &j.ProjectID, &j.Kind, &j.Payload, &j.Status, &j.Attempts, &j.MaxAttempts)
	if err != nil {
		return Job{}, notFound(err)
	}
	return j, nil
}

func (s *Store) CompleteJob(ctx context.Context, id string) error {
	return affected(s.pool.Exec(ctx, `update jobs set status='done', error=null, locked_at=null, finished_at=now() where id=$1 and status='running'`, id))
}

// FailAttempt requeues with backoff, or dead-letters the job when attempts are exhausted.
// It returns true when the job will be retried.
func (s *Store) FailAttempt(ctx context.Context, j Job, msg string, backoff time.Duration) (bool, error) {
	if j.Attempts >= j.MaxAttempts {
		return false, affected(s.pool.Exec(ctx, `update jobs set status='dead', error=$2, locked_at=null, finished_at=now() where id=$1 and status='running'`, j.ID, msg))
	}
	return true, affected(s.pool.Exec(ctx, `update jobs set status='queued', error=$2, locked_at=null, run_after=now()+$3::interval where id=$1 and status='running'`,
		j.ID, msg, backoff.String()))
}

func (s *Store) AddEvent(ctx context.Context, jobID, typ string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("encoding event: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `insert into job_events (job_id, type, data) values ($1,$2,$3)`, jobID, typ, b); err != nil {
		return fmt.Errorf("adding event: %w", err)
	}
	return nil
}

// JobForOwner returns the job only if it belongs to one of the owner's projects.
func (s *Store) JobForOwner(ctx context.Context, owner, id string) (Job, error) {
	var j Job
	err := s.pool.QueryRow(ctx, `select j.id, j.project_id::text, j.kind, j.status, j.attempts, j.max_attempts, coalesce(j.error,'')
		from jobs j join projects p on p.id=j.project_id where j.id=$1 and p.owner_id=$2`, id, owner).
		Scan(&j.ID, &j.ProjectID, &j.Kind, &j.Status, &j.Attempts, &j.MaxAttempts, &j.Error)
	return j, notFound(err)
}

// EventsAfter returns events with id > after, oldest first, plus the job's current status.
func (s *Store) EventsAfter(ctx context.Context, jobID string, after int64) ([]Event, string, error) {
	rows, err := s.pool.Query(ctx, `select id, type, data from job_events where job_id=$1 and id>$2 order by id limit 500`, jobID, after)
	if err != nil {
		return nil, "", fmt.Errorf("reading events: %w", err)
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.Type, &e.Data); err != nil {
			return nil, "", fmt.Errorf("scanning event: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	var status string
	err = s.pool.QueryRow(ctx, `select status from jobs where id=$1`, jobID).Scan(&status)
	return out, status, notFound(err)
}

// ErrNotCancellable means the job already finished.
var ErrNotCancellable = errors.New("job already finished")

// CancelJob stops a queued or running job of the owner's project and fails the analysis or agent run it was serving.
// A running handler notices at its next heartbeat. It returns ErrNotFound for other people's jobs.
func (s *Store) CancelJob(ctx context.Context, owner, id string) error {
	j, err := s.JobForOwner(ctx, owner, id)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("cancelling job: %w", err)
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `update jobs set status='cancelled', error='cancelled by user', locked_at=null, finished_at=now() where id=$1 and status in ('queued','running')`, j.ID)
	if err != nil {
		return fmt.Errorf("cancelling job: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotCancellable
	}
	if _, err := tx.Exec(ctx, `update analysis_runs set status='failed', error='cancelled by user' where status='running' and id::text = (select payload->>'run_id' from jobs where id=$1)`, j.ID); err != nil {
		return fmt.Errorf("cancelling job: %w", err)
	}
	if _, err := tx.Exec(ctx, `update agent_runs set status='failed', error='cancelled by user', finished_at=now() where status='running' and job_id=$1`, j.ID); err != nil {
		return fmt.Errorf("cancelling job: %w", err)
	}
	if _, err := tx.Exec(ctx, `insert into job_events (job_id, type, data) values ($1,'cancelled','{}')`, j.ID); err != nil {
		return fmt.Errorf("cancelling job: %w", err)
	}
	return tx.Commit(ctx)
}

// ReleaseJob puts a running job back in the queue without using up an attempt (worker shutting down).
func (s *Store) ReleaseJob(ctx context.Context, id string) error {
	return affected(s.pool.Exec(ctx, `update jobs set status='queued', attempts=greatest(attempts-1,0), locked_at=null, run_after=now() where id=$1 and status='running'`, id))
}

// ErrNotRetryable means the job is not dead-lettered.
var ErrNotRetryable = errors.New("only dead jobs can be retried")

// RetryJob requeues a dead job of the owner's project with a fresh attempt budget and reopens the run it served.
func (s *Store) RetryJob(ctx context.Context, owner, id string) error {
	j, err := s.JobForOwner(ctx, owner, id)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("retrying job: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `select 1 from projects where id=$1 for update`, j.ProjectID); err != nil { // same lock StartAnalysis takes
		return fmt.Errorf("retrying job: %w", err)
	}
	if j.Kind == "analyze" {
		var busy bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from jobs where project_id=$1 and kind='analyze' and status in ('queued','running') and id<>$2)`, j.ProjectID, j.ID).Scan(&busy); err != nil {
			return fmt.Errorf("retrying job: %w", err)
		}
		if busy {
			return ErrBusy
		}
	}
	tag, err := tx.Exec(ctx, `update jobs set status='queued', attempts=0, error=null, locked_at=null, finished_at=null, run_after=now() where id=$1 and status='dead'`, j.ID)
	if err != nil {
		return fmt.Errorf("retrying job: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotRetryable
	}
	if _, err := tx.Exec(ctx, `update analysis_runs set status='running', error=null where status='failed' and id::text = (select payload->>'run_id' from jobs where id=$1)`, j.ID); err != nil {
		return fmt.Errorf("retrying job: %w", err)
	}
	if _, err := tx.Exec(ctx, `update agent_runs set status='running', error=null, finished_at=null where status='failed' and job_id=$1`, j.ID); err != nil {
		return fmt.Errorf("retrying job: %w", err)
	}
	if _, err := tx.Exec(ctx, `insert into job_events (job_id, type, data) values ($1,'log','{"msg":"retried by user"}')`, j.ID); err != nil {
		return fmt.Errorf("retrying job: %w", err)
	}
	return tx.Commit(ctx)
}

// IdemBegin claims (owner, route, key). fresh=true means the caller must do the work and call IdemFinish or IdemRelease;
// otherwise status/body hold the stored response (status 0: the first request is still running).
func (s *Store) IdemBegin(ctx context.Context, owner, route, key string) (fresh bool, status int, body []byte, err error) {
	_, _ = s.pool.Exec(ctx, `delete from idempotency_keys where created_at < now() - interval '24 hours'`)
	tag, err := s.pool.Exec(ctx, `insert into idempotency_keys (owner_id, route, key) values ($1,$2,$3) on conflict do nothing`, owner, route, key)
	if err != nil {
		return false, 0, nil, fmt.Errorf("claiming idempotency key: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return true, 0, nil, nil
	}
	var st *int
	if err := s.pool.QueryRow(ctx, `select status, body from idempotency_keys where owner_id=$1 and route=$2 and key=$3`, owner, route, key).Scan(&st, &body); err != nil {
		return false, 0, nil, fmt.Errorf("reading idempotency key: %w", notFound(err))
	}
	if st != nil {
		status = *st
	}
	return false, status, body, nil
}

func (s *Store) IdemFinish(ctx context.Context, owner, route, key string, status int, body []byte) error {
	_, err := s.pool.Exec(ctx, `update idempotency_keys set status=$4, body=$5 where owner_id=$1 and route=$2 and key=$3`, owner, route, key, status, body)
	return err
}

// IdemRelease forgets a key whose request failed, so the client may retry with it.
func (s *Store) IdemRelease(ctx context.Context, owner, route, key string) error {
	_, err := s.pool.Exec(ctx, `delete from idempotency_keys where owner_id=$1 and route=$2 and key=$3`, owner, route, key)
	return err
}
