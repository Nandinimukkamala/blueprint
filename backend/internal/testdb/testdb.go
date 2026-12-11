// Package testdb gives integration tests a freshly migrated throwaway database.
package testdb

import (
	"context"
	"database/sql"
	neturl "net/url"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"

	_ "github.com/jackc/pgx/v5/stdlib"

	"blueprint/internal/store"
	"blueprint/migrations"
)

// Open resets the schema of the database in TEST_DATABASE_URL and migrates it.
// It skips the test when the variable is unset, and refuses databases not named *_test.
func Open(t testing.TB, url string) *store.Store {
	t.Helper()
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	if u, err := neturl.Parse(url); err != nil || !strings.HasSuffix(u.Path, "_test") {
		t.Fatal("TEST_DATABASE_URL must point at a database whose name ends in _test")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`drop schema public cascade; create schema public`); err != nil {
		t.Fatalf("resetting schema: %v", err)
	}
	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpContext(context.Background(), db, "."); err != nil {
		t.Fatalf("migrating: %v", err)
	}
	st, err := store.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}
