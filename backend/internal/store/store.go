// Package store holds all SQL. Every query on project data is scoped by owner.
package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrDuplicate = errors.New("duplicate")
)

type Store struct {
	pool *pgxpool.Pool
	// MaxActiveAnalyses caps queued+running analyses across all projects (0 = no cap).
	MaxActiveAnalyses int
	queries           *queryCounter
}

// queryCounter counts statements sent to the database (tests assert query counts do not grow with data).
type queryCounter struct{ n atomic.Int64 }

func (c *queryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}
func (c *queryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// QueryCount is the number of statements issued so far.
func (s *Store) QueryCount() int64 { return s.queries.n.Load() }

func New(ctx context.Context, url string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parsing database url: %w", err)
	}
	qc := &queryCounter{}
	cfg.ConnConfig.Tracer = qc
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connecting to database: %w", err)
	}
	return &Store{pool: pool, queries: qc}, nil
}

func (s *Store) Close()                         { s.pool.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// isUnique reports a unique-constraint violation.
func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

type User struct {
	ID, Email, PasswordHash string
}

func (s *Store) CreateUser(ctx context.Context, email, hash string) (User, error) {
	u := User{Email: email, PasswordHash: hash}
	err := s.pool.QueryRow(ctx, `insert into users (email, password_hash) values ($1,$2) returning id`, email, hash).Scan(&u.ID)
	if isUnique(err) {
		return User{}, ErrDuplicate
	}
	if err != nil {
		return User{}, fmt.Errorf("creating user: %w", err)
	}
	return u, nil
}

func (s *Store) UserByEmail(ctx context.Context, email string) (User, error) {
	var u User
	err := s.pool.QueryRow(ctx, `select id, email, password_hash from users where email=$1`, email).Scan(&u.ID, &u.Email, &u.PasswordHash)
	return u, notFound(err)
}

func (s *Store) UserByID(ctx context.Context, id string) (User, error) {
	var u User
	err := s.pool.QueryRow(ctx, `select id, email, password_hash from users where id=$1`, id).Scan(&u.ID, &u.Email, &u.PasswordHash)
	return u, notFound(err)
}

type Project struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

func (s *Store) CreateProject(ctx context.Context, owner, name, desc string) (Project, error) {
	p := Project{Name: name, Description: desc}
	err := s.pool.QueryRow(ctx, `insert into projects (owner_id, name, description) values ($1,$2,$3) returning id, created_at`,
		owner, name, desc).Scan(&p.ID, &p.CreatedAt)
	if err != nil {
		return Project{}, fmt.Errorf("creating project: %w", err)
	}
	return p, nil
}

// Cursor keys: "<RFC3339Nano time>|<id>" for time-ordered lists, a decimal number for ordinals/versions.
// The list functions return up to limit+1 rows so the caller can tell whether another page exists.

// TimeKey is the cursor key of an item ordered by (created_at, id).
func TimeKey(t time.Time, id string) string { return t.UTC().Format(time.RFC3339Nano) + "|" + id }

func parseTimeKey(after string) (t time.Time, id string, err error) {
	ts, id, ok := strings.Cut(after, "|")
	if !ok {
		return t, "", ErrBadCursor
	}
	if t, err = time.Parse(time.RFC3339Nano, ts); err != nil {
		return t, "", ErrBadCursor
	}
	var u pgtype.UUID
	if u.Scan(id) != nil {
		return t, "", ErrBadCursor
	}
	return t, id, nil
}

func parseIntKey(after string) (int, error) {
	n, err := strconv.Atoi(after)
	if err != nil || n < 0 {
		return 0, ErrBadCursor
	}
	return n, nil
}

// ErrBadCursor means the page cursor is not one this server issued.
var ErrBadCursor = errors.New("bad cursor")

// ListProjects pages newest first; after is the TimeKey of the last item of the previous page ("" = first page).
func (s *Store) ListProjects(ctx context.Context, owner string, limit int, after string) ([]Project, error) {
	t, id := time.Now().AddDate(100, 0, 0), "ffffffff-ffff-ffff-ffff-ffffffffffff"
	if after != "" {
		var err error
		if t, id, err = parseTimeKey(after); err != nil {
			return nil, err
		}
	}
	rows, err := s.pool.Query(ctx, `select id, name, coalesce(description,''), created_at from projects
		where owner_id=$1 and (created_at, id) < ($2, $3::uuid) order by created_at desc, id desc limit $4`, owner, t, id, limit+1)
	if err != nil {
		return nil, fmt.Errorf("listing projects: %w", err)
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning project: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetProject(ctx context.Context, owner, id string) (Project, error) {
	var p Project
	err := s.pool.QueryRow(ctx, `select id, name, coalesce(description,''), created_at from projects where id=$1 and owner_id=$2`, id, owner).
		Scan(&p.ID, &p.Name, &p.Description, &p.CreatedAt)
	return p, notFound(err)
}

func (s *Store) DeleteProject(ctx context.Context, owner, id string) error {
	return affected(s.pool.Exec(ctx, `delete from projects where id=$1 and owner_id=$2`, id, owner))
}

func affected(tag pgconn.CommandTag, err error) error {
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

type Document struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	Filename    string    `json:"filename"`
	Mime        string    `json:"mime"`
	SizeBytes   int64     `json:"size_bytes"`
	ContentHash string    `json:"content_hash"`
	Status      string    `json:"status"`
	Error       string    `json:"error,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type Chunk struct {
	ID          string `json:"id"`
	Ordinal     int    `json:"ordinal"`
	HeadingPath string `json:"heading_path"`
	Page        *int   `json:"page"`
	Text        string `json:"text"`
}

// ChunkIn is a chunk to insert (Page 0 means unknown).
type ChunkIn struct {
	Ordinal     int
	HeadingPath string
	Page        int
	Text        string
}

// AddDocument inserts the document and its chunks atomically. The caller must
// already have verified project ownership. ErrDuplicate means same content_hash in project.
func (s *Store) AddDocument(ctx context.Context, d Document, chunks []ChunkIn) (Document, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Document{}, fmt.Errorf("starting tx: %w", err)
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `insert into documents (project_id, filename, mime, size_bytes, content_hash, status, error)
		values ($1,$2,$3,$4,$5,$6,nullif($7,'')) returning id, created_at`,
		d.ProjectID, d.Filename, d.Mime, d.SizeBytes, d.ContentHash, d.Status, d.Error).Scan(&d.ID, &d.CreatedAt)
	if isUnique(err) {
		return Document{}, ErrDuplicate
	}
	if err != nil {
		return Document{}, fmt.Errorf("inserting document: %w", err)
	}
	rows := make([][]any, len(chunks))
	for i, c := range chunks {
		var page, heading any
		if c.Page > 0 {
			page = c.Page
		}
		if c.HeadingPath != "" {
			heading = c.HeadingPath
		}
		rows[i] = []any{d.ID, c.Ordinal, heading, page, c.Text}
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"chunks"}, []string{"document_id", "ordinal", "heading_path", "page", "text"}, pgx.CopyFromRows(rows)); err != nil {
		return Document{}, fmt.Errorf("copying chunks: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Document{}, fmt.Errorf("committing document: %w", err)
	}
	return d, nil
}

// ListDocuments pages oldest first; after is the TimeKey of the last item of the previous page.
func (s *Store) ListDocuments(ctx context.Context, owner, projectID string, limit int, after string) ([]Document, error) {
	t, id := time.Time{}, "00000000-0000-0000-0000-000000000000"
	if after != "" {
		var err error
		if t, id, err = parseTimeKey(after); err != nil {
			return nil, err
		}
	}
	rows, err := s.pool.Query(ctx, `select d.id, d.project_id, d.filename, d.mime, d.size_bytes, d.content_hash, d.status, coalesce(d.error,''), d.created_at
		from documents d join projects p on p.id=d.project_id where p.id=$1 and p.owner_id=$2 and (d.created_at, d.id) > ($3, $4::uuid)
		order by d.created_at, d.id limit $5`, projectID, owner, t, id, limit+1)
	if err != nil {
		return nil, fmt.Errorf("listing documents: %w", err)
	}
	defer rows.Close()
	out := []Document{}
	for rows.Next() {
		var d Document
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.Filename, &d.Mime, &d.SizeBytes, &d.ContentHash, &d.Status, &d.Error, &d.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning document: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) DeleteDocument(ctx context.Context, owner, id string) error {
	return affected(s.pool.Exec(ctx, `delete from documents d using projects p where d.id=$1 and p.id=d.project_id and p.owner_id=$2`, id, owner))
}

// ListChunks pages by ordinal; after is the ordinal of the last chunk of the previous page.
func (s *Store) ListChunks(ctx context.Context, owner, docID string, limit int, after string) ([]Chunk, error) {
	last := -1
	if after != "" {
		var err error
		if last, err = parseIntKey(after); err != nil {
			return nil, err
		}
	}
	rows, err := s.pool.Query(ctx, `select c.id, c.ordinal, coalesce(c.heading_path,''), c.page, c.text
		from chunks c join documents d on d.id=c.document_id join projects p on p.id=d.project_id
		where d.id=$1 and p.owner_id=$2 and c.ordinal > $3 order by c.ordinal limit $4`, docID, owner, last, limit+1)
	if err != nil {
		return nil, fmt.Errorf("listing chunks: %w", err)
	}
	defer rows.Close()
	out := []Chunk{}
	for rows.Next() {
		var c Chunk
		if err := rows.Scan(&c.ID, &c.Ordinal, &c.HeadingPath, &c.Page, &c.Text); err != nil {
			return nil, fmt.Errorf("scanning chunk: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 && after == "" { // distinguish "no chunks" from "not yours / not found"
		var one int
		err := s.pool.QueryRow(ctx, `select 1 from documents d join projects p on p.id=d.project_id where d.id=$1 and p.owner_id=$2`, docID, owner).Scan(&one)
		if err != nil {
			return nil, notFound(err)
		}
	}
	return out, nil
}
