package store

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"time"
	"unicode/utf8"
)

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ResolveRun finds the finished analysis run to use: the given version, or the newest.
func (s *Store) ResolveRun(ctx context.Context, owner, projectID string, version int) (runID string, v int, err error) {
	return s.latestRun(ctx, owner, projectID, version)
}

// countQueries holds one fixed query per kind; $2 is a module name (” = any), $3 a status (” = any).
// moduleOK says whether the module filter means anything for that kind.
var countQueries = map[string]struct {
	sql      string
	moduleOK bool
}{
	"entities": {`select count(*) from entities e left join modules m on m.id=e.module_id
		where e.run_id=$1 and ($2='' or lower(m.name)=lower($2)) and ($3='' or e.status=$3)`, true},
	"fields": {`select count(*) from entity_fields f join entities e on e.id=f.entity_id left join modules m on m.id=e.module_id
		where e.run_id=$1 and ($2='' or lower(m.name)=lower($2)) and ($3='' or f.status=$3)`, true},
	"modules":       {`select count(*) from modules where run_id=$1 and $2='' and ($3='' or status=$3)`, false},
	"roles":         {`select count(*) from roles where run_id=$1 and $2='' and ($3='' or status=$3)`, false},
	"permissions":   {`select count(*) from permissions where run_id=$1 and $2='' and ($3='' or status=$3)`, false},
	"relationships": {`select count(*) from relationships where run_id=$1 and $2='' and ($3='' or status=$3)`, false},
	"screens": {`select count(*) from screens s left join modules m on m.id=s.module_id
		where s.run_id=$1 and ($2='' or lower(m.name)=lower($2)) and ($3='' or s.status=$3)`, true},
}

// CountKinds lists the kinds CountItems understands.
func CountKinds() []string {
	return []string{"entities", "fields", "modules", "relationships", "roles", "screens", "permissions"}
}

// CountItems is a SQL COUNT over one run. ok=false means the kind or filter combination is unsupported.
func (s *Store) CountItems(ctx context.Context, runID, kind, module, status string) (n int, ok bool, err error) {
	q, found := countQueries[kind]
	if !found || (module != "" && !q.moduleOK) {
		return 0, false, nil
	}
	if err := s.pool.QueryRow(ctx, q.sql, runID, module, status).Scan(&n); err != nil {
		return 0, false, fmt.Errorf("counting %s: %w", kind, err)
	}
	return n, true, nil
}

type ChunkHit struct {
	ChunkID     string  `json:"chunk_id"`
	Document    string  `json:"document"`
	HeadingPath string  `json:"heading_path"`
	Page        *int    `json:"page"`
	Snippet     string  `json:"snippet"`
	Rank        float64 `json:"-"`
}

