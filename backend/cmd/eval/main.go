// Command eval analyzes each sample document with the REAL model through a running stack
// (make up with LLM_PROVIDER=gemini) and writes eval/results.md. It never runs under make test.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"blueprint/internal/eval"
	"blueprint/internal/gen"
)

type client struct {
	base, token string
	http        *http.Client
}

func (c *client) do(method, path string, body any, out any) error {
	var rd io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case *multipartBody:
		rd, ct = b.buf, b.contentType
	default:
		j, _ := json.Marshal(b)
		rd, ct = bytes.NewReader(j), "application/json"
	}
	req, _ := http.NewRequest(method, c.base+"/api"+path, rd)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

type multipartBody struct {
	buf         *bytes.Buffer
	contentType string
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *client) upload(pid, name string, data []byte) error {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(data)
	mw.Close()
	return c.do("POST", "/projects/"+pid+"/documents", &multipartBody{&buf, mw.FormDataContentType()}, nil)
}

type analysis struct {
	Version int
	Status  string
	Error   string
	Summary struct {
		Tokens   struct{ Input, Output int64 }
		Warnings []string
	}
}

func run(c *client, expPath string, timeout time.Duration, reuseCache bool) (eval.Result, error) {
	raw, err := os.ReadFile(expPath)
	if err != nil {
		return eval.Result{}, err
	}
	var exp eval.Expected
	if err := json.Unmarshal(raw, &exp); err != nil {
		return eval.Result{}, fmt.Errorf("%s: %w", expPath, err)
	}
	doc, err := os.ReadFile(filepath.Join(filepath.Dir(expPath), exp.Document))
	if err != nil {
		return eval.Result{}, err
	}
	var p struct{ ID string }
	if err := c.do("POST", "/projects", map[string]string{"name": "eval " + exp.Document}, &p); err != nil {
		return eval.Result{}, err
	}
	if err := c.upload(p.ID, exp.Document, doc); err != nil {
		return eval.Result{}, err
	}
	var start struct{ Version int }
	if err := c.do("POST", "/projects/"+p.ID+"/analyses", nil, &start); err != nil {
		return eval.Result{}, err
	}
	deadline := time.Now().Add(timeout)
	var a analysis
	for {
		var page struct {
			Items []analysis `json:"items"`
		}
		if err := c.do("GET", "/projects/"+p.ID+"/analyses", nil, &page); err != nil {
			return eval.Result{}, err
		}
		for _, x := range page.Items {
			if x.Version == start.Version {
				a = x
			}
		}
		if a.Status == "done" {
			break
		}
		if a.Status == "failed" {
			return eval.Result{}, fmt.Errorf("analysis failed: %s (is LLM_PROVIDER=gemini with a key and model in .env?)", a.Error)
		}
		if time.Now().After(deadline) {
			return eval.Result{}, errors.New("timed out waiting for the analysis")
		}
		time.Sleep(2 * time.Second)
	}
	var rawModel json.RawMessage
	if err := c.do("GET", "/projects/"+p.ID+"/model?version="+fmt.Sprint(start.Version), nil, &rawModel); err != nil {
		return eval.Result{}, err
	}
	m, err := gen.Decode(rawModel)
	if err != nil {
		return eval.Result{}, err
	}
	r := eval.Score(exp, m)
	r.Sample = strings.TrimSuffix(exp.Document, filepath.Ext(exp.Document))
	r.TokensIn, r.TokensOut = a.Summary.Tokens.Input, a.Summary.Tokens.Output
	if !reuseCache && r.TokensIn+r.TokensOut == 0 {
		return eval.Result{}, errors.New("the analysis reports 0 tokens, so no real model call was made (a cache replay or the fake provider); the numbers would not be a measurement")
	}
	for _, w := range a.Summary.Warnings {
		if strings.Contains(w, "quote not verifiable") || strings.Contains(w, "could not be verified") {
			r.QuoteFails++
		}
	}
	return r, nil
}

