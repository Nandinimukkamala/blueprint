package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ReviewModels returns the model of a version before and after the reviewer's decisions are applied, so the
// review queue can tell what was decided (present before, no longer assumed after).
func (s *Store) ReviewModels(ctx context.Context, owner, projectID string, version int) (before, after json.RawMessage, v int, err error) {
	runID, v, err := s.latestRun(ctx, owner, projectID, version)
	if err != nil {
		return nil, nil, 0, err
	}
	if _, before, err = s.modelBase(ctx, runID); err != nil {
		return nil, nil, 0, err
	}
	ovs, err := s.Overrides(ctx, projectID)
	if err != nil {
		return nil, nil, 0, err
	}
	after, err = ApplyOverrides(before, ovs)
	return before, after, v, err
}

// GapDecisions returns the decided rule-based gaps of a project (gap id -> action).
func (s *Store) GapDecisions(ctx context.Context, projectID string) (map[string]string, error) {
	rows, err := s.pool.Query(ctx, `select gap_id, action from gap_decisions where project_id=$1`, projectID)
	if err != nil {
		return nil, fmt.Errorf("listing gap decisions: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, a string
		if err := rows.Scan(&id, &a); err != nil {
			return nil, fmt.Errorf("scanning gap decision: %w", err)
		}
		out[id] = a
	}
	return out, rows.Err()
}

// SetGapDecision records accept or reject for one gap (action "" clears it) of the owner's project.
func (s *Store) SetGapDecision(ctx context.Context, owner, projectID, gapID, action string) error {
	if gapID == "" || len(gapID) > 400 || (action != "" && !slices.Contains([]string{"accept", "reject"}, action)) {
		return fmt.Errorf("gap_id and a valid action are required: %w", ErrInvalid)
	}
	if _, err := s.GetProject(ctx, owner, projectID); err != nil {
		return err
	}
	if action == "" {
		_, err := s.pool.Exec(ctx, `delete from gap_decisions where project_id=$1 and gap_id=$2`, projectID, gapID)
		return err
	}
	_, err := s.pool.Exec(ctx, `insert into gap_decisions (project_id, gap_id, action, user_id) values ($1,$2,$3,$4)
		on conflict (project_id, gap_id) do update set action=excluded.action, user_id=excluded.user_id, created_at=now()`,
		projectID, gapID, action, owner)
	if err != nil {
		return fmt.Errorf("saving gap decision: %w", err)
	}
	return nil
}

// UndismissGap brings a dismissed possible-gap sentence back.
func (s *Store) UndismissGap(ctx context.Context, owner, projectID string, g Selection) error {
	if _, err := s.GetProject(ctx, owner, projectID); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `delete from dismissed_gaps where project_id=$1 and chunk_id=$2 and start_offset=$3 and end_offset=$4`,
		projectID, g.ChunkID, g.Start, g.End)
	return err
}

// Baseline is the analysis a reviewer approved.
type Baseline struct {
	Version    int       `json:"version"`
	ApprovedBy string    `json:"approved_by"`
	ApprovedAt time.Time `json:"approved_at"`
	Note       string    `json:"note"`
}

// ApproveBaseline marks a finished version as the approved baseline. It blocks nothing.
func (s *Store) ApproveBaseline(ctx context.Context, owner, projectID string, version int, note string) (Baseline, error) {
	if version < 1 || len(note) > 1000 {
		return Baseline{}, fmt.Errorf("version and a note up to 1000 characters are required: %w", ErrInvalid)
	}
	runID, _, err := s.latestRun(ctx, owner, projectID, version)
	if err != nil {
		return Baseline{}, err
	}
	if _, err := s.pool.Exec(ctx, `insert into model_baselines (project_id, run_id, approved_by, note) values ($1,$2,$3,$4)`,
		projectID, runID, owner, strings.TrimSpace(note)); err != nil {
		return Baseline{}, fmt.Errorf("approving baseline: %w", err)
	}
	b, _, err := s.CurrentBaseline(ctx, owner, projectID)
	if err != nil || b == nil {
		return Baseline{}, fmt.Errorf("reading approved baseline: %w", err)
	}
	return *b, nil
}

// CurrentBaseline returns the newest approved baseline and its run id, or nil when none was approved.
func (s *Store) CurrentBaseline(ctx context.Context, owner, projectID string) (*Baseline, string, error) {
	var b Baseline
	var runID string
	err := s.pool.QueryRow(ctx, `select r.version, u.email, mb.approved_at, mb.note, mb.run_id
		from model_baselines mb join analysis_runs r on r.id=mb.run_id join users u on u.id=mb.approved_by
		join projects p on p.id=mb.project_id where mb.project_id=$1 and p.owner_id=$2 order by mb.id desc limit 1`, projectID, owner).
		Scan(&b.Version, &b.ApprovedBy, &b.ApprovedAt, &b.Note, &runID)
	if err != nil {
		if e := notFound(err); e == ErrNotFound {
			return nil, "", nil
		}
		return nil, "", fmt.Errorf("reading baseline: %w", err)
	}
	return &b, runID, nil
}
