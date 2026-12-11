# 02 — LLM layer

## Scope
One interface for all model calls, with structured output, retries, caching, rate limiting, usage budgets and a fake provider. No business logic here.

## Interface (package `internal/llm`)
```go
type Client interface {
    Generate(ctx context.Context, req Request) (Response, error)
}
type Request struct {
    System      string
    Messages    []Message        // role: user | assistant | tool
    Tools       []ToolDef        // optional function declarations
    JSONSchema  json.RawMessage  // optional: ask for JSON conforming to this schema
    MaxTokens   int
    Temperature float32
    CacheKey    string           // optional namespace for caching (e.g. "analyst.map.v1")
}
type Response struct {
    Text      string
    ToolCalls []ToolCall
    Usage     Usage            // input/output tokens
}
```

## Tasks
1. Gemini provider using the REST API with `LLM_API_KEY`, `LLM_MODEL` from env (do not hard-code model names). Support system prompt, JSON-mode/schema where available, and native function calling.
2. `GenerateJSON[T any](ctx, c Client, req Request, schema) (T, error)`: calls the client, validates against the JSON schema, and on failure retries up to 2 times, appending the validation error to the conversation. Returns a typed error after that.
3. Resilience: per-call timeout (default 60s), exponential backoff with jitter on 429/5xx/timeouts (max 4 tries), respect `Retry-After`. Global rate limiter (`LLM_RPM`) and a concurrency semaphore shared by all callers.
4. Cache: table `llm_cache(key, response, created_at)`; key = sha256(provider + model + system + messages + schema + CacheKey). Cache hits skip the network and usage accounting. Add a `bypass` option.
5. Usage and budget: record tokens per project per day in `llm_usage`. Before each call, check `PROJECT_TOKEN_BUDGET`; if exceeded return `ErrBudgetExceeded` (surfaced in the UI as a clear message). The project id is read from `ctx`, never from arguments.
6. Fake provider (`LLM_PROVIDER=fake`): deterministic responses keyed by `CacheKey` + a hash of the prompt, loaded from `testdata/llm/*.json` fixtures; returns an error with a helpful message if a fixture is missing. Also supports scripted failures (to test retries) and scripted tool calls (to test the agent loop).
7. Redact secrets from logs; log only model name, token counts, latency and cache hit/miss.

## Acceptance criteria
- [ ] Unit tests cover: schema-invalid output then retry success; retry exhaustion; 429 backoff honoring `Retry-After`; cache hit/miss; budget exceeded; context cancellation.
- [ ] The rate limiter holds under 50 concurrent callers (test with the fake provider).
- [ ] A smoke command `go run ./cmd/llmcheck "say hi"` works against the real provider and is never run by `make test`.
- [ ] No API key appears in logs or error messages.
