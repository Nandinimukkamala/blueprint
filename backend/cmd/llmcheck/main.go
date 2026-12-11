// Command llmcheck sends one prompt to the real provider. Run it by hand; make test never does.
//
//	go run ./cmd/llmcheck "say hi"
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"blueprint/internal/config"
	"blueprint/internal/llm"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, `usage: llmcheck "prompt"`)
		os.Exit(2)
	}
	cfg, err := config.LoadLLM()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		os.Exit(1)
	}
	if cfg.Provider != "gemini" {
		fmt.Fprintln(os.Stderr, "llmcheck talks to the real provider: set LLM_PROVIDER=gemini, LLM_API_KEY and LLM_MODEL")
		os.Exit(1)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	c, err := llm.New(cfg, nil, log)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	resp, err := c.Generate(ctx, llm.Request{
		Messages:  []llm.Message{{Role: llm.RoleUser, Content: strings.Join(os.Args[1:], " ")}},
		MaxTokens: 256,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err) // errors are redacted by the service
		os.Exit(1)
	}
	fmt.Println(resp.Text)
	fmt.Fprintf(os.Stderr, "tokens in=%d out=%d\n", resp.Usage.InputTokens, resp.Usage.OutputTokens)
}
