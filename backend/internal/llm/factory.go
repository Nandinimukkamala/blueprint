package llm

import (
	"fmt"
	"log/slog"
	"net/http"

	"blueprint/internal/config"
)

// New builds the shared client from configuration. st may be nil (no cache, usage or budget).
func New(c config.LLM, st Store, log *slog.Logger) (Client, error) {
	var p Provider
	switch c.Provider {
	case "gemini":
		p = &Gemini{APIKey: c.APIKey, Model: c.Model, HTTP: &http.Client{}}
	case "fake":
		p = &Fake{Dir: c.FixturesDir}
	default:
		return nil, fmt.Errorf("unknown LLM provider %q", c.Provider)
	}
	return NewService(Options{
		Provider: p, Store: st, Log: log, RPM: c.RPM, Concurrency: c.Concurrency,
		Timeout: c.Timeout, Budget: c.TokenBudget, Secrets: []string{c.APIKey},
	}), nil
}
