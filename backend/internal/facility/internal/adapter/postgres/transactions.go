package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
)

// ErrTooManyConflicts is what Transactions returns when every try of a
// function met a conflict with another transaction, and the tries are used
// up (TPL-0032).
var ErrTooManyConflicts = platformpostgres.ErrTooManyConflicts

// Reads is the part of the queries that only reads. The function of
// ReadStale receives it, so a write there does not compile.
type Reads interface {
	GetRoom(ctx context.Context, id uuid.UUID) (Room, error)
	ListRooms(ctx context.Context, arg ListRoomsParams) ([]Room, error)
}

var _ Reads = (*Queries)(nil)

// Transactions runs the database work of a use case of Facility as a
// function in one transaction, with platform/postgres (TPL-0032). Facility
// has no domain layer, so a function receives the generated queries of its
// transaction, not stores (TPL-0003). Nothing else reaches the database.
type Transactions struct {
	db *platformpostgres.DB
}

// NewTransactions returns the transactions over db.
func NewTransactions(db *platformpostgres.DB) *Transactions {
	return &Transactions{db: db}
}

// Run runs fn with the queries of one transaction on the writer, at the
// isolation level read committed, and runs it again after a conflict.
func (t *Transactions) Run(ctx context.Context, fn func(Querier) error) error {
	return platformpostgres.Run(ctx, t.db, queries, fn)
}

// ReadStale runs fn with the queries that only read, in one read-only
// transaction, on the reader when the service has one.
func (t *Transactions) ReadStale(ctx context.Context, fn func(Reads) error) error {
	return platformpostgres.ReadStale(ctx, t.db, reads, fn)
}

func queries(tx pgx.Tx) Querier { return New(tx) }

func reads(tx pgx.Tx) Reads { return New(tx) }
