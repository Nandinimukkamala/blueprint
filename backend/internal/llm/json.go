package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const maxJSONRetries = 2

// GenerateJSON asks for JSON matching schema and decodes it into T. If the reply is
// not valid JSON, fails the schema, or does not fit T, it retries up to 2 more times,
// showing the model its own reply and the validation error. After that it returns a
// *ValidationError (errors.Is(err, ErrValidation)). Provider errors are returned as is.
func GenerateJSON[T any](ctx context.Context, c Client, req Request, schema json.RawMessage) (T, error) {
	var zero T
	sch, err := compileSchema(schema)
	if err != nil {
		return zero, fmt.Errorf("invalid JSON schema: %w", err)
	}
	decode := func(text string) (T, error) {
		var v T
		inst, err := jsonschema.UnmarshalJSON(strings.NewReader(stripFences(text)))
		if err != nil {
			return v, fmt.Errorf("reply is not valid JSON: %w", err)
		}
		if err := sch.Validate(inst); err != nil {
			return v, fmt.Errorf("reply does not match the schema: %w", err)
		}
		if err := json.Unmarshal([]byte(stripFences(text)), &v); err != nil {
			return v, fmt.Errorf("reply does not fit the target type: %w", err)
		}
		return v, nil
	}
	req.JSONSchema = schema
	req.Accept = func(r Response) error { _, err := decode(r.Text); return err }
	req.Messages = append([]Message(nil), req.Messages...) // never mutate the caller's slice

	var last error
	for attempt := 0; attempt <= maxJSONRetries; attempt++ {
		resp, err := c.Generate(ctx, req)
		if err != nil {
			return zero, err
		}
		v, derr := decode(resp.Text)
		if derr == nil {
			return v, nil
		}
		last = derr
		req.Messages = append(req.Messages,
			Message{Role: RoleAssistant, Content: resp.Text},
			Message{Role: RoleUser, Content: "Your previous reply was rejected: " + truncate(derr.Error(), 1500) +
				"\nReply again with only the corrected JSON, matching the schema exactly."})
	}
	return zero, &ValidationError{Attempts: maxJSONRetries + 1, Last: last}
}

func compileSchema(schema json.RawMessage) (*jsonschema.Schema, error) {
	if len(schema) == 0 {
		return nil, errors.New("schema is empty")
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("schema.json", doc); err != nil {
		return nil, err
	}
	return c.Compile("schema.json")
}

// stripFences removes a surrounding ```json ... ``` block that models sometimes add.
func stripFences(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if i := strings.Index(s, "\n"); i >= 0 {
			s = s[i+1:]
		}
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "```"))
	}
	return s
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// ValidateJSON checks data against a JSON schema and returns a readable error.
// Used for tool arguments and other model-supplied JSON that is not decoded by GenerateJSON.
func ValidateJSON(schema json.RawMessage, data []byte) error {
	sch, err := compileSchema(schema)
	if err != nil {
		return fmt.Errorf("invalid JSON schema: %w", err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("not valid JSON: %w", err)
	}
	if err := sch.Validate(inst); err != nil {
		return err
	}
	return nil
}

// StripFences removes a surrounding ```json block that models sometimes add.
func StripFences(s string) string { return stripFences(s) }
