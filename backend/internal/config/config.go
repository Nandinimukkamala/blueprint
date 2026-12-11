// Package config loads and validates settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL       string
	JWTSecret         string
	HTTPAddr          string
	WorkerCount       int
	MaxAttempts       int
	MaxActiveAnalyses int    // queued+running analyses across all projects
	LoginRPM          int    // login and register attempts per minute per IP
	UserRPM           int    // upload, analysis and agent requests per minute per user (0 = unlimited)
	WebOrigin         string // browser origin allowed by CORS; empty = same-origin only
	SkillsOff         bool   // SKILLS=off turns agent skills off (used by the eval ablation)
	TokenTTL          time.Duration
	MaxUploadMB       int64
	PollInterval      time.Duration
	LLM               LLM
	Analyst           Analyst
	Agent             Agent
}

// Agent holds agent-runtime settings (spec 04).
type Agent struct {
	MaxIterations int           // model calls per question
	TokenCap      int64         // tokens per question (0 = none)
	ToolTimeout   time.Duration // per tool call
	Concurrency   int           // artifacts generated in parallel by run-all
}

// LoadAgent reads and validates the agent-runtime settings.
func LoadAgent() (Agent, error) {
	a := Agent{ToolTimeout: 10 * time.Second}
	var errs []error
	var err error
	if a.MaxIterations, err = getint("AGENT_MAX_ITERATIONS", 8); err != nil {
		errs = append(errs, err)
	}
	if a.Concurrency, err = getint("AGENT_CONCURRENCY", 4); err != nil {
		errs = append(errs, err)
	}
	if s := os.Getenv("AGENT_TOKEN_CAP"); s == "" {
		a.TokenCap = 60000
	} else if n, perr := strconv.ParseInt(s, 10, 64); perr != nil || n < 0 {
		errs = append(errs, fmt.Errorf("AGENT_TOKEN_CAP must be a non-negative integer, got %q", s))
	} else {
		a.TokenCap = n
	}
	if s := os.Getenv("AGENT_TOOL_TIMEOUT_SEC"); s != "" {
		n, perr := strconv.Atoi(s)
		if perr != nil || n < 1 {
			errs = append(errs, fmt.Errorf("AGENT_TOOL_TIMEOUT_SEC must be a positive integer, got %q", s))
		} else {
			a.ToolTimeout = time.Duration(n) * time.Second
		}
	}
	return a, errors.Join(errs...)
}

// Analyst holds analysis-pipeline settings (spec 03).
type Analyst struct {
	Concurrency       int     // parallel map calls
	BatchTokens       int     // max estimated tokens of document text per batch
	MaxFailedFraction float64 // run fails when more than this share of batches fail
	MergeThreshold    float64 // trigram similarity above which the LLM is asked whether two entities are the same
}

// LoadAnalyst reads and validates the analysis-pipeline settings.
func LoadAnalyst() (Analyst, error) {
	var a Analyst
	var errs []error
	var err error
	if a.Concurrency, err = getint("ANALYST_CONCURRENCY", 4); err != nil {
		errs = append(errs, err)
	}
	if os.Getenv("ANALYST_CONCURRENCY_MAX") != "" { // the cap on batches in flight; the LLM layer lowers the real number on 429s
		if a.Concurrency, err = getint("ANALYST_CONCURRENCY_MAX", 4); err != nil {
			errs = append(errs, err)
		}
	}
	chars, err := getint("ANALYST_BATCH_CHARS", 24000) // older setting, ~4 characters per token; ANALYST_BATCH_TOKENS wins
	if err != nil {
		errs = append(errs, err)
	}
	if a.BatchTokens, err = getint("ANALYST_BATCH_TOKENS", chars/4); err != nil {
		errs = append(errs, err)
	}
	if a.MaxFailedFraction, err = getfrac("ANALYST_MAX_FAILED_FRACTION", 0.25); err != nil {
		errs = append(errs, err)
	}
	if a.MergeThreshold, err = getfrac("ANALYST_MERGE_THRESHOLD", 0.8); err != nil {
		errs = append(errs, err)
	}
	return a, errors.Join(errs...)
}

