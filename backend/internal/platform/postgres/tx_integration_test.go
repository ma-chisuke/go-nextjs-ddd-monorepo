//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres/postgrestest"
)

// newDB returns the database over a scratch schema of the test, with the
// table counters, which holds the counter 1 at version 1 and value 0, and
// the table tries, in which each try of a function writes a row.
func newDB(t *testing.T) (*postgres.DB, *pgxpool.Pool) {
	t.Helper()
	pool := postgrestest.Scratch(t)
	for _, statement := range []string{
		"CREATE TABLE counters (id integer PRIMARY KEY, version integer NOT NULL, value integer NOT NULL)",
		"INSERT INTO counters VALUES (1, 1, 0)",
		"CREATE TABLE tries (fn text NOT NULL, try integer NOT NULL)",
		"CREATE TABLE items (id integer PRIMARY KEY, n integer NOT NULL)",
	} {
		if _, err := pool.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	return postgres.NewDB(pool), pool
}

// tx hands a function the transaction itself, as a context hands it its
// stores.
func tx(t pgx.Tx) pgx.Tx { return t }

// try writes a row of the try of fn into the table tries.
func try(ctx context.Context, tx pgx.Tx, fn string, n int32) error {
	_, err := tx.Exec(ctx, "INSERT INTO tries (fn, try) VALUES ($1, $2)", fn, n)
	return err
}

// storedTries returns the rows of the table tries, as fn@try, in order.
func storedTries(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), "SELECT fn || '@' || try FROM tries ORDER BY fn, try")
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// meet returns when the other function has come to its meeting point too:
// it closes mine and waits for theirs.
func meet(ctx context.Context, mine, theirs chan struct{}) error {
	close(mine)
	select {
	case <-theirs:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("the other function did not come: %w", ctx.Err())
	}
}

// both runs a and b at the same time, and returns their errors.
func both(a, b func() error) (errA, errB error) {
	var wg sync.WaitGroup
	wg.Go(func() { errA = a() })
	wg.Go(func() { errB = b() })
	wg.Wait()
	return errA, errB
}

func withTimeout(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestRunCommitsOrRollsBack(t *testing.T) {
	t.Parallel()
	db, pool := newDB(t)
	ctx := t.Context()
	var level string
	err := postgres.Run(ctx, db, tx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT current_setting('transaction_isolation')").Scan(&level); err != nil {
			return err
		}
		return try(ctx, tx, "committed", 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	if level != "read committed" {
		t.Errorf("Run ran its function at the level %q, want read committed", level)
	}

	errBusiness := errors.New("a rule of the business refuses the change")
	runs := 0
	err = postgres.Run(ctx, db, tx, func(tx pgx.Tx) error {
		runs++
		if err := try(ctx, tx, "refused", 1); err != nil {
			return err
		}
		return errBusiness
	})
	if !errors.Is(err, errBusiness) || err.Error() != errBusiness.Error() || runs != 1 {
		t.Errorf("got %v after %d runs, want the error of the function after 1 run", err, runs)
	}

	err = postgres.Run(ctx, db, tx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT current_setting('transaction_isolation')").Scan(&level)
	}, postgres.Serializable())
	if err != nil {
		t.Fatal(err)
	}
	if level != "serializable" {
		t.Errorf("Run with Serializable ran its function at the level %q", level)
	}
	if got := storedTries(t, pool); !slices.Equal(got, []string{"committed@1"}) {
		t.Errorf("the database holds the tries %v, want only the committed one", got)
	}
}

// Two functions read the counter at version 1, and both write it back with
// one more. The second write finds the counter at version 2: its store
// reports ErrConflict, and Run runs the function again, which reads the
// counter anew. Both increments are stored, and nothing of the try that
// failed is.
func TestRunRunsAgainAfterALostUpdate(t *testing.T) {
	t.Parallel()
	db, pool := newDB(t)
	ctx := withTimeout(t)
	ready := map[string]chan struct{}{"a": make(chan struct{}), "b": make(chan struct{})}
	increment := func(fn, other string) func() error {
		var n int32
		return func() error {
			return postgres.Run(ctx, db, tx, func(tx pgx.Tx) error {
				n++
				if err := try(ctx, tx, fn, n); err != nil {
					return err
				}
				var version, value int32
				if err := tx.QueryRow(ctx, "SELECT version, value FROM counters WHERE id = 1").Scan(&version, &value); err != nil {
					return err
				}
				if n == 1 {
					if err := meet(ctx, ready[fn], ready[other]); err != nil {
						return err
					}
				}
				tag, err := tx.Exec(ctx, "UPDATE counters SET value = $1, version = version + 1 WHERE id = 1 AND version = $2", value+1, version)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					return fmt.Errorf("counter 1 at version %d: %w", version, postgres.ErrConflict)
				}
				return nil
			})
		}
	}
	errA, errB := both(increment("a", "b"), increment("b", "a"))
	if errA != nil || errB != nil {
		t.Fatalf("got %v and %v, want both increments to succeed", errA, errB)
	}
	var version, value int32
	if err := pool.QueryRow(t.Context(), "SELECT version, value FROM counters WHERE id = 1").Scan(&version, &value); err != nil {
		t.Fatal(err)
	}
	if version != 3 || value != 2 {
		t.Errorf("the counter is at version %d with the value %d, want version 3 with both increments", version, value)
	}
	got := storedTries(t, pool)
	if !slices.Equal(got, []string{"a@1", "b@2"}) && !slices.Equal(got, []string{"a@2", "b@1"}) {
		t.Errorf("the database holds the tries %v, want the first try of one function and the second of the other", got)
	}
}

