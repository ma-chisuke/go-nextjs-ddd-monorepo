// Package postgrestest connects the integration tests to the local database
// (`make db-up`). The tests carry the build tag `integration` and run in
// `make check-all`.
package postgrestest

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
)

// Open returns a pool that is connected as the runtime role of the bounded
// context, the role that the service of the context uses. The pool is closed
// when the test ends.
func Open(t *testing.T, boundedContext string) *pgxpool.Pool {
	t.Helper()
	role := boundedContext + "_runtime"
	pool, err := postgres.Open(t.Context(), URL(role))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	// A fresh context: the context of the test is canceled before Cleanup runs.
	if err := pool.Ping(context.Background()); err != nil {
		t.Fatalf("postgrestest: cannot reach the local database as %s; run `make db-up` first: %v", role, err)
	}
	return pool
}

// URL returns the URL of the local database for the role. Locally the
// password of a role is its name (db/local.sql).
func URL(role string) string {
	return url(role, role)
}

// Scratch returns a pool that is connected as the superuser of the local
// database, with a schema of its own as its search path. The test creates
// its tables there, and the schema is dropped when the test ends. A test of
// the platform uses it, because the platform belongs to no context and has no
// schema or role of its own (TPL-0009).
func Scratch(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := postgres.Open(t.Context(), ScratchURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// ScratchURL makes a scratch schema as Scratch does, and returns the URL of
// the superuser with that schema as its search path, for a test that opens
// its pools itself.
func ScratchURL(t *testing.T) string {
	t.Helper()
	superuser := url(env("POSTGRES_USER", "postgres"), env("POSTGRES_PASSWORD", "postgres"))
	admin, err := postgres.Open(t.Context(), superuser)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "scratch_" + strings.ToLower(rand.Text())
	if _, err := admin.Exec(t.Context(), "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatalf("postgrestest: cannot create a scratch schema as the superuser; run `make db-up` first: %v", err)
	}
	t.Cleanup(func() {
		drop, err := postgres.Open(context.Background(), superuser)
		if err != nil {
			t.Error(err)
			return
		}
		defer drop.Close()
		if _, err := drop.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Errorf("postgrestest: cannot drop the scratch schema %s: %v", schema, err)
		}
	})
	return superuser + "&search_path=" + schema
}

func url(user, password string) string {
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable",
		user, password,
		env("PGHOST", "127.0.0.1"), env("POSTGRES_PORT", "15432"), env("PGDATABASE", "app"))
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