// SearchChunks is a full-text search over the chunks of one project's parsed documents.
func (s *Store) SearchChunks(ctx context.Context, projectID, query string, limit int) ([]ChunkHit, error) {
	rows, err := s.pool.Query(ctx, `select c.id, d.filename, coalesce(c.heading_path,''), c.page,
			ts_headline('english', c.text, websearch_to_tsquery('english', $2), 'MaxWords=40,MinWords=15,MaxFragments=1'),
			ts_rank(c.tsv, websearch_to_tsquery('english', $2)) as rank
		from chunks c join documents d on d.id=c.document_id
		where d.project_id=$1 and d.status='parsed' and c.tsv @@ websearch_to_tsquery('english', $2)
		order by rank desc, d.created_at, c.ordinal limit $3`, projectID, query, limit)
	if err != nil {
		return nil, fmt.Errorf("searching chunks: %w", err)
	}
	defer rows.Close()
	out := []ChunkHit{}
	for rows.Next() {
		var h ChunkHit
		if err := rows.Scan(&h.ChunkID, &h.Document, &h.HeadingPath, &h.Page, &h.Snippet, &h.Rank); err != nil {
			return nil, fmt.Errorf("scanning chunk hit: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

type EvidenceInfo struct {
	ID          string `json:"id"`
	Quote       string `json:"quote"`
	Document    string `json:"document"`
	HeadingPath string `json:"heading_path"`
	ChunkID     string `json:"chunk_id"`
	SubjectType string `json:"subject_type"`
	SubjectID   string `json:"subject_id"`
}

// EvidenceInRun returns an evidence row only if it belongs to the given run.
func (s *Store) EvidenceInRun(ctx context.Context, runID, id string) (EvidenceInfo, error) {
	var e EvidenceInfo
	if !uuidRe.MatchString(id) {
		return e, ErrNotFound
	}
	err := s.pool.QueryRow(ctx, `select ev.id, ev.quote, d.filename, coalesce(c.heading_path,''), c.id, ev.subject_type, ev.subject_id
		from evidence ev join chunks c on c.id=ev.chunk_id join documents d on d.id=c.document_id
		where ev.id=$1 and ev.run_id=$2`, id, runID).
		Scan(&e.ID, &e.Quote, &e.Document, &e.HeadingPath, &e.ChunkID, &e.SubjectType, &e.SubjectID)
	return e, notFound(err)
}

var citationQueries = map[string]string{
	"entity":   `select 1 from entities where id=$1 and run_id=$2`,
	"field":    `select 1 from entity_fields f join entities e on e.id=f.entity_id where f.id=$1 and e.run_id=$2`,
	"screen":   `select 1 from screens where id=$1 and run_id=$2`,
	"role":     `select 1 from roles where id=$1 and run_id=$2`,
	"evidence": `select 1 from evidence where id=$1 and run_id=$2`,
	"artifact": `select 1 from artifacts where id=$1 and run_id=$2`,
}

// CitationExists reports whether an item of that type and id is part of the run's model.
func (s *Store) CitationExists(ctx context.Context, runID, typ, id string) (bool, error) {
	q, ok := citationQueries[typ]
	if !ok || !uuidRe.MatchString(id) {
		return false, nil
	}
	var one int
	err := s.pool.QueryRow(ctx, q, id, runID).Scan(&one)
	if err == nil {
		return true, nil
	}
	if notFound(err) == ErrNotFound {
		return false, nil
	}
	return false, fmt.Errorf("checking citation: %w", err)
}

// StartAsk records an agent question and queues the job that answers it, atomically.
func (s *Store) StartAsk(ctx context.Context, owner, projectID, agent, question, asRole string, version int) (agentRunID string, v int, err error) {
	runID, v, err := s.latestRun(ctx, owner, projectID, version)
	if err != nil {
		return "", 0, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", 0, fmt.Errorf("starting tx: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := tx.QueryRow(ctx, `insert into agent_runs (project_id, run_id, agent, question, as_role, status) values ($1,$2,$3,$4,$5,'running') returning id`,
		projectID, runID, agent, question, asRole).Scan(&agentRunID); err != nil {
		return "", 0, fmt.Errorf("creating agent run: %w", err)
	}
	payload, _ := json.Marshal(map[string]string{"agent_run_id": agentRunID})
	var jobID string
	if err := tx.QueryRow(ctx, `insert into jobs (project_id, kind, payload, status, max_attempts) values ($1,'agent_ask',$2,'queued',1) returning id`,
		projectID, payload).Scan(&jobID); err != nil {
		return "", 0, fmt.Errorf("enqueueing job: %w", err)
	}
	if _, err := tx.Exec(ctx, `update agent_runs set job_id=$2 where id=$1`, agentRunID, jobID); err != nil {
		return "", 0, fmt.Errorf("linking job: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", 0, fmt.Errorf("committing: %w", err)
	}
	return agentRunID, v, nil
}

// StartRunAll queues a job that generates every agent's default artifacts for a model version.
func (s *Store) StartRunAll(ctx context.Context, owner, projectID string, version, maxAttempts int) (jobID string, v int, err error) {
	runID, v, err := s.latestRun(ctx, owner, projectID, version)
	if err != nil {
		return "", 0, err
	}
	payload, _ := json.Marshal(map[string]string{"run_id": runID})
	jobID, err = s.Enqueue(ctx, projectID, "run_all", json.RawMessage(payload), maxAttempts)
	return jobID, v, err
}

// AgentRunInput is what the worker needs to execute an agent run.
type AgentRunInput struct {
	ID, ProjectID, RunID, Agent, Question, AsRole, Status string
}

func (s *Store) AgentRunInput(ctx context.Context, id string) (AgentRunInput, error) {
	var a AgentRunInput
	a.ID = id
	err := s.pool.QueryRow(ctx, `select project_id::text, coalesce(run_id::text,''), agent, question, as_role, status from agent_runs where id=$1`, id).
		Scan(&a.ProjectID, &a.RunID, &a.Agent, &a.Question, &a.AsRole, &a.Status)
	return a, notFound(err)
}

func (s *Store) FinishAgentRun(ctx context.Context, id string, answer any, tokensIn, tokensOut int64, skillsLoaded []string) error {
	b, err := json.Marshal(answer)
	if err != nil {
		return fmt.Errorf("encoding answer: %w", err)
	}
	return affected(s.pool.Exec(ctx, `update agent_runs set status='done', answer=$2, error=null, tokens_in=$3, tokens_out=$4, skills_loaded=$5, finished_at=now()
		where id=$1 and status='running'`, id, b, tokensIn, tokensOut, append([]string{}, skillsLoaded...)))
}

func (s *Store) FailAgentRun(ctx context.Context, id, msg string) error {
	if utf8.RuneCountInString(msg) > 500 {
		msg = string([]rune(msg)[:500])
	}
	_, err := s.pool.Exec(ctx, `update agent_runs set status='failed', error=$2, finished_at=now() where id=$1 and status='running'`, id, msg)
	if err != nil {
		return fmt.Errorf("failing agent run: %w", err)
	}
	return nil
}

type AgentRun struct {
	ID           string          `json:"id"`
	JobID        string          `json:"job_id"`
	Agent        string          `json:"agent"`
	Question     string          `json:"question"`
	Version      int             `json:"version"`
	Status       string          `json:"status"`
	Answer       json.RawMessage `json:"answer"`
	Error        string          `json:"error,omitempty"`
	TokensIn     int64           `json:"tokens_in"`
	TokensOut    int64           `json:"tokens_out"`
	SkillsLoaded []string        `json:"skills_loaded"`
	CreatedAt    time.Time       `json:"created_at"`
	FinishedAt   *time.Time      `json:"finished_at"`
}

func (s *Store) AgentRunForOwner(ctx context.Context, owner, id string) (AgentRun, error) {
	var a AgentRun
	err := s.pool.QueryRow(ctx, `select a.id, coalesce(a.job_id::text,''), a.agent, a.question, coalesce(r.version,0), a.status, a.answer,
			coalesce(a.error,''), a.tokens_in, a.tokens_out, a.skills_loaded, a.created_at, a.finished_at
		from agent_runs a join projects p on p.id=a.project_id left join analysis_runs r on r.id=a.run_id
		where a.id=$1 and p.owner_id=$2`, id, owner).
		Scan(&a.ID, &a.JobID, &a.Agent, &a.Question, &a.Version, &a.Status, &a.Answer, &a.Error, &a.TokensIn, &a.TokensOut, &a.SkillsLoaded, &a.CreatedAt, &a.FinishedAt)
	return a, notFound(err)
}

// UpsertArtifact stores (or replaces) one generated artifact for a model version.
func (s *Store) UpsertArtifact(ctx context.Context, projectID, runID, agent, kind, name string, content json.RawMessage) error {
	_, err := s.pool.Exec(ctx, `insert into artifacts (project_id, run_id, agent, kind, name, content) values ($1,$2,$3,$4,$5,$6)
		on conflict (run_id, agent, kind, name) do update set content=excluded.content, created_at=now()`,
		projectID, runID, agent, kind, name, content)
	if err != nil {
		return fmt.Errorf("storing artifact: %w", err)
	}
	return nil
}

type ArtifactInfo struct {
	ID        string          `json:"id"`
	Agent     string          `json:"agent"`
	Kind      string          `json:"kind"`
	Name      string          `json:"name"`
	Version   int             `json:"version"`
	CreatedAt time.Time       `json:"created_at"`
	Content   json.RawMessage `json:"content,omitempty"`
}

func (s *Store) ListArtifacts(ctx context.Context, owner, projectID string, version int) ([]ArtifactInfo, error) {
	runID, _, err := s.latestRun(ctx, owner, projectID, version)
	if err == ErrNotFound { // no finished model yet: nothing to list
		var one int
		if perr := s.pool.QueryRow(ctx, `select 1 from projects where id=$1 and owner_id=$2`, projectID, owner).Scan(&one); perr != nil {
			return nil, notFound(perr)
		}
		return []ArtifactInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `select a.id, a.agent, a.kind, a.name, r.version, a.created_at
		from artifacts a join analysis_runs r on r.id=a.run_id where a.run_id=$1 order by a.agent, a.kind, a.name`, runID)
	if err != nil {
		return nil, fmt.Errorf("listing artifacts: %w", err)
	}
	defer rows.Close()
	out := []ArtifactInfo{}
	for rows.Next() {
		var a ArtifactInfo
		if err := rows.Scan(&a.ID, &a.Agent, &a.Kind, &a.Name, &a.Version, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning artifact: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) ArtifactForOwner(ctx context.Context, owner, id string) (ArtifactInfo, error) {
	var a ArtifactInfo
	err := s.pool.QueryRow(ctx, `select a.id, a.agent, a.kind, a.name, r.version, a.created_at, a.content
		from artifacts a join analysis_runs r on r.id=a.run_id join projects p on p.id=a.project_id
		where a.id=$1 and p.owner_id=$2`, id, owner).Scan(&a.ID, &a.Agent, &a.Kind, &a.Name, &a.Version, &a.CreatedAt, &a.Content)
	return a, notFound(err)
}

// JobForAgentRun returns the job id of an agent run the owner can see.
func (s *Store) JobForAgentRun(ctx context.Context, owner, agentRunID string) (string, error) {
	a, err := s.AgentRunForOwner(ctx, owner, agentRunID)
	if err != nil {
		return "", err
	}
	if a.JobID == "" {
		return "", ErrNotFound
	}
	return a.JobID, nil
}

// ArtifactRef names a stored artifact of one model version.
type ArtifactRef struct{ ID, Name string }

// ArtifactsInRun lists the artifacts of one kind for a model version.
// ArtifactContent returns one artifact of a run; the run comes from trusted code, the id from a tool result.
func (s *Store) ArtifactContent(ctx context.Context, runID, id string) (json.RawMessage, error) {
	var c json.RawMessage
	err := s.pool.QueryRow(ctx, `select content from artifacts where run_id=$1 and id::text=$2`, runID, id).Scan(&c)
	return c, notFound(err)
}

func (s *Store) ArtifactsInRun(ctx context.Context, runID, kind string) ([]ArtifactRef, error) {
	rows, err := s.pool.Query(ctx, `select id::text, name from artifacts where run_id=$1 and kind=$2 order by name`, runID, kind)
	if err != nil {
		return nil, fmt.Errorf("listing artifacts: %w", err)
	}
	defer rows.Close()
	var out []ArtifactRef
	for rows.Next() {
		var a ArtifactRef
		if err := rows.Scan(&a.ID, &a.Name); err != nil {
			return nil, fmt.Errorf("scanning artifact: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
