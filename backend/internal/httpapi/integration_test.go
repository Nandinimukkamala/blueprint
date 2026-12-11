//go:build integration

package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"blueprint/internal/config"
	"blueprint/internal/jobs"
	"blueprint/internal/store"
	"blueprint/internal/testdb"
)

const secret = "0123456789012345678901234567890123"

type env struct {
	t       *testing.T
	st      *store.Store
	srv     *httptest.Server
	handler http.Handler
}

func newEnv(t *testing.T, mut func(*config.Config)) *env {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	cfg := config.Config{DatabaseURL: "x", JWTSecret: secret, TokenTTL: time.Hour, MaxUploadMB: 1, LoginRPM: 100, MaxAttempts: 3}
	if mut != nil {
		mut(&cfg)
	}
	h := New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)), []string{"backend", "frontend", "architecture", "security"}, nil)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &env{t, st, srv, h}
}

func (e *env) do(method, path, token string, body any) (int, []byte) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func (e *env) register(email string) string {
	e.t.Helper()
	code, b := e.do("POST", "/api/auth/register", "", map[string]string{"email": email, "password": "password123"})
	if code != 201 {
		e.t.Fatalf("register %d %s", code, b)
	}
	var r struct{ Token string }
	json.Unmarshal(b, &r)
	return r.Token
}

func (e *env) project(token string) string {
	e.t.Helper()
	code, b := e.do("POST", "/api/projects", token, map[string]string{"name": "P"})
	if code != 201 {
		e.t.Fatalf("create project %d %s", code, b)
	}
	var p struct{ ID string }
	json.Unmarshal(b, &p)
	return p.ID
}

func (e *env) upload(token, project, filename string, data []byte) (int, []byte) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", filename)
	fw.Write(data)
	mw.Close()
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/projects/"+project+"/documents", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func sample(t *testing.T) []byte {
	b, err := os.ReadFile("../../../sample/purchase-order-module.md")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestHappyPath(t *testing.T) {
	e := newEnv(t, nil)
	if code, _ := e.do("GET", "/healthz", "", nil); code != 200 {
		t.Fatalf("healthz %d", code)
	}
	e.register("a@example.com")
	code, b := e.do("POST", "/api/auth/login", "", map[string]string{"email": "A@Example.com", "password": "password123"})
	if code != 200 {
		t.Fatalf("login %d %s", code, b)
	}
	var lr struct{ Token string }
	json.Unmarshal(b, &lr)
	if code, b := e.do("GET", "/api/me", lr.Token, nil); code != 200 || !strings.Contains(string(b), "a@example.com") {
		t.Fatalf("me %d %s", code, b)
	}
	pid := e.project(lr.Token)

	code, b = e.upload(lr.Token, pid, "po.md", sample(t))
	if code != 201 {
		t.Fatalf("upload %d %s", code, b)
	}
	var doc store.Document
	json.Unmarshal(b, &doc)
	if doc.Status != "parsed" {
		t.Fatalf("status %q", doc.Status)
	}
	code, b = e.do("GET", "/api/documents/"+doc.ID+"/chunks", lr.Token, nil)
	var chunkPage struct{ Items []store.Chunk }
	json.Unmarshal(b, &chunkPage)
	chunks := chunkPage.Items
	if code != 200 || len(chunks) == 0 || chunks[0].Ordinal != 0 {
		t.Fatalf("chunks %d %s", code, b)
	}
	if code, b := e.do("GET", "/api/projects/"+pid+"/documents", lr.Token, nil); code != 200 || !strings.Contains(string(b), doc.ID) {
		t.Fatalf("list docs %d %s", code, b)
	}

	// same file again -> clear duplicate error
	code, b = e.upload(lr.Token, pid, "copy.md", sample(t))
	if code != 409 || !strings.Contains(string(b), "duplicate_document") {
		t.Fatalf("duplicate %d %s", code, b)
	}

	if code, _ := e.do("DELETE", "/api/documents/"+doc.ID, lr.Token, nil); code != 204 {
		t.Fatalf("delete doc %d", code)
	}
	if code, _ := e.do("DELETE", "/api/projects/"+pid, lr.Token, nil); code != 204 {
		t.Fatalf("delete project %d", code)
	}
	if code, _ := e.do("GET", "/api/projects/"+pid, lr.Token, nil); code != 404 {
		t.Fatalf("deleted project still readable: %d", code)
	}
}

