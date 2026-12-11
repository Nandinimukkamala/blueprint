package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const defaultGeminiBase = "https://generativelanguage.googleapis.com/v1beta"

// Gemini calls the Generative Language REST API. The key is sent in a header
// (never in the URL) so it cannot leak through URLs in errors or logs.
type Gemini struct {
	APIKey  string
	Model   string
	BaseURL string // override in tests; default is the public API
	HTTP    *http.Client
}

func (g *Gemini) Name() string { return "gemini:" + g.Model }

type gPart struct {
	Text             string      `json:"text,omitempty"`
	FunctionCall     *gCall      `json:"functionCall,omitempty"`
	FunctionResponse *gFuncReply `json:"functionResponse,omitempty"`
	ThoughtSignature string      `json:"thoughtSignature,omitempty"` // Gemini 3: must be echoed back on the functionCall part
}
type gCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}
type gFuncReply struct {
	Name     string          `json:"name"`
	Response json.RawMessage `json:"response"`
}
type gContent struct {
	Role  string  `json:"role,omitempty"`
	Parts []gPart `json:"parts"`
}

func (g *Gemini) Call(ctx context.Context, req Request) (Response, error) {
	body, err := json.Marshal(buildGeminiBody(req))
	if err != nil {
		return Response{}, fmt.Errorf("encoding gemini request: %w", err)
	}
	base := g.BaseURL
	if base == "" {
		base = defaultGeminiBase
	}
	endpoint := base + "/models/" + url.PathEscape(g.Model) + ":generateContent"
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Response{}, fmt.Errorf("building gemini request: %w", err)
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("x-goog-api-key", g.APIKey)
	client := g.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	hresp, err := client.Do(hreq)
	if err != nil {
		var ue *url.Error // keep the cause (timeouts) but drop the URL
		if errors.As(err, &ue) {
			err = ue.Err
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return Response{}, err
		}
		return Response{}, &APIError{Status: 0, Msg: "transport error: " + err.Error()}
	}
	defer hresp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(hresp.Body, 8<<20))
	if err != nil {
		return Response{}, &APIError{Status: 0, Msg: "reading response: " + err.Error()}
	}
	if hresp.StatusCode != http.StatusOK {
		return Response{}, &APIError{Status: hresp.StatusCode, RetryAfter: parseRetryAfter(hresp.Header.Get("Retry-After")), Msg: apiMessage(raw)}
	}
	return parseGeminiResponse(raw)
}

func buildGeminiBody(req Request) map[string]any {
	var contents []gContent
	for _, m := range req.Messages {
		switch m.Role {
		case RoleAssistant:
			c := gContent{Role: "model"}
			if m.Content != "" {
				c.Parts = append(c.Parts, gPart{Text: m.Content})
			}
			for _, tc := range m.ToolCalls {
				c.Parts = append(c.Parts, gPart{FunctionCall: &gCall{Name: tc.Name, Args: tc.Args}, ThoughtSignature: tc.Signature})
			}
			contents = append(contents, c)
		case RoleTool:
			part := gPart{FunctionResponse: &gFuncReply{Name: m.ToolName, Response: toolResponse(m.Content)}}
			if n := len(contents); n > 0 && contents[n-1].Role == "user" && contents[n-1].Parts[0].FunctionResponse != nil {
				contents[n-1].Parts = append(contents[n-1].Parts, part) // parallel tool results share one turn
			} else {
				contents = append(contents, gContent{Role: "user", Parts: []gPart{part}})
			}
		default:
			contents = append(contents, gContent{Role: "user", Parts: []gPart{{Text: m.Content}}})
		}
	}
	body := map[string]any{"contents": contents}
	if req.System != "" {
		body["systemInstruction"] = gContent{Parts: []gPart{{Text: req.System}}}
	}
	gen := map[string]any{"temperature": req.Temperature}
	if req.MaxTokens > 0 {
		gen["maxOutputTokens"] = req.MaxTokens
	}
	if len(req.JSONSchema) > 0 && len(req.Tools) == 0 { // JSON mode and function calling are not combined
		gen["responseMimeType"] = "application/json"
		gen["responseJsonSchema"] = req.JSONSchema
	}
	body["generationConfig"] = gen
	if len(req.Tools) > 0 {
		decls := make([]map[string]any, len(req.Tools))
		for i, t := range req.Tools {
			decls[i] = map[string]any{"name": t.Name, "description": t.Description}
			if len(t.Parameters) > 0 {
				decls[i]["parametersJsonSchema"] = t.Parameters
			}
		}
		body["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}
	return body
}

// toolResponse wraps tool output in a JSON object, as the API requires.
func toolResponse(content string) json.RawMessage {
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(content), &obj) == nil && obj != nil {
		return json.RawMessage(content)
	}
	b, _ := json.Marshal(map[string]string{"result": content})
	return b
}

func parseGeminiResponse(raw []byte) (Response, error) {
	var r struct {
		Candidates []struct {
			Content      gContent `json:"content"`
			FinishReason string   `json:"finishReason"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		Usage struct {
			Prompt     int64 `json:"promptTokenCount"`
			Candidates int64 `json:"candidatesTokenCount"`
			Thoughts   int64 `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return Response{}, fmt.Errorf("decoding gemini response: %w", err)
	}
	if r.PromptFeedback.BlockReason != "" {
		return Response{}, fmt.Errorf("prompt blocked by provider: %s", r.PromptFeedback.BlockReason)
	}
	if len(r.Candidates) == 0 {
		return Response{}, errors.New("gemini returned no candidates")
	}
	c := r.Candidates[0]
	out := Response{Usage: Usage{InputTokens: r.Usage.Prompt, OutputTokens: r.Usage.Candidates + r.Usage.Thoughts}}
	var text strings.Builder
	for i, p := range c.Content.Parts {
		text.WriteString(p.Text)
		if p.FunctionCall != nil {
			out.ToolCalls = append(out.ToolCalls, ToolCall{ID: "call_" + strconv.Itoa(i), Name: p.FunctionCall.Name, Args: p.FunctionCall.Args, Signature: p.ThoughtSignature})
		}
	}
	out.Text = text.String()
	if out.Text == "" && len(out.ToolCalls) == 0 {
		return Response{}, fmt.Errorf("gemini returned no content (finish reason %q)", c.FinishReason)
	}
	return out, nil
}

// apiMessage extracts the provider's error text, truncated; never the request.
func apiMessage(raw []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	msg := strings.TrimSpace(string(raw))
	if json.Unmarshal(raw, &e) == nil && e.Error.Message != "" {
		msg = e.Error.Message
	}
	return truncate(msg, 300)
}

func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		return min(time.Duration(n)*time.Second, 2*time.Minute)
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(0, min(time.Until(t), 2*time.Minute))
	}
	return 0
}
