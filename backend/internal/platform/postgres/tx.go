package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The errors of a function that Run runs.
var (
	// ErrConflict is what a store returns when a row changed since the
	// function read it: another transaction committed a change in between,
	// such as an UPDATE that names the version that the function read and
	// finds the row at another one. Run runs the function again, which reads
	// the row anew. A store wraps it, so that the log tells which row.
	ErrConflict = errors.New("the row changed since the function read it")
	// ErrTooManyConflicts is what Run and ReadStale return when every try of
	// the function met a conflict. It wraps the conflict of the last try.
	ErrTooManyConflicts = errors.New("every try of the function met a conflict")
)

// The SQLSTATEs after which another try can succeed.
const (
	// serializationFailure: PostgreSQL could not order the transaction with
	// another one, at the level serializable, or a reader canceled a query
	// that conflicted with the changes that it replays.
	serializationFailure = "40001"
	// deadlockDetected: the transaction waited for a lock of another one,
	// which waited for one of this.
	deadlockDetected = "40P01"
	// readOnlyTransaction: the instance takes no writes. On the pool of the
	// writer, this is an instance that is a reader now, after a failover,
	// and a new connection reaches the new writer.
	readOnlyTransaction = "25006"
)

// The tries of a function: three at most, with a pause between two tries
// that grows and varies. The first pause is between half of firstPause and
// all of it, and each further one is twice as long. A random pause keeps two
// functions that met from meeting again at once.
const (
	maxTries   = 3
	firstPause = 20 * time.Millisecond
)

// DB is the database of a service: the pool of the writer, on which Run runs
// its functions, and the pool on which ReadStale runs its functions. A
// service without a reader reads on the writer.
type DB struct {
	writer *pgxpool.Pool
	reader *pgxpool.Pool
	retry  retry
}

// NewDB returns the database of a service whose pool of the writer is
// writer, without a reader: ReadStale runs on that pool too. OpenDB opens a
// database with a reader.
func NewDB(writer *pgxpool.Pool) *DB {
	return &DB{
		writer: writer,
		reader: writer,
		retry:  retry{tries: maxTries, pause: pauses(rand.Reader), wait: wait},
	}
}

// Close closes the pools of the database.
func (db *DB) Close() {
	if db.reader != db.writer {
		db.reader.Close()
	}
	db.writer.Close()
}

// TxOption changes the transaction in which Run runs a function.
type TxOption func(*pgx.TxOptions)

// Serializable runs the function at the isolation level serializable instead
// of read committed. A function whose decision rests on rows that it reads
// and does not write asks for it, or locks those rows: under read committed,
// another transaction can change them before the function commits. PostgreSQL
// then refuses one of the two transactions with a serialization failure, and
// Run runs its function again.
func Serializable() TxOption {
	return func(o *pgx.TxOptions) { o.IsoLevel = pgx.Serializable }
}

// Run runs fn in one transaction on the writer, at the isolation level read
// committed unless an option says otherwise. fn receives what bind makes of
// the transaction: the stores of a context, or its generated queries. Run
// commits when fn returns nil, and rolls back when fn returns an error, which
// it returns.
//
// When the try met a conflict, Run rolls back and runs fn again from its
// start, in a new transaction: a conflict is ErrConflict, which a store
// returns, a serialization failure, a deadlock, or a writer that takes no
// writes. fn runs three times at most, and after the last try Run returns
// ErrTooManyConflicts. Any other error ends Run at once: an error of the
// business, a constraint that refuses a row, or a context that ended.
//
// A writer that takes no writes means a failover: every connection of the
// pool reaches the old writer, which is a reader now. Run closes them all
// before the next try, so that the pool connects anew, to the new writer.
//
// So fn touches the database alone, through what it receives: a call of
// another service, or a mail, would repeat with each try. It gives its result
// back through variables that each try sets anew, and changes nothing else
// outside itself. Nothing carries the transaction in ctx.
func Run[T any](ctx context.Context, db *DB, bind func(pgx.Tx) T, fn func(T) error, opts ...TxOption) error {
	options := pgx.TxOptions{IsoLevel: pgx.ReadCommitted}
	for _, o := range opts {
		o(&options)
	}
	return db.retry.do(ctx, conflict, func(ctx context.Context) error {
		err := pgx.BeginTxFunc(ctx, db.writer, options, func(tx pgx.Tx) error {
			return fn(bind(tx))
		})
		if sqlState(err) == readOnlyTransaction {
			db.writer.Reset()
		}
		return err
	})
}

