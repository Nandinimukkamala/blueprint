//go:build integration

package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"blueprint/internal/config"
	"blueprint/internal/obs"
	"blueprint/internal/testdb"
)

func TestMetricsEndpointLabelsRoutesNotPaths(t *testing.T) {
	st := testdb.Open(t, os.Getenv("TEST_DATABASE_URL"))
	m := obs.NewMetrics()
	h := NewObserved(config.Config{DatabaseURL: "x", JWTSecret: secret, MaxUploadMB: 1, LoginRPM: 100}, st, slog.New(slog.NewTextHandler(io.Discard, nil)), nil, nil, m)
	srv := httptest.NewServer(h)
	defer srv.Close()
	for _, p := range []string{"/healthz", "/api/projects/11111111-1111-1111-1111-111111111111"} {
		resp, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	resp, err := http.Get(srv.URL + "/metrics")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("metrics %v %v", resp, err)
	}
	b, _ := io.ReadAll(resp.Body)
	body := string(b)
	if !strings.Contains(body, `route="/healthz"`) || !strings.Contains(body, `route="/api/projects/{id}"`) {
		t.Fatalf("route labels missing:\n%s", body)
	}
	if strings.Contains(body, "11111111-1111") {
		t.Fatal("raw ids must not become labels")
	}
}