func main() {
	api := flag.String("api", "http://127.0.0.1:18080", "base URL of the running API")
	dir := flag.String("samples", "../sample", "folder with *.expected.json files and their documents")
	out := flag.String("out", "../eval/results.md", "results file")
	model := flag.String("model", os.Getenv("LLM_MODEL"), "model name to record in the results")
	baseline := flag.String("baseline", "../eval/baseline.json", "baseline totals; the run fails if a category mean F1 drops below it by more than max(5 points, the min-max range seen over the runs)")
	writeBase := flag.Bool("update-baseline", false, "write this run's totals to the baseline file instead of checking")
	timeout := flag.Duration("timeout", 10*time.Minute, "per-sample wait for the analysis")
	runs := flag.Int("runs", 3, "times each sample is analyzed; results show the mean and the min-max range")
	reuseCache := flag.Bool("reuse-cache", false, "let the analysis replay cached model answers (default: empty the llm_cache table before every run so each run is a fresh measurement)")
	dbURL := flag.String("db", os.Getenv("DATABASE_URL"), "Postgres URL of the stack under test, used to empty llm_cache (make eval passes the host URL)")
	flag.Parse()

	files, _ := filepath.Glob(filepath.Join(*dir, "*.expected.json"))
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "no *.expected.json files in", *dir)
		os.Exit(1)
	}
	if os.Getenv("LLM_PROVIDER") == "fake" {
		fmt.Fprintln(os.Stderr, "LLM_PROVIDER=fake: eval needs the real model. Set LLM_PROVIDER, LLM_API_KEY and LLM_MODEL in .env and run make up.")
		os.Exit(1)
	}
	c := &client{base: strings.TrimRight(*api, "/"), http: &http.Client{Timeout: 60 * time.Second}}
	if err := checkAPI(c); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var db *pgx.Conn
	if !*reuseCache {
		if *dbURL == "" {
			fmt.Fprintln(os.Stderr, "-db (or DATABASE_URL) is needed to empty llm_cache; pass -reuse-cache to replay cached answers instead")
			os.Exit(1)
		}
		var err error
		if db, err = pgx.Connect(context.Background(), *dbURL); err != nil {
			fmt.Fprintln(os.Stderr, "connecting to the database:", err)
			os.Exit(1)
		}
		defer db.Close(context.Background())
	}
	// a throwaway user keeps eval projects out of anyone's real account
	creds := map[string]string{"email": "eval-" + randHex(4) + "@example.test", "password": randHex(12)}
	var auth struct{ Token string }
	if err := c.do("POST", "/auth/register", creds, &auth); err != nil {
		fmt.Fprintln(os.Stderr, "register:", err)
		os.Exit(1)
	}
	c.token = auth.Token

	var all [][]eval.Result
	for i := 1; i <= *runs; i++ {
		var results []eval.Result
		for _, f := range files {
			if db != nil { // fresh model call for every sample of every run
				if _, err := db.Exec(context.Background(), "delete from llm_cache"); err != nil {
					fmt.Fprintln(os.Stderr, "emptying llm_cache:", err)
					os.Exit(1)
				}
			}
			fmt.Printf("run %d/%d: analyzing %s\n", i, *runs, filepath.Base(f))
			r, err := run(c, f, *timeout, *reuseCache)
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", filepath.Base(f), err)
				os.Exit(1)
			}
			fmt.Printf("  entities F1 %.2f, field recall %s, tokens %d/%d\n", r.EntityF1, r.Fields, r.TokensIn, r.TokensOut)
			results = append(results, r)
		}
		all = append(all, results)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, []byte(eval.Markdown(all, *model, time.Now())), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("wrote", *out)

	now := eval.F1s(all)
	if *writeBase {
		j, _ := json.MarshalIndent(map[string]any{"model": *model, "date": time.Now().UTC().Format("2006-01-02"), "f1": now}, "", "  ")
		if err := os.WriteFile(*baseline, append(j, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("wrote baseline", *baseline)
		return
	}
	raw, err := os.ReadFile(*baseline)
	if err != nil {
		fmt.Println("no baseline at", *baseline, "(run make eval-baseline to create one): regression check skipped")
		return
	}
	var base struct{ F1 map[string]float64 }
	if err := json.Unmarshal(raw, &base); err != nil {
		fmt.Fprintln(os.Stderr, *baseline+":", err)
		os.Exit(1)
	}
	if bad := eval.Regressions(base.F1, all, 0.05); len(bad) > 0 {
		fmt.Fprintln(os.Stderr, "REGRESSION against", *baseline+":\n  "+strings.Join(bad, "\n  "))
		os.Exit(1)
	}
	fmt.Println("no regression against", *baseline)
}

// checkAPI refuses to run against anything but this project's API (another app may own the port).
func checkAPI(c *client) error {
	resp, err := c.http.Get(c.base + "/api/openapi.yaml")
	if err != nil {
		return fmt.Errorf("cannot reach %s: %w (is the stack up, and is -api / API_PORT right?)", c.base, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != 200 || !strings.Contains(string(data), "title: Blueprint API") {
		return fmt.Errorf("%s is not the Blueprint API (GET /api/openapi.yaml gave %d); another app may be on that port: refusing to run", c.base, resp.StatusCode)
	}
	return nil
}