func TestAuthErrors(t *testing.T) {
	e := newEnv(t, nil)
	e.register("a@example.com")
	if code, _ := e.do("POST", "/api/auth/register", "", map[string]string{"email": "a@example.com", "password": "password123"}); code != 409 {
		t.Fatalf("duplicate register %d", code)
	}
	if code, _ := e.do("POST", "/api/auth/register", "", map[string]string{"email": "bad", "password": "password123"}); code != 400 {
		t.Fatalf("bad email %d", code)
	}
	if code, _ := e.do("POST", "/api/auth/register", "", map[string]string{"email": "b@example.com", "password": "short"}); code != 400 {
		t.Fatalf("short password %d", code)
	}
	// wrong password and unknown user give the same response
	c1, b1 := e.do("POST", "/api/auth/login", "", map[string]string{"email": "a@example.com", "password": "wrongwrong"})
	c2, b2 := e.do("POST", "/api/auth/login", "", map[string]string{"email": "nobody@example.com", "password": "wrongwrong"})
	strip := func(b []byte) string { // request ids differ per request by design
		var v struct {
			Error struct{ Code, Message string }
		}
		json.Unmarshal(b, &v)
		return v.Error.Code + "|" + v.Error.Message
	}
	if c1 != 401 || c2 != 401 || strip(b1) != strip(b2) {
		t.Fatalf("login errors differ: %d %s / %d %s", c1, b1, c2, b2)
	}
	if code, _ := e.do("GET", "/api/me", "", nil); code != 401 {
		t.Fatalf("no token %d", code)
	}
	if code, _ := e.do("GET", "/api/projects", "garbage", nil); code != 401 {
		t.Fatalf("bad token %d", code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.LoginRPM = 3 })
	var last int
	for i := 0; i < 5; i++ {
		last, _ = e.do("POST", "/api/auth/login", "", map[string]string{"email": "x@example.com", "password": "wrongwrong"})
	}
	if last != 429 {
		t.Fatalf("5th attempt got %d, want 429", last)
	}
}

func TestOwnershipIsolation(t *testing.T) {
	e := newEnv(t, nil)
	alice, bob := e.register("alice@example.com"), e.register("bob@example.com")
	pid := e.project(alice)
	_, b := e.upload(alice, pid, "po.md", sample(t))
	var doc store.Document
	json.Unmarshal(b, &doc)
	jobID, err := e.st.Enqueue(context.Background(), pid, "noop", map[string]any{}, 1)
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ method, path string }{
		{"GET", "/api/projects/" + pid},
		{"DELETE", "/api/projects/" + pid},
		{"GET", "/api/projects/" + pid + "/documents"},
		{"GET", "/api/documents/" + doc.ID + "/chunks"},
		{"DELETE", "/api/documents/" + doc.ID},
		{"GET", "/api/jobs/" + jobID + "/events"},
	} {
		if code, _ := e.do(c.method, c.path, bob, nil); code != 404 {
			t.Errorf("%s %s as other user: %d, want 404", c.method, c.path, code)
		}
	}
	if code, _ := e.upload(bob, pid, "x.md", []byte("# hi")); code != 404 {
		t.Errorf("upload into other user's project: %d, want 404", code)
	}
	if code, b := e.do("GET", "/api/projects", bob, nil); code != 200 || !strings.Contains(string(b), `"items":[]`) {
		t.Errorf("bob's project list: %d %s", code, b)
	}
	// owner is unaffected
	if code, _ := e.do("GET", "/api/documents/"+doc.ID+"/chunks", alice, nil); code != 200 {
		t.Errorf("owner lost access: %d", code)
	}
	// malformed ids are 404, not 500
	if code, _ := e.do("GET", "/api/projects/not-a-uuid", alice, nil); code != 404 {
		t.Errorf("bad id: %d", code)
	}
}

