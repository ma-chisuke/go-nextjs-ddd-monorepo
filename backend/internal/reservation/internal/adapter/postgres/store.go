// Package postgres is the database side of the Reservation context: its
// schema (schema.sql), its queries (queries/), the code that sqlc generates
// from them (*.gen.go), the transactions and the stores that implement the
// ports of the use cases over them, and the outbox from which the relay
// publishes the events of the context (outbox.go). Generated types do not
// leave this package: the stores turn rows into domain objects and back
// (TPL-0011), and domain events into integration events (events.go).
package postgres

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// The SQLSTATEs and the constraints that the stores turn into the errors of
// the ports.
const (
	exclusionViolation = "23P01"
	uniqueViolation    = "23505"
	noOverlap          = "reservations_no_overlap"
	uniqueKey          = "idempotency_keys_key_key"
)

// The values of the column status.
const (
	statusConfirmed = "confirmed"
	statusCancelled = "cancelled"
)

// Transactions implements app.Transactions over the database of the
// service, connected as the runtime role of Reservation. Each function gets
// the stores of its own transaction: no store has a pool, and none opens a
// transaction (TPL-0032).
type Transactions struct {
	db *platformpostgres.DB
}

var _ app.Transactions = (*Transactions)(nil)

// NewTransactions returns the transactions over db.
func NewTransactions(db *platformpostgres.DB) *Transactions {
	return &Transactions{db: db}
}

// Run implements app.Transactions with platformpostgres.Run, at the
// isolation level read committed.
func (t *Transactions) Run(ctx context.Context, fn func(app.Stores) error) error {
	return tooManyConflicts(platformpostgres.Run(ctx, t.db, stores, fn))
}

// ReadStale implements app.Transactions with platformpostgres.ReadStale.
func (t *Transactions) ReadStale(ctx context.Context, fn func(app.ReadStores) error) error {
	return tooManyConflicts(platformpostgres.ReadStale(ctx, t.db, readStores, fn))
}

// stores returns the stores of the transaction.
func stores(tx pgx.Tx) app.Stores {
	q := New(tx)
	return app.Stores{Reservations: reservations{q}, Keys: keys{q}, Events: events{q}}
}

// readStores returns the stores of the read-only transaction.
func readStores(tx pgx.Tx) app.ReadStores {
	return app.ReadStores{Reservations: reservations{New(tx)}}
}

// tooManyConflicts adds the error of the port to the error of the platform
// for a conflict that outlasted every try.
func tooManyConflicts(err error) error {
	if errors.Is(err, platformpostgres.ErrTooManyConflicts) {
		return fmt.Errorf("%w: %w", app.ErrTooManyConflicts, err)
	}
	return err
}

// reservations implements app.ReservationStore over the queries of one
// transaction.
type reservations struct{ q *Queries }

