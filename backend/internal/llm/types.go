// Package llm is the single entry point for model calls: structured output,
// retries, caching, rate limiting, usage budgets and a fake provider.
// It contains no business logic.
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type Client interface {
	Generate(ctx context.Context, req Request) (Response, error)
}

const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

type Message struct {
	Role      string     `json:"role"` // user | assistant | tool
	Content   string     `json:"content,omitempty"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"` // assistant messages that requested tools
	ToolName  string     `json:"tool_name,omitempty"`  // tool messages: which tool produced Content
}

type ToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters,omitempty"` // JSON schema of the arguments
}

type ToolCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
	// Signature is a provider-opaque token (Gemini thoughtSignature) that must be sent back unchanged.
	Signature string `json:"signature,omitempty"`
}

type Request struct {
	System      string
	Messages    []Message
	Tools       []ToolDef
	JSONSchema  json.RawMessage // ask for JSON conforming to this schema
	MaxTokens   int
	Temperature float32
	CacheKey    string // namespace for caching, e.g. "analyst.map.v1"; empty = never cached
	BypassCache bool   // skip reading the cache (the fresh response is still stored)

	// Accept, if set, is called on every response before it is cached or served from
	// cache; a non-nil error means "not usable" (cache hit ignored, result not stored).
	// It is excluded from the cache key.
	Accept func(Response) error `json:"-"`
}

type Usage struct {
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
}

type Response struct {
	Text      string     `json:"text"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	Usage     Usage      `json:"usage"`
	Cached    bool       `json:"-"` // served from the cache (no network, no usage recorded)
}

// Provider performs exactly one model call (no retries, no caching).
type Provider interface {
	Name() string // identity for cache keys, e.g. "gemini:<model>"
	Call(ctx context.Context, req Request) (Response, error)
}

// Store persists the cache and usage counters. *store.Store implements it.
type Store interface {
	LLMCacheGet(ctx context.Context, key string) ([]byte, bool, error)
	LLMCachePut(ctx context.Context, key string, response []byte) error
	LLMAddUsage(ctx context.Context, projectID string, in, out int64) error
	LLMTokensToday(ctx context.Context, projectID string) (int64, error)
}

var (
	ErrBudgetExceeded = errors.New("project token budget exceeded for today")
	ErrValidation     = errors.New("model output failed validation")
)

// APIError is a failed provider call; Status 0 means a transport error.
type APIError struct {
	Status     int
	RetryAfter time.Duration
	Msg        string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("llm provider error (status %d): %s", e.Status, e.Msg)
}

// ValidationError is returned by GenerateJSON when retries are exhausted.
type ValidationError struct {
	Attempts int
	Last     error
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("model output invalid after %d attempts: %v", e.Attempts, e.Last)
}
func (e *ValidationError) Is(target error) bool { return target == ErrValidation }
func (e *ValidationError) Unwrap() error        { return e.Last }