// Two functions count the items, and each stores an item with the count
// plus one. Serializable makes PostgreSQL refuse one of them with a
// serialization failure (40001), and Run runs it again: it counts the item of
// the other, so the numbers differ. Under read committed, both store 1.
//
// A new try waits until the function of the other has ended. PostgreSQL
// refuses one function while the other commits, before that commit is
// written and visible; a new try that reads before then meets the same
// conflict, and on a busy machine writing the commit can take longer than
// the pauses of Run.
func TestRunRunsAgainAfterASerializationFailure(t *testing.T) {
	t.Parallel()
	count := func(db *postgres.DB, opts ...postgres.TxOption) (calls int32, err error) {
		ctx := withTimeout(t)
		ready := map[int32]chan struct{}{1: make(chan struct{}), 2: make(chan struct{})}
		ended := map[int32]chan struct{}{1: make(chan struct{}), 2: make(chan struct{})}
		var all atomic.Int32
		add := func(id, other int32) func() error {
			var n int32
			return func() error {
				defer close(ended[id])
				return postgres.Run(ctx, db, tx, func(tx pgx.Tx) error {
					n++
					all.Add(1)
					if n > 1 {
						select {
						case <-ended[other]:
						case <-ctx.Done():
							return fmt.Errorf("the other function did not end: %w", ctx.Err())
						}
					}
					var items int32
					if err := tx.QueryRow(ctx, "SELECT count(*) FROM items").Scan(&items); err != nil {
						return err
					}
					if n == 1 {
						if err := meet(ctx, ready[id], ready[other]); err != nil {
							return err
						}
					}
					_, err := tx.Exec(ctx, "INSERT INTO items (id, n) VALUES ($1, $2)", id, items+1)
					return err
				}, opts...)
			}
		}
		errA, errB := both(add(1, 2), add(2, 1))
		return all.Load(), errors.Join(errA, errB)
	}
	numbers := func(pool *pgxpool.Pool) []int32 {
		rows, err := pool.Query(t.Context(), "SELECT n FROM items ORDER BY n")
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[int32])
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	db, pool := newDB(t)
	calls, err := count(db, postgres.Serializable())
	if err != nil {
		t.Fatal(err)
	}
	if got := numbers(pool); !slices.Equal(got, []int32{1, 2}) || calls != 3 {
		t.Errorf("serializable: the items hold %v after %d runs, want 1 and 2 after 3 runs", got, calls)
	}

	db, pool = newDB(t)
	calls, err = count(db)
	if err != nil {
		t.Fatal(err)
	}
	if got := numbers(pool); !slices.Equal(got, []int32{1, 1}) || calls != 2 {
		t.Errorf("read committed: the items hold %v after %d runs, want 1 and 1 after 2 runs", got, calls)
	}
}