// Once runs fn in one transaction on the writer, at the isolation level read
// committed, and only once: after a conflict it rolls back and returns the
// conflict, and fn does not run again. It is the form for work that has an
// effect outside the database while its transaction is open, and that comes
// again by itself when it fails, such as the relay of an outbox, which
// publishes the events that it locked and marks them before it commits
// (TPL-0031): a new try would repeat the effect. Like Run, it closes the
// connections of the pool after a writer that takes no writes, so that the
// next call reaches the new writer.
func Once[T any](ctx context.Context, db *DB, bind func(pgx.Tx) T, fn func(T) error) error {
	err := pgx.BeginTxFunc(ctx, db.writer, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		return fn(bind(tx))
	})
	if sqlState(err) == readOnlyTransaction {
		db.writer.Reset()
	}
	return err
}

// ReadStale runs fn in one read-only transaction, on the reader of the
// service, or on the writer when the service has no reader. A reader lags
// behind the writer, so what fn reads may lack the changes of the last
// moments: a use case reads there only where that does no harm, and never
// what a person has just changed. fn receives what bind makes of the
// transaction, which has methods for reading alone; a statement that writes
// fails in every environment, with the error of the database, and is not
// tried again. A serialization failure or a deadlock is, as in Run.
func ReadStale[T any](ctx context.Context, db *DB, bind func(pgx.Tx) T, fn func(T) error) error {
	options := pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: pgx.ReadOnly}
	return db.retry.do(ctx, readConflict, func(ctx context.Context) error {
		return pgx.BeginTxFunc(ctx, db.reader, options, func(tx pgx.Tx) error {
			return fn(bind(tx))
		})
	})
}

// conflict reports whether a try of a function on the writer failed with err
// for a reason that another try can remove.
func conflict(err error) bool {
	if errors.Is(err, ErrConflict) {
		return true
	}
	switch sqlState(err) {
	case serializationFailure, deadlockDetected, readOnlyTransaction:
		return true
	}
	return false
}

// readConflict is conflict for a read-only transaction, in which a statement
// that writes fails with readOnlyTransaction on every try.
func readConflict(err error) bool {
	return conflict(err) && sqlState(err) != readOnlyTransaction
}

// sqlState returns the SQLSTATE of the error of PostgreSQL in err, or "".
func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// retry runs the tries of a function.
type retry struct {
	// tries is how often a function runs at most.
	tries int
	// pause returns the pause after the try with the number n, from 1.
	pause func(n int) time.Duration
	// wait waits for d, or until ctx ends.
	wait func(ctx context.Context, d time.Duration) error
}

// do runs try until it returns an error for which again is false, at most
// r.tries times, and returns what the last try returned. again is false for
// nil, so a try that succeeds is the last. When every try failed with an
// error for which again is true, do returns ErrTooManyConflicts, which wraps
// the error of the last try.
func (r retry) do(ctx context.Context, again func(error) bool, try func(context.Context) error) error {
	for n := 1; ; n++ {
		err := try(ctx)
		if !again(err) {
			return err
		}
		if n >= r.tries {
			return fmt.Errorf("postgres: %w: %d tries: %w", ErrTooManyConflicts, n, err)
		}
		if waitErr := r.wait(ctx, r.pause(n)); waitErr != nil {
			return fmt.Errorf("postgres: %w, after try %d met a conflict: %w", waitErr, n, err)
		}
	}
}

// pauses returns the pause after the try with the number n, from 1: at
// random between half and all of firstPause·2^(n-1), with the random numbers
// of random. If random fails, the pause is all of it.
func pauses(random io.Reader) func(n int) time.Duration {
	return func(n int) time.Duration {
		full := firstPause << (n - 1)
		half := full / 2
		jitter, err := rand.Int(random, big.NewInt(int64(half)))
		if err != nil {
			return full
		}
		return half + time.Duration(jitter.Int64())
	}
}

// wait waits for d, or until ctx ends, and then returns the error of ctx.
func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
