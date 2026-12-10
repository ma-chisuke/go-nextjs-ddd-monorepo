package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
)

// The inbox of a consumer of events (TPL-0031, TPL-0032).
//
// A consumer keeps a table in its own schema, declared in its schema.sql,
// with a unique constraint on the fact id: its inbox. It records the fact of
// each event that it handles there, with an INSERT ... ON CONFLICT DO NOTHING
// of its generated queries, in the transaction of its work. Each version of
// an event carries the fact id of its fact, and a delivery that comes again
// carries it too, so the inbox finds a fact that was handled before however
// it comes. When another transaction has recorded the same fact and not
// ended, the insert waits for it: after its commit, the insert inserts
// nothing and the fact was handled; after its rollback, the insert inserts
// the row. So two deliveries of one fact at the same moment have one effect.
//
// The platform knows neither the table nor the query: the context hands them
// to HandleFact or ActOnFact as a RecordFact, as it hands its stores to Run.

// RecordFact records the fact in the inbox of a consumer, with what bind made
// of the transaction, and reports whether the fact is new: false when the
// inbox holds it already. A context implements it with the insert above.
type RecordFact[T any] func(ctx context.Context, s T, f event.Fact) (bool, error)

// actCommitTimeout bounds the commit of ActOnFact after the consumer acted.
// The commit does not end with the context of the event: once the effect has
// happened, losing its record would let it happen twice.
const actCommitTimeout = 10 * time.Second

// HandleFact runs fn with Run, in one transaction after record has recorded
// the fact, and skips fn when the fact was there already: the consumer
// handled it before. It reports whether fn ran in the transaction that
// committed. Run runs the whole function again after a conflict, record
// included, because the record of a try that failed rolled back with it. So
// HandleFact is the form for a consumer whose effect is inside the database:
// fn touches the database alone, as for Run.
func HandleFact[T any](ctx context.Context, db *DB, bind func(pgx.Tx) T, record RecordFact[T], f event.Fact,
	fn func(T) error, opts ...TxOption,
) (bool, error) {
	var handled bool
	err := Run(ctx, db, bind, func(s T) error {
		handled = false
		isNew, err := record(ctx, s, f)
		if err != nil {
			return fmt.Errorf("record the fact %s: %w", f.ID, err)
		}
		if !isNew {
			return nil
		}
		if err := fn(s); err != nil {
			return err
		}
		handled = true
		return nil
	}, opts...)
	if err != nil {
		return false, err
	}
	return handled, nil
}

// ActOnFact records the fact, acts, and commits, in that order, in one
// transaction on the writer. It is the form for a consumer whose effect is
// outside the database, such as a mail (TPL-0032). It reports whether it
// acted.
//
//   - When record finds the fact, ActOnFact does not act.
//   - When act fails, the record rolls back, and ActOnFact returns the error
//     of act, so that the event comes again.
//   - ActOnFact runs once, and never again: a new try would act twice. A
//     conflict in record, such as a deadlock, is returned as an error, and
//     the event comes again.
//   - A second delivery of the fact while the first acts waits in its record
//     until the first ends: it finds the fact after the commit, and acts
//     after the rollback.
//
// One window stays open. act has had its effect, and the commit fails: the
// fact is not recorded, the event comes again, and the effect happens twice.
// Delivery at least once cannot close it without the help of whoever takes
// the effect, such as a mail server that knows the mail. The commit
// therefore does not end with ctx, which keeps the window as short as the
// commit, and actCommitTimeout bounds it.
func ActOnFact[T any](ctx context.Context, db *DB, bind func(pgx.Tx) T, record RecordFact[T], f event.Fact,
	act func(context.Context) error,
) (bool, error) {
	tx, err := db.writer.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return false, fmt.Errorf("postgres: begin: %w", err)
	}
	// After the commit, the rollback does nothing. Before it, every return
	// takes the record back; if ctx has ended, pgx closes the connection, and
	// PostgreSQL rolls back.
	defer func() { _ = tx.Rollback(ctx) }()

	isNew, err := record(ctx, bind(tx), f)
	if err != nil {
		return false, fmt.Errorf("postgres: record the fact %s: %w", f.ID, err)
	}
	if !isNew {
		return false, nil
	}
	if err := act(ctx); err != nil {
		return false, err
	}
	commitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), actCommitTimeout)
	defer cancel()
	if err := tx.Commit(commitCtx); err != nil {
		return true, fmt.Errorf("postgres: acted on the fact %s, but its record was not committed: %w", f.ID, err)
	}
	return true, nil
}