// Two functions take two locks in opposite orders. PostgreSQL ends one of
// them with a deadlock (40P01) after deadlock_timeout, a second by default,
// and Run runs it again once the other has committed.
func TestRunRunsAgainAfterADeadlock(t *testing.T) {
	t.Parallel()
	db, pool := newDB(t)
	ctx := withTimeout(t)
	locks := uuid.NewString()
	ready := map[string]chan struct{}{"a": make(chan struct{}), "b": make(chan struct{})}
	lock := func(fn, first, then, other string) func() error {
		var n int32
		return func() error {
			return postgres.Run(ctx, db, tx, func(tx pgx.Tx) error {
				n++
				if err := try(ctx, tx, fn, n); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", locks+first); err != nil {
					return err
				}
				if n == 1 {
					if err := meet(ctx, ready[fn], ready[other]); err != nil {
						return err
					}
				}
				_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", locks+then)
				return err
			})
		}
	}
	errA, errB := both(lock("a", "1", "2", "b"), lock("b", "2", "1", "a"))
	if errA != nil || errB != nil {
		t.Fatalf("got %v and %v, want both functions to succeed", errA, errB)
	}
	got := storedTries(t, pool)
	if !slices.Equal(got, []string{"a@1", "b@2"}) && !slices.Equal(got, []string{"a@2", "b@1"}) {
		t.Errorf("the database holds the tries %v, want the first try of one function and the second of the other", got)
	}
}

// After a failover, the pool of the writer can reach an instance that takes
// no writes (25006). The function runs again, on a new transaction over a
// new connection: Run closes the connections that the pool had.
func TestRunRunsAgainOnAWriterThatTakesNoWrites(t *testing.T) {
	t.Parallel()
	db, pool := newDB(t)
	ctx := t.Context()
	var n int32
	var backends []int32
	err := postgres.Run(ctx, db, tx, func(tx pgx.Tx) error {
		n++
		var backend int32
		if err := tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&backend); err != nil {
			return err
		}
		backends = append(backends, backend)
		if n == 1 {
			if _, err := tx.Exec(ctx, "SET TRANSACTION READ ONLY"); err != nil {
				return err
			}
		}
		return try(ctx, tx, "write", n)
	})
	if err != nil || n != 2 {
		t.Errorf("got %v after %d runs, want the second run to succeed", err, n)
	}
	if len(backends) == 2 && backends[0] == backends[1] {
		t.Errorf("both runs used the connection of the backend %d, want a new connection after 25006", backends[0])
	}
	if got := storedTries(t, pool); !slices.Equal(got, []string{"write@2"}) {
		t.Errorf("the database holds the tries %v, want the second one alone", got)
	}
}

// A function that meets a conflict on every try runs three times, and Run
// returns ErrTooManyConflicts. Nothing of the tries is stored.
func TestRunGivesUpAfterThreeTries(t *testing.T) {
	t.Parallel()
	db, pool := newDB(t)
	ctx := t.Context()
	var n int32
	err := postgres.Run(ctx, db, tx, func(tx pgx.Tx) error {
		n++
		if err := try(ctx, tx, "conflict", n); err != nil {
			return err
		}
		return fmt.Errorf("counter 1: %w", postgres.ErrConflict)
	})
	if !errors.Is(err, postgres.ErrTooManyConflicts) || !errors.Is(err, postgres.ErrConflict) || n != 3 {
		t.Errorf("got %v after %d runs, want ErrTooManyConflicts with the last conflict after 3 runs", err, n)
	}
	if got := storedTries(t, pool); len(got) != 0 {
		t.Errorf("the database holds the tries %v, want none", got)
	}
}

