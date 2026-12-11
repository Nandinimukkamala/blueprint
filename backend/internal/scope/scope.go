// Package scope carries the active project id in a context.
// It is set by trusted code (HTTP middleware, job runner), never from LLM output or tool arguments.
package scope

import "context"

type key struct{}

func WithProjectID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, key{}, id)
}

// ProjectID returns the active project id ("" if none).
func ProjectID(ctx context.Context) string {
	id, _ := ctx.Value(key{}).(string)
	return id
}
