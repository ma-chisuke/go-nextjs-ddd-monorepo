//go:build integration

package postgres_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres/postgrestest"
)

// The pool of the writer connects only to an instance that takes writes. A
// session that starts read-only stands in for a reader, which the local
// database does not have; the pool of the reader takes it.
func TestOpenConnectsOnlyToAnInstanceThatTakesWrites(t *testing.T) {
	t.Parallel()
	url := postgrestest.ScratchURL(t) + "&default_transaction_read_only=on"

	writer, err := postgres.Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if err := writer.Ping(t.Context()); !errors.Is(err, pgconn.ErrReadOnlyConnection) {
		t.Errorf("the pool of the writer got %v from an instance that takes no writes, want %v", err, pgconn.ErrReadOnlyConnection)
	}

	reader, err := postgres.OpenReader(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if err := reader.Ping(t.Context()); err != nil {
		t.Errorf("the pool of the reader got %v, want a connection", err)
	}
}

// With a reader, ReadStale runs on it and Run on the writer. Without one,
// both run on the writer. The name of the application tells the pools apart.
func TestOpenDBSendsStaleReadsToTheReader(t *testing.T) {
	t.Parallel()
	url := postgrestest.ScratchURL(t)
	pools := func(t *testing.T, readURL string) (run, readStale string) {
		t.Helper()
		db, err := postgres.OpenDB(t.Context(), url+"&application_name=writer", readURL)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		name := func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), "SELECT current_setting('application_name')").Scan(&run)
		}
		if err := postgres.Run(t.Context(), db, tx, name); err != nil {
			t.Fatal(err)
		}
		err = postgres.ReadStale(t.Context(), db, tx, func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), "SELECT current_setting('application_name')").Scan(&readStale)
		})
		if err != nil {
			t.Fatal(err)
		}
		return run, readStale
	}

	if run, readStale := pools(t, url+"&application_name=reader"); run != "writer" || readStale != "reader" {
		t.Errorf("with a reader, Run ran on %q and ReadStale on %q, want writer and reader", run, readStale)
	}
	if run, readStale := pools(t, ""); run != "writer" || readStale != "writer" {
		t.Errorf("without a reader, Run ran on %q and ReadStale on %q, want the writer for both", run, readStale)
	}
}

// A reader URL that is not valid fails OpenDB, which then leaves nothing open.
func TestOpenDBRefusesAReaderURLThatIsNotValid(t *testing.T) {
	t.Parallel()
	if _, err := postgres.OpenDB(t.Context(), postgrestest.ScratchURL(t), "postgres://%zz"); err == nil {
		t.Error("OpenDB accepted a reader URL that is not valid")
	}
}
