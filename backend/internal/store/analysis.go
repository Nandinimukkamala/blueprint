package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"blueprint/internal/model"
)

var ErrNoDocuments = errors.New("project has no parsed documents")

// ErrBusy means an analysis of the project is already queued or running.
var ErrBusy = errors.New("an analysis is already running for this project")

// ErrAtCapacity means the global cap on active analyses is reached.
var ErrAtCapacity = errors.New("too many analyses are running; try again shortly")

// StartAnalysis creates the next run version and its job atomically.
// Locking the project row serializes concurrent starts so versions never collide.
func (s *Store) StartAnalysis(ctx context.Context, owner, projectID string, maxAttempts int) (jobID string, version int, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", 0, fmt.Errorf("starting tx: %w", err)
	}
	defer tx.Rollback(ctx)
	var pid string
	if err := tx.QueryRow(ctx, `select id from projects where id=$1 and owner_id=$2 for update`, projectID, owner).Scan(&pid); err != nil {
		return "", 0, notFound(err)
	}
	// the job (not the run row) decides: jobs are reclaimed if a worker dies, so this cannot stick forever
	var busy bool
	if err := tx.QueryRow(ctx, `select exists(select 1 from jobs where project_id=$1 and kind='analyze' and status in ('queued','running'))`, pid).Scan(&busy); err != nil {
		return "", 0, fmt.Errorf("checking running analyses: %w", err)
	}
	if busy {
		return "", 0, ErrBusy
	}
	if s.MaxActiveAnalyses > 0 {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(1201)`); err != nil { // serialises the count across projects
			return "", 0, fmt.Errorf("locking analysis cap: %w", err)
		}
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from jobs where kind='analyze' and status in ('queued','running')`).Scan(&n); err != nil {
			return "", 0, fmt.Errorf("counting active analyses: %w", err)
		}
		if n >= s.MaxActiveAnalyses {
			return "", 0, ErrAtCapacity
		}
	}
	var chunks int
	if err := tx.QueryRow(ctx, `select count(*) from chunks c join documents d on d.id=c.document_id where d.project_id=$1 and d.status='parsed'`, pid).Scan(&chunks); err != nil {
		return "", 0, fmt.Errorf("counting chunks: %w", err)
	}
	if chunks == 0 {
		return "", 0, ErrNoDocuments
	}
	var runID string
	if err := tx.QueryRow(ctx, `insert into analysis_runs (project_id, version, status)
		values ($1, (select coalesce(max(version),0)+1 from analysis_runs where project_id=$1), 'running')
		returning id, version`, pid).Scan(&runID, &version); err != nil {
		return "", 0, fmt.Errorf("creating run: %w", err)
	}
	payload, _ := json.Marshal(map[string]string{"run_id": runID})
	if err := tx.QueryRow(ctx, `insert into jobs (project_id, kind, payload, status, max_attempts) values ($1,'analyze',$2,'queued',$3) returning id`,
		pid, payload, maxAttempts).Scan(&jobID); err != nil {
		return "", 0, fmt.Errorf("enqueueing job: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", 0, fmt.Errorf("committing: %w", err)
	}
	return jobID, version, nil
}

// ChunkRef is a chunk with its document context, for building prompts.
type ChunkRef struct {
	ID, DocumentID, Filename, HeadingPath string
	Ordinal, Page                         int
	Text                                  string
}