// Get returns the reservation with the id.
func (s reservations) Get(ctx context.Context, id domain.ReservationID) (app.Versioned, error) {
	row, err := s.q.GetReservation(ctx, uuid.UUID(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Versioned{}, app.ErrNotFound
	}
	if err != nil {
		return app.Versioned{}, fmt.Errorf("get reservation: %w", err)
	}
	return versioned(row)
}

// Overlaps reports whether a confirmed reservation of the room, other than
// except, overlaps the period.
func (s reservations) Overlaps(ctx context.Context, room domain.RoomID, period domain.Period, except domain.ReservationID) (bool, error) {
	overlaps, err := s.q.Overlaps(ctx, OverlapsParams{
		RoomID:   uuid.UUID(room),
		ExceptID: uuid.UUID(except),
		StartsAt: period.Start,
		EndsAt:   period.End,
	})
	if err != nil {
		return false, fmt.Errorf("overlaps: %w", err)
	}
	return overlaps, nil
}

// List returns the reservations that q selects, in the order of (start, id).
func (s reservations) List(ctx context.Context, q app.ListQuery) ([]domain.Reservation, error) {
	limit, err := int32Of(q.Limit)
	if err != nil {
		return nil, err
	}
	params := ListReservationsParams{
		AfterStartsAt: q.AfterStart,
		AfterID:       uuid.UUID(q.AfterID),
		WindowFrom:    q.From,
		WindowTo:      q.To,
		PageSize:      limit,
	}
	if q.Room != nil {
		room := uuid.UUID(*q.Room)
		params.RoomID = &room
	}
	rows, err := s.q.ListReservations(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list reservations: %w", err)
	}
	page := make([]domain.Reservation, 0, len(rows))
	for _, row := range rows {
		v, err := versioned(GetReservationRow(row))
		if err != nil {
			return nil, err
		}
		page = append(page, v.Reservation)
	}
	return page, nil
}

// Add inserts the reservation at version 1. The exclusion constraint refuses
// an overlapping confirmed reservation; when two transactions race, the
// database makes the second wait for the first and then refuses it.
func (s reservations) Add(ctx context.Context, r domain.Reservation, at time.Time) (app.Version, error) {
	params, err := insertParams(r, at)
	if err != nil {
		return 0, err
	}
	version, err := s.q.InsertReservation(ctx, params)
	if err != nil {
		return 0, portError(err)
	}
	return app.Version(version), nil
}

// Update replaces the reservation if it is still at version read. A row at
// another version was changed by another transaction since the function read
// it: Update returns platformpostgres.ErrConflict, and the function runs
// again.
func (s reservations) Update(ctx context.Context, r domain.Reservation, read app.Version, at time.Time) (app.Version, error) {
	readVersion, err := int32Of(int(read))
	if err != nil {
		return 0, err
	}
	status, err := statusText(r.Status())
	if err != nil {
		return 0, err
	}
	version, err := s.q.UpdateReservation(ctx, UpdateReservationParams{
		StartsAt:    r.Period().Start,
		EndsAt:      r.Period().End,
		Attendees:   r.Attendees(),
		Status:      status,
		At:          at,
		ID:          uuid.UUID(r.ID()),
		ReadVersion: readVersion,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("update reservation %s at version %d: %w", r.ID(), read, platformpostgres.ErrConflict)
	}
	if err != nil {
		return 0, portError(err)
	}
	return app.Version(version), nil
}

// keys implements app.KeyStore over the queries of one transaction.
type keys struct{ q *Queries }

// Find returns the idempotency key.
func (s keys) Find(ctx context.Context, key string) (app.IdempotencyKey, error) {
	row, err := s.q.GetIdempotencyKey(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.IdempotencyKey{}, app.ErrNotFound
	}
	if err != nil {
		return app.IdempotencyKey{}, fmt.Errorf("find idempotency key: %w", err)
	}
	return app.IdempotencyKey{
		Key:         row.Key,
		Fingerprint: row.Fingerprint,
		Reservation: domain.ReservationID(row.ReservationID),
	}, nil
}

// Add inserts the idempotency key. The unique constraint refuses a key that
// another transaction stored, even at the same time.
func (s keys) Add(ctx context.Context, key app.IdempotencyKey, at time.Time) error {
	err := s.q.InsertIdempotencyKey(ctx, InsertIdempotencyKeyParams{
		ReservationID: uuid.UUID(key.Reservation),
		Key:           key.Key,
		Fingerprint:   key.Fingerprint,
		CreatedAt:     at,
	})
	if err != nil {
		return portError(err)
	}
	return nil
}

// events implements app.EventStore over the queries of one transaction: it
// writes the integration events of a change into the outbox.
type events struct{ q *Queries }

// Add writes the integration events of the domain events into the outbox,
// with version, the version that the change gave the reservation in the same
// transaction, as their sequence (TPL-0031). A domain event without an
// integration event fails the whole change.
func (s events) Add(ctx context.Context, changes []domain.Event, version app.Version, at time.Time) error {
	sequence, err := int32Of(int(version))
	if err != nil {
		return err
	}
	pending, err := pendingEvents(changes)
	if err != nil {
		return err
	}
	return insertEvents(ctx, s.q, pending, sequence, at)
}

// portError turns the refusals of the constraints into the errors of the
// port.
func portError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case pgErr.Code == exclusionViolation && pgErr.ConstraintName == noOverlap:
			return app.ErrOverlap
		case pgErr.Code == uniqueViolation && pgErr.ConstraintName == uniqueKey:
			return app.ErrKeyTaken
		}
	}
	return fmt.Errorf("store reservation: %w", err)
}

func insertParams(r domain.Reservation, at time.Time) (InsertReservationParams, error) {
	status, err := statusText(r.Status())
	if err != nil {
		return InsertReservationParams{}, err
	}
	return InsertReservationParams{
		ID:             uuid.UUID(r.ID()),
		RoomID:         uuid.UUID(r.Room()),
		StartsAt:       r.Period().Start,
		EndsAt:         r.Period().End,
		Attendees:      r.Attendees(),
		OrganizerEmail: r.Organizer(),
		Status:         status,
		At:             at,
	}, nil
}

// versioned turns a row into a reservation and its version.
func versioned(row GetReservationRow) (app.Versioned, error) {
	status, err := statusFrom(row.Status)
	if err != nil {
		return app.Versioned{}, err
	}
	r := domain.Restore(
		domain.ReservationID(row.ID),
		domain.RoomID(row.RoomID),
		domain.Period{Start: row.StartsAt, End: row.EndsAt},
		row.Attendees,
		row.OrganizerEmail,
		status,
	)
	return app.Versioned{Reservation: r, Version: app.Version(row.Version)}, nil
}

func statusText(s domain.Status) (string, error) {
	switch s {
	case domain.StatusConfirmed:
		return statusConfirmed, nil
	case domain.StatusCancelled:
		return statusCancelled, nil
	}
	return "", fmt.Errorf("store reservation: the status %s has no column value", s)
}

func statusFrom(text string) (domain.Status, error) {
	switch text {
	case statusConfirmed:
		return domain.StatusConfirmed, nil
	case statusCancelled:
		return domain.StatusCancelled, nil
	}
	return 0, fmt.Errorf("read reservation: the status %q is not known", text)
}

// int32Of returns n as an int32, the type of an integer column.
func int32Of(n int) (int32, error) {
	if n < math.MinInt32 || n > math.MaxInt32 {
		return 0, fmt.Errorf("store reservation: %d does not fit in an integer column", n)
	}
	return int32(n), nil
}
