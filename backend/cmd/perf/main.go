// Command perf measures a running stack (make up) and prints a markdown report: upload and
// analysis wall time per sample, then p50/p95 for GET model, GET evidence and POST ask.
// Standard library only. It uses a throwaway user. With LLM_PROVIDER=gemini it makes real
// LLM calls, so run it on demand (make perf), never from make test.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type client struct {
	base, token string
	h           *http.Client
}

func (c *client) do(method, path string, body any, out any) (int, error) {
	var rd io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case *bytes.Buffer:
		rd = b
	default:
		j, _ := json.Marshal(b)
		rd, ct = bytes.NewReader(j), "application/json"
	}
	req, _ := http.NewRequest(method, c.base+"/api"+path, rd)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if mb, ok := body.(*bytes.Buffer); ok && mb != nil {
		req.Header.Set("Content-Type", mpType)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.h.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if out != nil && resp.StatusCode < 300 {
		if err := json.Unmarshal(data, out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

var mpType string

func rnd(n int) string { b := make([]byte, n); _, _ = rand.Read(b); return hex.EncodeToString(b) }

func pct(d []time.Duration, p float64) time.Duration {
	if len(d) == 0 {
		return 0
	}
	s := append([]time.Duration(nil), d...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[min(len(s)-1, int(p*float64(len(s))))]
}

// load sends n requests with conc workers and returns latencies of 2xx and the count per status.
func load(n, conc int, f func() int) (ok []time.Duration, codes map[int]int) {
	codes = map[int]int{}
	var mu sync.Mutex
	jobs := make(chan struct{}, n)
	for i := 0; i < n; i++ {
		jobs <- struct{}{}
	}
	close(jobs)
	var wg sync.WaitGroup
	for w := 0; w < conc; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range jobs {
				t := time.Now()
				code := f()
				d := time.Since(t)
				mu.Lock()
				codes[code]++
				if code >= 200 && code < 300 {
					ok = append(ok, d)
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return
}

func findEvidenceID(v any) string {
	switch x := v.(type) {
	case map[string]any:
		if ev, ok := x["evidence"].([]any); ok {
			for _, e := range ev {
				if m, ok := e.(map[string]any); ok {
					if id, ok := m["id"].(string); ok && id != "" {
						return id
					}
				}
			}
		}
		for _, c := range x {
			if id := findEvidenceID(c); id != "" {
				return id
			}
		}
	case []any:
		for _, c := range x {
			if id := findEvidenceID(c); id != "" {
				return id
			}
		}
	}
	return ""
}

func main() {
	api := flag.String("api", "http://127.0.0.1:18080", "API base URL")
	dir := flag.String("samples", "../sample", "sample folder")
	names := flag.String("docs", "purchase-order-module,hr-leave,inventory", "sample documents (without .md)")
	n := flag.Int("n", 200, "requests per endpoint")
	conc := flag.Int("c", 8, "concurrent requests")
	email := flag.String("email", "", "reuse this user (log in) instead of registering")
	password := flag.String("password", "", "password of -email")
	project := flag.String("project", "", "reuse this project (skips the analyses; -docs is ignored)")
	answers := flag.Int("answers", 0, "ask this many different questions one at a time and time the full answer (real LLM)")
	askLoad := flag.Bool("ask-load", true, "include the POST ask enqueue load test (needs USER_RPM high, or most requests get 429)")
	pause := flag.Duration("pause", 0, "wait this long between the questions of -answers (to stay under the provider's own rate limit)")
	incr := flag.String("incremental", "", "two document files a,b: analyse a, replace it with b, analyse again; prints wall time, calls and tokens of both runs")
	flag.Parse()

	c := &client{base: strings.TrimRight(*api, "/"), h: &http.Client{Timeout: 5 * time.Minute}}
	var auth struct{ Token string }
	creds := map[string]string{"email": "eval-" + rnd(4) + "@example.test", "password": rnd(12)}
	path := "/auth/register"
	if *email != "" {
		creds, path = map[string]string{"email": *email, "password": *password}, "/auth/login"
	}
	if code, err := c.do("POST", path, creds, &auth); err != nil || code >= 300 {
		fmt.Fprintln(os.Stderr, "auth failed", code, err)
		os.Exit(1)
	}
	c.token = auth.Token
	fmt.Printf("user %s password %s\n\n", creds["email"], creds["password"])

	if *incr != "" {
		incremental(c, strings.Split(*incr, ","))
		return
	}
	var lastPID string
	list := strings.Split(*names, ",")
	if *project != "" {
		lastPID, list = *project, nil
	} else {
		fmt.Println("| Sample | Upload + parse | Analysis wall | Version | Job id |")
		fmt.Println("|---|---|---|---|---|")
	}
	for _, name := range list {
		raw, err := os.ReadFile(filepath.Join(*dir, name+".md"))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		var p struct{ ID string }
		c.do("POST", "/projects", map[string]string{"name": "perf " + name}, &p)
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", name+".md")
		fw.Write(raw)
		mw.Close()
		mpType = mw.FormDataContentType()
		t0 := time.Now()
		if code, err := c.do("POST", "/projects/"+p.ID+"/documents", &buf, nil); err != nil || code >= 300 {
			fmt.Fprintln(os.Stderr, "upload failed", code, err)
			os.Exit(1)
		}
		upload := time.Since(t0)
		var start struct {
			Version int
			JobID   string `json:"job_id"`
		}
		t1 := time.Now()
		c.do("POST", "/projects/"+p.ID+"/analyses", nil, &start)
		var a struct {
			Version int
			Status  string
		}
		for time.Since(t1) < 10*time.Minute {
			var list []struct {
				Version int
				Status  string
			}
			c.do("GET", "/projects/"+p.ID+"/analyses", nil, &list)
			for _, x := range list {
				if x.Version == start.Version {
					a = x
				}
			}
			if a.Status == "done" || a.Status == "failed" {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		fmt.Printf("| %s | %dms | %.1fs (%s) | %d | %s |\n", name, upload.Milliseconds(), time.Since(t1).Seconds(), a.Status, start.Version, start.JobID)
		lastPID = p.ID
	}

	var raw json.RawMessage
	c.do("GET", "/projects/"+lastPID+"/model", nil, &raw)
	var any1 any
	_ = json.Unmarshal(raw, &any1)
	ev := findEvidenceID(any1)

	row := func(name string, ok []time.Duration, codes map[int]int) {
		fmt.Printf("| %s | %d | %.1f ms | %.1f ms | %v |\n", name, len(ok), float64(pct(ok, .5).Microseconds())/1000, float64(pct(ok, .95).Microseconds())/1000, codes)
	}
	fmt.Printf("\n%d requests per endpoint, %d concurrent, project %s\n\n| Endpoint | 2xx | p50 | p95 | Status codes |\n|---|---|---|---|---|\n", *n, *conc, lastPID)
	ok, codes := load(*n, *conc, func() int { code, _ := c.do("GET", "/projects/"+lastPID+"/model", nil, nil); return code })
	row("GET model", ok, codes)
	if ev != "" {
		ok, codes = load(*n, *conc, func() int { code, _ := c.do("GET", "/evidence/"+ev, nil, nil); return code })
		row("GET evidence", ok, codes)
	} else {
		fmt.Println("| GET evidence | no evidence id found in the model JSON | | | |")
	}
	if *askLoad {
		ok, codes = load(*n, *conc, func() int {
			code, _ := c.do("POST", "/projects/"+lastPID+"/agents/backend/ask", map[string]string{"question": "How many entities are there?"}, nil)
			return code
		})
		row("POST ask (enqueue only)", ok, codes)
	}
	if *answers > 0 {
		qs := []string{"How many entities are there?", "Which entities have a relationship to a vendor or supplier?", "List the roles and what each one can do.",
			"What fields does the main entity have?", "Which fields are required?", "Which items were assumed rather than stated?",
			"Which screens exist and which entity does each show?", "Which permissions are missing for any role?", "Summarize the modules in two sentences.", "Which entity is the most connected to others?"}
		fmt.Printf("\n| # | Question | Answer time | Status |\n|---|---|---|---|\n")
		var times []time.Duration
		for i := 0; i < *answers; i++ {
			if i > 0 {
				time.Sleep(*pause)
			}
			q := qs[i%len(qs)]
			var r struct {
				RunID string `json:"run_id"`
			}
			t := time.Now()
			if code, _ := c.do("POST", "/projects/"+lastPID+"/agents/backend/ask", map[string]string{"question": q}, &r); code != 202 {
				fmt.Printf("| %d | %s | | POST %d |\n", i+1, q, code)
				continue
			}
			status := ""
			for time.Since(t) < 3*time.Minute {
				var a struct{ Status string }
				c.do("GET", "/agent-runs/"+r.RunID, nil, &a)
				if status = a.Status; status == "done" || status == "failed" {
					break
				}
				time.Sleep(250 * time.Millisecond)
			}
			d := time.Since(t)
			if status == "done" {
				times = append(times, d)
			}
			fmt.Printf("| %d | %s | %.1f s | %s |\n", i+1, q, d.Seconds(), status)
		}
		fmt.Printf("\nAnswered %d of %d: p50 %.1f s, p95 %.1f s (polled every 250 ms)\n", len(times), *answers, pct(times, .5).Seconds(), pct(times, .95).Seconds())
	}
}

// incremental measures a cold analysis of a, then deletes a, uploads b (a copy with one paragraph changed)
// and measures the re-analysis. The summary carries calls, tokens, cache hits, retries and 429s.
func incremental(c *client, files []string) {
	var p struct{ ID string }
	c.do("POST", "/projects", map[string]string{"name": "perf incremental"}, &p)
	fmt.Println("| Run | File | Wall | LLM calls | Tokens in | Tokens out | Cache hits | Reused batches | Retries | 429s | Batches | Failed |\n|---|---|---|---|---|---|---|---|---|---|---|---|")
	for i, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if i > 0 { // replace the previous document
			var docs []struct{ ID string }
			c.do("GET", "/projects/"+p.ID+"/documents", nil, &docs)
			for _, d := range docs {
				c.do("DELETE", "/documents/"+d.ID, nil, nil)
			}
		}
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", "stress-document.md")
		fw.Write(raw)
		mw.Close()
		mpType = mw.FormDataContentType()
		if code, _ := c.do("POST", "/projects/"+p.ID+"/documents", &buf, nil); code >= 300 {
			fmt.Fprintln(os.Stderr, "upload failed", code)
			os.Exit(1)
		}
		var start struct{ Version int }
		t := time.Now()
		c.do("POST", "/projects/"+p.ID+"/analyses", nil, &start)
		var a struct {
			Version int
			Status  string
			Error   string
			Summary struct {
				Batches int `json:"batches"`
				Failed  int `json:"failed_batches"`
				Tokens  struct {
					In          int64 `json:"input"`
					Out         int64 `json:"output"`
					Calls       int64 `json:"llm_calls"`
					Hits        int64 `json:"cache_hits"`
					Retries     int64 `json:"retries"`
					RateLimited int64 `json:"rate_limited"`
				}
				Reused int `json:"reused_batches"`
			}
		}
		for time.Since(t) < 15*time.Minute {
			var list []struct {
				Version int
				Status  string
				Error   string
				Summary json.RawMessage
			}
			c.do("GET", "/projects/"+p.ID+"/analyses", nil, &list)
			for _, x := range list {
				if x.Version == start.Version {
					a.Status, a.Error = x.Status, x.Error
					_ = json.Unmarshal(x.Summary, &a.Summary)
				}
			}
			if a.Status == "done" || a.Status == "failed" {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		s, tk := a.Summary, a.Summary.Tokens
		fmt.Printf("| %d (%s) | %s | %.1f s | %d | %d | %d | %d | %d | %d | %d | %d | %d |\n", i+1, a.Status, filepath.Base(f), time.Since(t).Seconds(), tk.Calls, tk.In, tk.Out, tk.Hits, s.Reused, tk.Retries, tk.RateLimited, s.Batches, s.Failed)
		if a.Error != "" {
			fmt.Println("error:", a.Error)
		}
	}
}
