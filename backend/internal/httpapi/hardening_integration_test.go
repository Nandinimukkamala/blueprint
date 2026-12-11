//go:build integration

package httpapi

import (
	"archive/zip"
	"blueprint/internal/config"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestOversizedUploadIsRejected(t *testing.T) {
	e := newEnv(t, nil) // MaxUploadMB is 1 in the test config
	tok := e.register("a@example.com")
	pid := e.project(tok)
	if code, b := e.upload(tok, pid, "big.txt", bytes.Repeat([]byte("a"), 2<<20)); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload: %d %s", code, b)
	}
}

func TestDocxZipBombIsStoredAsFailedNotParsed(t *testing.T) {
	e := newEnv(t, nil)
	tok := e.register("a@example.com")
	pid := e.project(tok)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	fmt.Fprintf(w, `<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>%s</w:t></w:r></w:p></w:body></w:document>`, strings.Repeat("a", 30<<20))
	zw.Close()
	if buf.Len() > 1<<20 {
		t.Fatalf("bomb should fit under the upload limit, got %d bytes", buf.Len())
	}
	code, b := e.upload(tok, pid, "bomb.docx", buf.Bytes())
	var d struct{ Status, Error string }
	json.Unmarshal(b, &d)
	if code != 201 || d.Status != "failed" || !strings.Contains(d.Error, "too much text") {
		t.Fatalf("bomb: %d %s", code, b)
	}
}

func TestErrorsAndResponsesCarryRequestIDAndSecurityHeaders(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.WebOrigin = "https://app.example.test" })
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/me", nil)
	req.Header.Set("Origin", "https://evil.example.test")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var eb struct {
		Error struct {
			RequestID string `json:"request_id"`
		}
	}
	json.NewDecoder(resp.Body).Decode(&eb)
	if id := resp.Header.Get("X-Request-Id"); id == "" || eb.Error.RequestID != id {
		t.Errorf("request id header %q, body %q", id, eb.Error.RequestID)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("X-Frame-Options") != "DENY" || resp.Header.Get("Content-Security-Policy") == "" {
		t.Errorf("security headers missing: %v", resp.Header)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("an unknown origin must not get CORS headers")
	}
	// the configured origin is allowed, including the preflight
	pre, _ := http.NewRequest("OPTIONS", e.srv.URL+"/api/projects", nil)
	pre.Header.Set("Origin", "https://app.example.test")
	r2, err := http.DefaultClient.Do(pre)
	if err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	if r2.StatusCode != 204 || r2.Header.Get("Access-Control-Allow-Origin") != "https://app.example.test" {
		t.Errorf("preflight: %d %v", r2.StatusCode, r2.Header)
	}
}

func TestExpensiveEndpointsAreRateLimitedPerUser(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.UserRPM = 2 })
	a, b := e.register("a@example.com"), e.register("b@example.com")
	pa, pb := e.project(a), e.project(b)
	var codes []int
	for i := 0; i < 3; i++ {
		c, _ := e.upload(a, pa, fmt.Sprintf("n%d.txt", i), []byte(fmt.Sprintf("doc %d", i)))
		codes = append(codes, c)
	}
	if codes[0] != 201 || codes[1] != 201 || codes[2] != 429 {
		t.Fatalf("user a codes: %v", codes)
	}
	if c, _ := e.upload(b, pb, "x.txt", []byte("hello")); c != 201 {
		t.Fatalf("user b must have their own budget, got %d", c)
	}
}

func TestOnlyOneAnalysisRunsPerProject(t *testing.T) {
	e := newEnv(t, nil) // no worker: the first job stays queued
	tok := e.register("a@example.com")
	pid := e.project(tok)
	if c, b := e.upload(tok, pid, "po.md", sample(t)); c != 201 {
		t.Fatalf("upload %d %s", c, b)
	}
	if c, b := e.do("POST", "/api/projects/"+pid+"/analyses", tok, nil); c != 202 {
		t.Fatalf("first analysis %d %s", c, b)
	}
	c, b := e.do("POST", "/api/projects/"+pid+"/analyses", tok, nil)
	if c != 409 || !strings.Contains(string(b), "analysis_running") {
		t.Fatalf("second analysis %d %s", c, b)
	}
}

func TestUsageEndpointIsOwnerScoped(t *testing.T) {
	e := newEnv(t, nil)
	tok := e.register("a@example.com")
	pid := e.project(tok)
	c, b := e.do("GET", "/api/projects/"+pid+"/usage", tok, nil)
	var u struct {
		TokensToday int64 `json:"tokens_today"`
		Budget      int64
	}
	json.Unmarshal(b, &u)
	if c != 200 || u.TokensToday != 0 {
		t.Fatalf("usage %d %s", c, b)
	}
	if c, _ := e.do("GET", "/api/projects/"+pid+"/usage", e.register("b@example.com"), nil); c != 404 {
		t.Fatalf("another user's usage: %d", c)
	}
}