func TestUploadValidation(t *testing.T) {
	e := newEnv(t, nil)
	tok := e.register("a@example.com")
	pid := e.project(tok)
	tests := []struct {
		name, file string
		data       []byte
		want       int
	}{
		{"executable renamed to md", "evil.md", []byte("MZ\x90\x00\x03\x00\x00\x00"), 415},
		{"unknown extension", "a.csv", []byte("a,b\n1,2"), 415},
		{"empty", "a.md", nil, 400},
		{"too large", "big.txt", bytes.Repeat([]byte("a "), 600<<10), 413},
		{"corrupt pdf is stored as failed", "bad.pdf", []byte("%PDF-1.4 this is not a pdf"), 201},
		{"path in filename", "../../etc/passwd.md", []byte("# ok"), 201},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, b := e.upload(tok, pid, tt.file, tt.data)
			if code != tt.want {
				t.Fatalf("got %d %s, want %d", code, b, tt.want)
			}
			var d store.Document
			json.Unmarshal(b, &d)
			if tt.name == "corrupt pdf is stored as failed" && (d.Status != "failed" || d.Error == "") {
				t.Fatalf("doc %+v", d)
			}
			if tt.name == "path in filename" && d.Filename != "passwd.md" {
				t.Fatalf("filename %q", d.Filename)
			}
		})
	}
}

// readSSE collects "id:event" pairs until the server closes the stream.
func readSSE(t *testing.T, url, token, lastID string) []string {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := http.DefaultClient.Do(req.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("sse status %d type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	var out []string
	var id string
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		line := sc.Text()
		if v, ok := strings.CutPrefix(line, "id: "); ok {
			id = v
		}
		if v, ok := strings.CutPrefix(line, "event: "); ok {
			out = append(out, id+":"+v)
		}
	}
	return out
}

func TestSSEStreamAndResume(t *testing.T) {
	e := newEnv(t, nil)
	tok := e.register("a@example.com")
	pid := e.project(tok)

	ctx, cancel := context.WithCancel(context.Background())
	w := &jobs.Worker{Store: e.st, Concurrency: 1, PollInterval: 20 * time.Millisecond, BackoffBase: 10 * time.Millisecond,
		Lease: time.Minute, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Handlers: map[string]jobs.Handler{
			"steps": func(ctx context.Context, j store.Job, emit jobs.Emit) error {
				for i := 1; i <= 3; i++ {
					emit(ctx, "progress", map[string]int{"step": i})
					time.Sleep(30 * time.Millisecond)
				}
				return nil
			},
			"crash": func(ctx context.Context, j store.Job, emit jobs.Emit) error { return errors.New("boom") },
		}}
	done := make(chan struct{})
	go func() { _ = w.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	id, _ := e.st.Enqueue(context.Background(), pid, "steps", map[string]any{}, 3)
	got := readSSE(t, e.srv.URL+"/api/jobs/"+id+"/events", tok, "")
	var kinds []string
	for _, g := range got {
		kinds = append(kinds, strings.SplitN(g, ":", 2)[1])
	}
	if want := "log progress progress progress done"; strings.Join(kinds, " ") != want {
		t.Fatalf("events %v, want %s", kinds, want)
	}
	// ids strictly increasing = in order
	prev := int64(0)
	for _, g := range got {
		var n int64
		fmt.Sscanf(g, "%d:", &n)
		if n <= prev {
			t.Fatalf("out of order ids: %v", got)
		}
		prev = n
	}
	// resume after the 2nd event: only the later ones
	firstTwoLast := strings.SplitN(got[1], ":", 2)[0]
	resumed := readSSE(t, e.srv.URL+"/api/jobs/"+id+"/events", tok, firstTwoLast)
	if len(resumed) != len(got)-2 || resumed[0] != got[2] {
		t.Fatalf("resume got %v, want %v", resumed, got[2:])
	}

	// a failing job: stream shows each failed attempt, the last says will_retry=false, then ends
	bad, _ := e.st.Enqueue(context.Background(), pid, "crash", map[string]any{}, 2)
	got = readSSE(t, e.srv.URL+"/api/jobs/"+bad+"/events", tok, "")
	if n := len(got); n != 4 || !strings.HasSuffix(got[n-1], ":error") {
		t.Fatalf("failing job events: %v", got)
	}
}