// ChunksForProject returns chunks of parsed documents in a stable order.
// It takes the project id from trusted job context (workers have no user).
func (s *Store) ChunksForProject(ctx context.Context, projectID string) ([]ChunkRef, error) {
	rows, err := s.pool.Query(ctx, `select c.id, d.id, d.filename, coalesce(c.heading_path,''), c.ordinal, coalesce(c.page,0), c.text
		from chunks c join documents d on d.id=c.document_id
		where d.project_id=$1 and d.status='parsed' order by d.created_at, d.id, c.ordinal`, projectID)
	if err != nil {
		return nil, fmt.Errorf("loading chunks: %w", err)
	}
	defer rows.Close()
	var out []ChunkRef
	for rows.Next() {
		var c ChunkRef
		if err := rows.Scan(&c.ID, &c.DocumentID, &c.Filename, &c.HeadingPath, &c.Ordinal, &c.Page, &c.Text); err != nil {
			return nil, fmt.Errorf("scanning chunk: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// RunProject returns the project a run belongs to and its status ("" project if missing).
func (s *Store) RunProject(ctx context.Context, runID string) (projectID, status string, err error) {
	err = s.pool.QueryRow(ctx, `select project_id::text, status from analysis_runs where id=$1`, runID).Scan(&projectID, &status)
	return projectID, status, notFound(err)
}

// FailRun marks a still-running run as failed.
func (s *Store) FailRun(ctx context.Context, runID, msg string) error {
	if utf8.RuneCountInString(msg) > 500 {
		msg = string([]rune(msg)[:500])
	}
	_, err := s.pool.Exec(ctx, `update analysis_runs set status='failed', error=$2 where id=$1 and status='running'`, runID, msg)
	if err != nil {
		return fmt.Errorf("failing run: %w", err)
	}
	return nil
}

// PersistRun writes the whole model and marks the run done, in one transaction.
// It returns false (writing nothing) if the run is no longer 'running', which
// makes a duplicated job execution harmless.
func (s *Store) PersistRun(ctx context.Context, runID string, m model.Model, summary any) (bool, error) {
	sum, err := json.Marshal(summary)
	if err != nil {
		return false, fmt.Errorf("encoding summary: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("starting tx: %w", err)
	}
	defer tx.Rollback(ctx)
	var status string
	if err := tx.QueryRow(ctx, `select status from analysis_runs where id=$1 for update`, runID).Scan(&status); err != nil {
		return false, notFound(err)
	}
	if status != "running" {
		return false, nil
	}
	w := &writer{tx: tx, ctx: ctx, run: runID}
	if err := w.write(m); err != nil {
		return false, err
	}
	if err := w.flushEvidence(); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `update analysis_runs set status='done', summary=$2, error=null where id=$1`, runID, sum); err != nil {
		return false, fmt.Errorf("finishing run: %w", err)
	}
	snap, err := buildModel(ctx, tx, runID)
	if err != nil {
		return false, fmt.Errorf("building model snapshot: %w", err)
	}
	if _, err := tx.Exec(ctx, `update analysis_runs set model_snapshot=$2 where id=$1`, runID, snap); err != nil {
		return false, fmt.Errorf("storing model snapshot: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("committing run: %w", err)
	}
	return true, nil
}

type writer struct {
	tx  pgx.Tx
	ctx context.Context
	run string
	ev  [][]any // evidence rows, copied in one go at the end
}

func (w *writer) insert(table, sql string, args ...any) (string, error) {
	var id string
	if err := w.tx.QueryRow(w.ctx, sql, args...).Scan(&id); err != nil {
		return "", fmt.Errorf("inserting %s: %w", table, err)
	}
	return id, nil
}

func (w *writer) evidence(subjectType, subjectID string, evs []model.Evidence) error {
	for _, e := range evs {
		var start, end *int
		if e.Located {
			start, end = &e.Start, &e.End
		}
		w.ev = append(w.ev, []any{w.run, subjectType, subjectID, e.ChunkID, e.Quote, start, end, !e.Located})
	}
	return nil
}

func (w *writer) flushEvidence() error {
	_, err := w.tx.CopyFrom(w.ctx, pgx.Identifier{"evidence"}, []string{"run_id", "subject_type", "subject_id", "chunk_id", "quote", "start_offset", "end_offset", "approximate"}, pgx.CopyFromRows(w.ev))
	if err != nil {
		return fmt.Errorf("copying evidence: %w", err)
	}
	return nil
}

func (w *writer) write(m model.Model) error {
	modules, entities, roles, screens := map[string]string{}, map[string]string{}, map[string]string{}, map[string]string{}
	entityModule := map[string]string{}
	fields := map[string]string{} // "entity\x00field" -> id
	for _, x := range m.Modules {
		id, err := w.insert("module", `insert into modules (run_id,name,description,status,assumption_reason) values ($1,$2,nullif($3,''),$4,nullif($5,'')) returning id`,
			w.run, x.Name, x.Description, x.Status, x.Reason)
		if err != nil {
			return err
		}
		modules[x.Name] = id
		if err := w.evidence("module", id, x.Evidence); err != nil {
			return err
		}
	}
	for _, x := range m.Entities {
		var mod any
		if id, ok := modules[x.Module]; ok {
			mod = id
		}
		aliases := x.Aliases
		if aliases == nil {
			aliases = []string{}
		}
		id, err := w.insert("entity", `insert into entities (run_id,module_id,name,aliases,description,status,assumption_reason) values ($1,$2,$3,$4,nullif($5,''),$6,nullif($7,'')) returning id`,
			w.run, mod, x.Name, aliases, x.Description, x.Status, x.Reason)
		if err != nil {
			return err
		}
		entities[x.Name], entityModule[x.Name] = id, x.Module
		if err := w.evidence("entity", id, x.Evidence); err != nil {
			return err
		}
		for _, f := range x.Fields {
			var enums any
			if len(f.EnumValues) > 0 {
				enums = f.EnumValues
			}
			fid, err := w.insert("field", `insert into entity_fields (entity_id,name,type,required,enum_values,status,assumption_reason) values ($1,$2,$3,$4,$5,$6,nullif($7,'')) returning id`,
				id, f.Name, f.Type, f.Required, enums, f.Status, f.Reason)
			if err != nil {
				return err
			}
			fields[x.Name+"\x00"+f.Name] = fid
		}
	}
	for _, x := range m.Relationships {
		id, err := w.insert("relationship", `insert into relationships (run_id,from_entity_id,to_entity_id,cardinality,label,status,assumption_reason) values ($1,$2,$3,$4,nullif($5,''),$6,nullif($7,'')) returning id`,
			w.run, entities[x.From], entities[x.To], x.Cardinality, x.Label, x.Status, x.Reason)
		if err != nil {
			return err
		}
		if err := w.evidence("relationship", id, x.Evidence); err != nil {
			return err
		}
	}
	for _, x := range m.Roles {
		id, err := w.insert("role", `insert into roles (run_id,name,description,status,assumption_reason) values ($1,$2,nullif($3,''),$4,nullif($5,'')) returning id`,
			w.run, x.Name, x.Description, x.Status, x.Reason)
		if err != nil {
			return err
		}
		roles[x.Name] = id
		if err := w.evidence("role", id, x.Evidence); err != nil {
			return err
		}
	}
	for _, x := range m.Screens {
		var ent, mod any
		if id, ok := entities[x.Entity]; ok {
			ent = id
			if mid, ok := modules[entityModule[x.Entity]]; ok {
				mod = mid
			}
		}
		id, err := w.insert("screen", `insert into screens (run_id,module_id,entity_id,name,kind,description,status,assumption_reason) values ($1,$2,$3,$4,$5,nullif($6,''),$7,nullif($8,'')) returning id`,
			w.run, mod, ent, x.Name, x.Kind, x.Description, x.Status, x.Reason)
		if err != nil {
			return err
		}
		screens[x.Name] = id
		if err := w.evidence("screen", id, x.Evidence); err != nil {
			return err
		}
		for i, f := range x.Fields {
			var ef any
			if fid, ok := fields[x.Entity+"\x00"+f.EntityField]; ok {
				ef = fid
			}
			if _, err := w.tx.Exec(w.ctx, `insert into screen_fields (screen_id,label,entity_field_id,widget,required,position) values ($1,$2,$3,nullif($4,''),$5,$6)`,
				id, f.Label, ef, f.Widget, f.Required, i); err != nil {
				return fmt.Errorf("inserting screen field: %w", err)
			}
		}
	}
	for _, x := range m.Permissions {
		subject := entities[x.Subject]
		if x.SubjectType == "screen" {
			subject = screens[x.Subject]
		}
		id, err := w.insert("permission", `insert into permissions (run_id,role_id,subject_type,subject_id,action,status,assumption_reason) values ($1,$2,$3,$4,$5,$6,nullif($7,'')) returning id`,
			w.run, roles[x.Role], x.SubjectType, subject, x.Action, x.Status, x.Reason)
		if err != nil {
			return err
		}
		if err := w.evidence("permission", id, x.Evidence); err != nil {
			return err
		}
	}
	for _, x := range m.FieldRestrictions {
		fid, ok := fields[x.Entity+"\x00"+x.Field]
		if !ok || roles[x.Role] == "" {
			continue // the analyst resolves these names; a stray one is skipped rather than half-saved
		}
		id, err := w.insert("field restriction", `insert into field_restrictions (run_id,role_id,entity_field_id,restriction,status,assumption_reason) values ($1,$2,$3,$4,$5,nullif($6,'')) returning id`,
			w.run, roles[x.Role], fid, x.Restriction, x.Status, x.Reason)
		if err != nil {
			return err
		}
		if err := w.evidence("field_restriction", id, x.Evidence); err != nil {
			return err
		}
	}
	for _, x := range m.Transitions {
		fid, ok := fields[x.Entity+"\x00"+x.Field]
		if !ok {
			continue
		}
		var role any
		if id := roles[x.Role]; id != "" {
			role = id
		}
		id, err := w.insert("transition", `insert into transitions (run_id,entity_field_id,from_state,to_state,action,role_id,status,assumption_reason) values ($1,$2,$3,$4,$5,$6,$7,nullif($8,'')) returning id`,
			w.run, fid, x.From, x.To, x.Action, role, x.Status, x.Reason)
		if err != nil {
			return err
		}
		if err := w.evidence("transition", id, x.Evidence); err != nil {
			return err
		}
	}
	return nil
}

// latestRun resolves the run to read: the given version, or the newest finished one.
func (s *Store) latestRun(ctx context.Context, owner, projectID string, version int) (runID string, v int, err error) {
	err = s.pool.QueryRow(ctx, `select r.id, r.version from analysis_runs r join projects p on p.id=r.project_id
		where p.id=$1 and p.owner_id=$2 and r.status='done' and ($3=0 or r.version=$3) order by r.version desc limit 1`,
		projectID, owner, version).Scan(&runID, &v)
	return runID, v, notFound(err)
}

// EntityCount is a plain SQL COUNT over the chosen run (version 0 = latest finished).
func (s *Store) EntityCount(ctx context.Context, owner, projectID string, version int) (count, v int, err error) {
	runID, v, err := s.latestRun(ctx, owner, projectID, version)
	if err != nil {
		return 0, 0, err
	}
	if err := s.pool.QueryRow(ctx, `select count(*) from entities where run_id=$1`, runID).Scan(&count); err != nil {
		return 0, 0, fmt.Errorf("counting entities: %w", err)
	}
	return count, v, nil
}

type Analysis struct {
	Version   int             `json:"version"`
	Status    string          `json:"status"`
	Summary   json.RawMessage `json:"summary"`
	Error     string          `json:"error,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// ListAnalyses pages newest version first; after is the version of the last item of the previous page.
func (s *Store) ListAnalyses(ctx context.Context, owner, projectID string, limit int, after string) ([]Analysis, error) {
	below := int(^uint32(0) >> 1)
	if after != "" {
		var err error
		if below, err = parseIntKey(after); err != nil {
			return nil, err
		}
	}
	rows, err := s.pool.Query(ctx, `select r.version, r.status, r.summary, coalesce(r.error,''), r.created_at
		from analysis_runs r join projects p on p.id=r.project_id where p.id=$1 and p.owner_id=$2 and r.version < $3 order by r.version desc limit $4`, projectID, owner, below, limit+1)
	if err != nil {
		return nil, fmt.Errorf("listing analyses: %w", err)
	}
	defer rows.Close()
	out := []Analysis{}
	for rows.Next() {
		var a Analysis
		if err := rows.Scan(&a.Version, &a.Status, &a.Summary, &a.Error, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning analysis: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func evSQL(subjectType, idExpr string) string {
	return fmt.Sprintf(`(select coalesce(jsonb_agg(jsonb_build_object('id',ev.id,'chunk_id',ev.chunk_id,'quote',ev.quote) order by ev.quote),'[]'::jsonb)
		from evidence ev where ev.subject_type='%s' and ev.subject_id=%s)`, subjectType, idExpr)
}

// ModelJSON returns the whole model of a run as one JSON document, built in SQL.
func (s *Store) ModelJSON(ctx context.Context, owner, projectID string, version int) (json.RawMessage, error) {
	runID, _, err := s.latestRun(ctx, owner, projectID, version)
	if err != nil {
		return nil, err
	}
	return s.ModelJSONRun(ctx, runID)
}

// buildModel assembles the model of a finished run in SQL (one statement, no per-row queries).
func buildModel(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, runID string) (json.RawMessage, error) {
	sql := strings.NewReplacer(
		"{EV_MODULE}", evSQL("module", "m.id"), "{EV_ENTITY}", evSQL("entity", "e.id"),
		"{EV_REL}", evSQL("relationship", "rel.id"), "{EV_ROLE}", evSQL("role", "ro.id"),
		"{EV_SCREEN}", evSQL("screen", "s.id"), "{EV_PERM}", evSQL("permission", "p.id"), "{EV_FR}", evSQL("field_restriction", "fr.id"), "{EV_TR}", evSQL("transition", "t.id"),
	).Replace(`select jsonb_build_object(
  'version', r.version, 'status', r.status, 'summary', r.summary,
  'modules', (select coalesce(jsonb_agg(jsonb_build_object('id',m.id,'name',m.name,'description',coalesce(m.description,''),
      'status',m.status,'assumption_reason',m.assumption_reason,'evidence',{EV_MODULE}) order by m.name),'[]'::jsonb) from modules m where m.run_id=r.id),
  'entities', (select coalesce(jsonb_agg(jsonb_build_object('id',e.id,'name',e.name,'aliases',e.aliases,'description',coalesce(e.description,''),
      'module',(select mm.name from modules mm where mm.id=e.module_id),'status',e.status,'assumption_reason',e.assumption_reason,
      'fields',(select coalesce(jsonb_agg(jsonb_build_object('id',f.id,'name',f.name,'type',f.type,'required',f.required,
          'enum_values',f.enum_values,'status',f.status,'assumption_reason',f.assumption_reason) order by f.name),'[]'::jsonb) from entity_fields f where f.entity_id=e.id),
      'evidence',{EV_ENTITY}) order by e.name),'[]'::jsonb) from entities e where e.run_id=r.id),
  'relationships', (select coalesce(jsonb_agg(jsonb_build_object('id',rel.id,'from',fe.name,'to',te.name,'from_entity_id',rel.from_entity_id,'to_entity_id',rel.to_entity_id,
      'cardinality',rel.cardinality,'label',coalesce(rel.label,''),'status',rel.status,'assumption_reason',rel.assumption_reason,'evidence',{EV_REL})
      order by fe.name, te.name, rel.label),'[]'::jsonb)
      from relationships rel join entities fe on fe.id=rel.from_entity_id join entities te on te.id=rel.to_entity_id where rel.run_id=r.id),
  'roles', (select coalesce(jsonb_agg(jsonb_build_object('id',ro.id,'name',ro.name,'description',coalesce(ro.description,''),
      'status',ro.status,'assumption_reason',ro.assumption_reason,'evidence',{EV_ROLE}) order by ro.name),'[]'::jsonb) from roles ro where ro.run_id=r.id),
  'screens', (select coalesce(jsonb_agg(jsonb_build_object('id',s.id,'name',s.name,'kind',s.kind,'description',coalesce(s.description,''),
      'entity',(select ee.name from entities ee where ee.id=s.entity_id),'module',(select mm.name from modules mm where mm.id=s.module_id),
      'status',s.status,'assumption_reason',s.assumption_reason,
      'fields',(select coalesce(jsonb_agg(jsonb_build_object('label',sf.label,'entity_field',(select ef.name from entity_fields ef where ef.id=sf.entity_field_id),
          'widget',coalesce(sf.widget,''),'required',sf.required) order by sf.position),'[]'::jsonb) from screen_fields sf where sf.screen_id=s.id),
      'evidence',{EV_SCREEN}) order by s.name),'[]'::jsonb) from screens s where s.run_id=r.id),
  'permissions', (select coalesce(jsonb_agg(jsonb_build_object('id',p.id,'role',pr.name,'subject_type',p.subject_type,'subject_id',p.subject_id,
      'subject',case p.subject_type when 'screen' then (select x.name from screens x where x.id=p.subject_id) else (select x.name from entities x where x.id=p.subject_id) end,
      'action',p.action,'status',p.status,'assumption_reason',p.assumption_reason,'evidence',{EV_PERM}) order by pr.name, p.subject_type, p.subject_id, p.action),'[]'::jsonb)
      from permissions p join roles pr on pr.id=p.role_id where p.run_id=r.id),
  'field_restrictions', (select coalesce(jsonb_agg(jsonb_build_object('id',fr.id,'role',fro.name,'entity',fe.name,'field',ff.name,
      'restriction',fr.restriction,'status',fr.status,'assumption_reason',fr.assumption_reason,'evidence',{EV_FR})
      order by fro.name, fe.name, ff.name),'[]'::jsonb)
      from field_restrictions fr join roles fro on fro.id=fr.role_id join entity_fields ff on ff.id=fr.entity_field_id
      join entities fe on fe.id=ff.entity_id where fr.run_id=r.id),
  'transitions', (select coalesce(jsonb_agg(jsonb_build_object('id',t.id,'entity',te.name,'field',tf.name,'from',t.from_state,'to',t.to_state,
      'action',t.action,'role',(select tr.name from roles tr where tr.id=t.role_id),'status',t.status,'assumption_reason',t.assumption_reason,'evidence',{EV_TR})
      order by te.name, tf.name, t.from_state, t.to_state),'[]'::jsonb)
      from transitions t join entity_fields tf on tf.id=t.entity_field_id join entities te on te.id=tf.entity_id where t.run_id=r.id)
) from analysis_runs r where r.id=$1 and r.status='done'`)
	var out json.RawMessage
	if err := q.QueryRow(ctx, sql, runID).Scan(&out); err != nil {
		return nil, notFound(err)
	}
	return out, nil
}

// ModelJSONRun returns the model of a finished run: the immutable snapshot written when the run
// was persisted, with the project's overrides applied. Runs from before snapshots existed are
// built once here and stored. Callers pass a run id taken from trusted code (a job or a checked
// lookup), never from a model or a request body.
func (s *Store) ModelJSONRun(ctx context.Context, runID string) (json.RawMessage, error) {
	pid, out, err := s.modelBase(ctx, runID)
	if err != nil {
		return nil, err
	}
	ovs, err := s.Overrides(ctx, pid)
	if err != nil {
		return nil, err
	}
	return ApplyOverrides(out, ovs) // people's decisions apply to every analysis, old or new
}

// modelBase is the run's snapshot with manual items applied but no decisions yet.
func (s *Store) modelBase(ctx context.Context, runID string) (pid string, out json.RawMessage, err error) {
	err = s.pool.QueryRow(ctx, `select project_id, model_snapshot from analysis_runs where id=$1 and status='done'`, runID).Scan(&pid, &out)
	if err != nil {
		return "", nil, notFound(err)
	}
	if out == nil {
		if out, err = buildModel(ctx, s.pool, runID); err != nil {
			return "", nil, err
		}
		if _, err := s.pool.Exec(ctx, `update analysis_runs set model_snapshot=$2 where id=$1 and model_snapshot is null`, runID, out); err != nil {
			return "", nil, fmt.Errorf("storing model snapshot: %w", err)
		}
	}
	manual, err := s.manualRows(ctx, pid)
	if err != nil {
		return "", nil, err
	}
	if out, err = applyManual(out, manual); err != nil { // before overrides: a person can still reject what they added
		return "", nil, err
	}
	return pid, out, nil
}

type EvidenceDetail struct {
	ID          string `json:"id"`
	Quote       string `json:"quote"`
	Document    string `json:"document"`
	DocumentID  string `json:"document_id"`
	ChunkID     string `json:"chunk_id"`
	HeadingPath string `json:"heading_path"`
	Page        *int   `json:"page"`
	ChunkText   string `json:"chunk_text"`
	QuoteStart  int    `json:"quote_start"` // rune offsets into chunk_text; -1 if not found
	QuoteEnd    int    `json:"quote_end"`
}

func (s *Store) EvidenceDetail(ctx context.Context, owner, id string) (EvidenceDetail, error) {
	var d EvidenceDetail
	err := s.pool.QueryRow(ctx, `select ev.id, ev.quote, doc.filename, doc.id, c.id, coalesce(c.heading_path,''), c.page, c.text
		from evidence ev join chunks c on c.id=ev.chunk_id join documents doc on doc.id=c.document_id join projects p on p.id=doc.project_id
		where ev.id=$1 and p.owner_id=$2`, id, owner).
		Scan(&d.ID, &d.Quote, &d.Document, &d.DocumentID, &d.ChunkID, &d.HeadingPath, &d.Page, &d.ChunkText)
	if errors.Is(err, pgx.ErrNoRows) { // a quote a person selected is stored with its manual item, not in evidence
		err = s.pool.QueryRow(ctx, `select e->>'id', e->>'quote', doc.filename, doc.id, c.id, coalesce(c.heading_path,''), c.page, c.text
			from manual_items mi, jsonb_array_elements(mi.evidence) e
			join chunks c on c.id=(e->>'chunk_id')::uuid join documents doc on doc.id=c.document_id join projects p on p.id=doc.project_id
			where e->>'id'=$1 and p.owner_id=$2 and mi.project_id=p.id`, id, owner).
			Scan(&d.ID, &d.Quote, &d.Document, &d.DocumentID, &d.ChunkID, &d.HeadingPath, &d.Page, &d.ChunkText)
	}
	if err != nil {
		return d, notFound(err)
	}
	if start, end, ok := model.FindQuote(d.ChunkText, d.Quote); ok {
		d.QuoteStart, d.QuoteEnd = start, end
	} else {
		d.QuoteStart, d.QuoteEnd = -1, -1
	}
	return d, nil
}

// TouchJob refreshes a running job's lock so a live handler is not reclaimed.
// It reports false once the job is no longer running (cancelled), so the worker can stop the handler.
func (s *Store) TouchJob(ctx context.Context, id string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `update jobs set locked_at=now() where id=$1 and status='running'`, id)
	if err != nil {
		return false, fmt.Errorf("touching job: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}