func getfrac(k string, def float64) (float64, error) {
	s := os.Getenv(k)
	if s == "" {
		return def, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 || f > 1 {
		return def, fmt.Errorf("%s must be a number between 0 and 1, got %q", k, s)
	}
	return f, nil
}

// LLM holds model-provider settings (spec 02).
type LLM struct {
	Provider    string // gemini | fake
	APIKey      string
	Model       string
	RPM         int   // requests per minute across all callers
	Concurrency int   // simultaneous in-flight calls
	TokenBudget int64 // per project per day; 0 = unlimited
	FixturesDir string
	Timeout     time.Duration
}

// LoadLLM reads and validates only the LLM settings (used by cmd/llmcheck too).
func LoadLLM() (LLM, error) {
	l := LLM{
		Provider:    getenv("LLM_PROVIDER", "fake"),
		APIKey:      os.Getenv("LLM_API_KEY"),
		Model:       os.Getenv("LLM_MODEL"),
		FixturesDir: getenv("LLM_FIXTURES_DIR", "testdata/llm"),
		Timeout:     60 * time.Second,
	}
	var errs []error
	switch l.Provider {
	case "fake":
	case "gemini":
		if l.APIKey == "" || l.Model == "" {
			errs = append(errs, errors.New("LLM_API_KEY and LLM_MODEL are required when LLM_PROVIDER=gemini"))
		}
	default:
		errs = append(errs, fmt.Errorf("LLM_PROVIDER must be gemini or fake, got %q", l.Provider))
	}
	var err error
	if l.RPM, err = getint("LLM_RPM", 60); err != nil {
		errs = append(errs, err)
	}
	if l.Concurrency, err = getint("LLM_CONCURRENCY", 8); err != nil {
		errs = append(errs, err)
	}
	if s := os.Getenv("PROJECT_TOKEN_BUDGET"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			errs = append(errs, fmt.Errorf("PROJECT_TOKEN_BUDGET must be a non-negative integer, got %q", s))
		}
		l.TokenBudget = n
	}
	return l, errors.Join(errs...)
}

// Load reads the environment and fails fast on missing or invalid values.
func Load() (Config, error) {
	c := Config{
		DatabaseURL:  os.Getenv("DATABASE_URL"),
		JWTSecret:    os.Getenv("JWT_SECRET"),
		HTTPAddr:     getenv("HTTP_ADDR", ":8080"),
		WebOrigin:    os.Getenv("WEB_ORIGIN"),
		SkillsOff:    strings.EqualFold(strings.TrimSpace(os.Getenv("SKILLS")), "off"),
		TokenTTL:     24 * time.Hour,
		MaxUploadMB:  10,
		PollInterval: time.Second,
	}
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if len(c.JWTSecret) < 32 {
		errs = append(errs, errors.New("JWT_SECRET is required and must be at least 32 characters"))
	}
	for _, p := range []struct {
		key string
		def int
		dst *int
	}{{"WORKER_COUNT", 2, &c.WorkerCount}, {"JOB_MAX_ATTEMPTS", 3, &c.MaxAttempts}, {"MAX_ACTIVE_ANALYSES", 20, &c.MaxActiveAnalyses}, {"LOGIN_RPM", 10, &c.LoginRPM}} {
		v, err := getint(p.key, p.def)
		if err != nil {
			errs = append(errs, err)
		}
		*p.dst = v
	}
	c.UserRPM = 30 // 0 means unlimited, so it cannot share the positive-only loop above
	if v := strings.TrimSpace(os.Getenv("USER_RPM")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			errs = append(errs, fmt.Errorf("USER_RPM must be a non-negative integer, got %q", v))
		}
		c.UserRPM = n
	}
	var lerr error
	c.LLM, lerr = LoadLLM()
	errs = append(errs, lerr)
	c.Analyst, lerr = LoadAnalyst()
	errs = append(errs, lerr)
	c.Agent, lerr = LoadAgent()
	errs = append(errs, lerr)
	return c, errors.Join(errs...)
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func getint(k string, def int) (int, error) {
	s := strings.TrimSpace(os.Getenv(k))
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return def, fmt.Errorf("%s must be a positive integer, got %q", k, s)
	}
	return n, nil
}
