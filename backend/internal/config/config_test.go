package config

import "testing"

func TestLoad(t *testing.T) {
	long := "0123456789012345678901234567890123"
	tests := []struct {
		name    string
		env     map[string]string
		wantErr bool
	}{
		{"ok", map[string]string{"DATABASE_URL": "postgres://x", "JWT_SECRET": long}, false},
		{"missing db", map[string]string{"JWT_SECRET": long}, true},
		{"short secret", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": "short"}, true},
		{"gemini needs key", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "LLM_PROVIDER": "gemini"}, true},
		{"gemini ok", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "LLM_PROVIDER": "gemini", "LLM_API_KEY": "k", "LLM_MODEL": "m"}, false},
		{"bad provider", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "LLM_PROVIDER": "nope"}, true},
		{"bad budget", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "PROJECT_TOKEN_BUDGET": "-1"}, true},
		{"bad fraction", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "ANALYST_MAX_FAILED_FRACTION": "1.5"}, true},
		{"bad merge threshold", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "ANALYST_MERGE_THRESHOLD": "high"}, true},
		{"bad analyst concurrency", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "ANALYST_CONCURRENCY": "0"}, true},
		{"bad agent iterations", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "AGENT_MAX_ITERATIONS": "0"}, true},
		{"bad agent token cap", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "AGENT_TOKEN_CAP": "lots"}, true},
		{"bad tool timeout", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "AGENT_TOOL_TIMEOUT_SEC": "-3"}, true},
		{"agent ok", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "AGENT_MAX_ITERATIONS": "3", "AGENT_TOKEN_CAP": "0"}, false},
		{"user rpm zero means unlimited", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "USER_RPM": "0"}, false},
		{"user rpm negative", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "USER_RPM": "-1"}, true},
		{"trailing spaces are tolerated", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "LOGIN_RPM": "10   ", "USER_RPM": "30  "}, false},
		{"bad int", map[string]string{"DATABASE_URL": "x", "JWT_SECRET": long, "WORKER_COUNT": "zero"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range []string{"DATABASE_URL", "JWT_SECRET", "WORKER_COUNT", "LLM_PROVIDER", "LLM_API_KEY", "LLM_MODEL", "PROJECT_TOKEN_BUDGET", "ANALYST_MAX_FAILED_FRACTION", "ANALYST_MERGE_THRESHOLD", "ANALYST_CONCURRENCY", "AGENT_MAX_ITERATIONS", "AGENT_TOKEN_CAP", "AGENT_TOOL_TIMEOUT_SEC", "LOGIN_RPM", "USER_RPM"} {
				t.Setenv(k, tt.env[k])
			}
			_, err := Load()
			if (err != nil) != tt.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tt.wantErr)
			}
		})
	}
}