// A constraint that refuses a row, or a context that ends, is not a conflict:
// the function does not run again, and Run returns the error as it came.
func TestRunDoesNotRunAgainAfterAnotherError(t *testing.T) {
	t.Parallel()
	db, pool := newDB(t)
	ctx := t.Context()
	var n int32
	err := postgres.Run(ctx, db, tx, func(tx pgx.Tx) error {
		n++
		if err := try(ctx, tx, "taken", n); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO counters VALUES (1, 1, 0)")
		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" || errors.Is(err, postgres.ErrTooManyConflicts) || n != 1 {
		t.Errorf("got %v after %d runs, want the unique violation after 1 run", err, n)
	}

	canceled, cancel := context.WithCancel(ctx)
	n = 0
	err = postgres.Run(canceled, db, tx, func(tx pgx.Tx) error {
		n++
		cancel()
		return try(canceled, tx, "canceled", n)
	})
	if !errors.Is(err, context.Canceled) || n != 1 {
		t.Errorf("got %v after %d runs, want context.Canceled after 1 run", err, n)
	}
	if got := storedTries(t, pool); len(got) != 0 {
		t.Errorf("the database holds the tries %v, want none", got)
	}
}

// ReadStale reads in a read-only transaction, so a statement that writes fails
// with the error of the database, and is not tried again.
func TestReadStaleOnlyReads(t *testing.T) {
	t.Parallel()
	db, pool := newDB(t)
	ctx := t.Context()
	var value int32
	var readOnly string
	err := postgres.ReadStale(ctx, db, tx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT current_setting('transaction_read_only')").Scan(&readOnly); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "SELECT value FROM counters WHERE id = 1").Scan(&value)
	})
	if err != nil || readOnly != "on" || value != 0 {
		t.Errorf("got %v, read-only %q, and the value %d, want the value 0 from a read-only transaction", err, readOnly, value)
	}

	var n int32
	err = postgres.ReadStale(ctx, db, tx, func(tx pgx.Tx) error {
		n++
		return try(ctx, tx, "stale", n)
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "25006" || errors.Is(err, postgres.ErrTooManyConflicts) || n != 1 {
		t.Errorf("got %v after %d runs, want the error of the database for a write in a read-only transaction after 1 run", err, n)
	}
	if got := storedTries(t, pool); len(got) != 0 {
		t.Errorf("the database holds the tries %v, want none", got)
	}
}

// Once commits what its function stored, and rolls back when the function
// returns an error. It runs the function once, also after a conflict, and
// returns the conflict as it came. After a writer that takes no writes, the
// next call runs on a new connection.
func TestOnceRunsTheFunctionOnce(t *testing.T) {
	t.Parallel()
	db, pool := newDB(t)
	ctx := t.Context()
	if err := postgres.Once(ctx, db, tx, func(tx pgx.Tx) error { return try(ctx, tx, "commit", 1) }); err != nil {
		t.Fatal(err)
	}

	var n int32
	err := postgres.Once(ctx, db, tx, func(tx pgx.Tx) error {
		n++
		if err := try(ctx, tx, "conflict", n); err != nil {
			return err
		}
		return fmt.Errorf("counter 1: %w", postgres.ErrConflict)
	})
	if !errors.Is(err, postgres.ErrConflict) || errors.Is(err, postgres.ErrTooManyConflicts) || n != 1 {
		t.Errorf("got %v after %d runs, want the conflict after 1 run", err, n)
	}

	var backends []int32
	backend := func(tx pgx.Tx) error {
		var b int32
		if err := tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&b); err != nil {
			return err
		}
		backends = append(backends, b)
		return nil
	}
	err = postgres.Once(ctx, db, tx, func(tx pgx.Tx) error {
		if err := backend(tx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SET TRANSACTION READ ONLY"); err != nil {
			return err
		}
		return try(ctx, tx, "read-only", 1)
	})
	if sqlState := pgErrCode(err); sqlState != "25006" {
		t.Errorf("got %v, want the error 25006 of the database", err)
	}
	if err := postgres.Once(ctx, db, tx, backend); err != nil {
		t.Fatal(err)
	}
	if len(backends) == 2 && backends[0] == backends[1] {
		t.Errorf("both calls used the connection of the backend %d, want a new connection after 25006", backends[0])
	}

	if got := storedTries(t, pool); !slices.Equal(got, []string{"commit@1"}) {
		t.Errorf("the database holds the tries %v, want the committed one alone", got)
	}
}

// pgErrCode returns the SQLSTATE of the error of PostgreSQL in err, or "".
func pgErrCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}
