package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const geminiKey = "test-key-123"

func geminiServer(t *testing.T, h func(w http.ResponseWriter, r *http.Request, body map[string]any)) *Gemini {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != geminiKey {
			t.Errorf("api key header missing")
		}
		if strings.Contains(r.URL.String(), geminiKey) {
			t.Errorf("api key leaked into URL: %s", r.URL)
		}
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(b, &body)
		h(w, r, body)
	}))
	t.Cleanup(srv.Close)
	return &Gemini{APIKey: geminiKey, Model: "test-model", BaseURL: srv.URL}
}

func TestGeminiRequestAndResponse(t *testing.T) {
	g := geminiServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		if r.URL.Path != "/models/test-model:generateContent" {
			t.Errorf("path %s", r.URL.Path)
		}
		sys := body["systemInstruction"].(map[string]any)["parts"].([]any)[0].(map[string]any)["text"]
		contents := body["contents"].([]any)
		gen := body["generationConfig"].(map[string]any)
		if sys != "be brief" || len(contents) != 2 || contents[1].(map[string]any)["role"] != "model" ||
			gen["responseMimeType"] != "application/json" || gen["responseJsonSchema"] == nil || gen["maxOutputTokens"] != float64(50) {
			t.Errorf("unexpected body: %v", body)
		}
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"{\"a\":"},{"text":"1}"}]},"finishReason":"STOP"}],
			"usageMetadata":{"promptTokenCount":11,"candidatesTokenCount":4,"thoughtsTokenCount":2}}`)
	})
	resp, err := g.Call(context.Background(), Request{
		System: "be brief", MaxTokens: 50, JSONSchema: json.RawMessage(`{"type":"object"}`),
		Messages: []Message{{Role: RoleUser, Content: "hi"}, {Role: RoleAssistant, Content: "hello"}},
	})
	if err != nil || resp.Text != `{"a":1}` || resp.Usage != (Usage{11, 6}) {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
}

func TestGeminiToolCalling(t *testing.T) {
	g := geminiServer(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		decls := body["tools"].([]any)[0].(map[string]any)["functionDeclarations"].([]any)
		if len(decls) != 1 || decls[0].(map[string]any)["name"] != "count" {
			t.Errorf("tools: %v", body["tools"])
		}
		if _, has := body["generationConfig"].(map[string]any)["responseMimeType"]; has {
			t.Error("JSON mode must not be combined with tools")
		}
		contents := body["contents"].([]any)
		if len(contents) != 3 { // user, model(functionCall), user(two merged functionResponses)
			t.Fatalf("contents: %v", contents)
		}
		if p0 := contents[1].(map[string]any)["parts"].([]any)[0].(map[string]any); p0["thoughtSignature"] != "sig-1" {
			t.Errorf("thoughtSignature not echoed on functionCall part: %v", p0)
		}
		if parts := contents[2].(map[string]any)["parts"].([]any); len(parts) != 2 {
			t.Errorf("parallel tool results should share one turn: %v", parts)
		}
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"functionCall":{"name":"count","args":{"what":"entities"}},"thoughtSignature":"sig-2"}]}}]}`)
	})
	resp, err := g.Call(context.Background(), Request{
		JSONSchema: json.RawMessage(`{"type":"object"}`),
		Tools:      []ToolDef{{Name: "count", Description: "counts", Parameters: json.RawMessage(`{"type":"object"}`)}},
		Messages: []Message{
			{Role: RoleUser, Content: "how many?"},
			{Role: RoleAssistant, ToolCalls: []ToolCall{{Name: "count", Args: json.RawMessage(`{}`), Signature: "sig-1"}, {Name: "count", Args: json.RawMessage(`{}`)}}},
			{Role: RoleTool, ToolName: "count", Content: `{"n":7}`},
			{Role: RoleTool, ToolName: "count", Content: `plain text`},
		},
	})
	if err != nil || len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "count" || !strings.Contains(string(resp.ToolCalls[0].Args), "entities") || resp.ToolCalls[0].Signature != "sig-2" {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
}

func TestGeminiErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		header string
		body   string
		want   time.Duration
	}{
		{"429 seconds", 429, "7", `{"error":{"message":"quota"}}`, 7 * time.Second},
		{"503 no header", 503, "", `upstream down`, 0},
		{"400", 400, "", `{"error":{"message":"bad schema"}}`, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := geminiServer(t, func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
				if tt.header != "" {
					w.Header().Set("Retry-After", tt.header)
				}
				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			})
			_, err := g.Call(context.Background(), user("x"))
			var ae *APIError
			if !errors.As(err, &ae) || ae.Status != tt.status || ae.RetryAfter != tt.want || strings.Contains(err.Error(), geminiKey) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestGeminiBlockedAndEmpty(t *testing.T) {
	for name, body := range map[string]string{
		"blocked": `{"promptFeedback":{"blockReason":"SAFETY"}}`,
		"empty":   `{"candidates":[{"content":{"parts":[]},"finishReason":"MAX_TOKENS"}]}`,
		"none":    `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			g := geminiServer(t, func(w http.ResponseWriter, r *http.Request, _ map[string]any) { io.WriteString(w, body) })
			_, err := g.Call(context.Background(), user("x"))
			var ae *APIError
			if err == nil || errors.As(err, &ae) {
				t.Fatalf("want a non-retryable plain error, got %v", err)
			}
		})
	}
}

func TestGeminiTransportErrorIsRetryableAndHasNoRequestURL(t *testing.T) {
	g := &Gemini{APIKey: geminiKey, Model: "m", BaseURL: "http://127.0.0.1:1"} // nothing listens
	_, err := g.Call(context.Background(), user("x"))
	if err == nil || strings.Contains(err.Error(), "generateContent") || strings.Contains(err.Error(), geminiKey) || !retryable(err) {
		t.Fatalf("err=%v retryable=%v", err, retryable(err))
	}
}

func TestParseRetryAfter(t *testing.T) {
	if parseRetryAfter("3") != 3*time.Second || parseRetryAfter("") != 0 || parseRetryAfter("junk") != 0 || parseRetryAfter("99999") != 2*time.Minute {
		t.Fatal("parseRetryAfter")
	}
	future := time.Now().Add(30 * time.Second).UTC().Format(http.TimeFormat)
	if d := parseRetryAfter(future); d < 25*time.Second || d > 31*time.Second {
		t.Fatalf("http-date: %v", d)
	}
}
