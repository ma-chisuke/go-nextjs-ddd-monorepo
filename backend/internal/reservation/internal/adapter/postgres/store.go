// Package postgres is the database side of the Reservation context: its
// schema (schema.sql), its queries (queries/), the code that sqlc generates
// from them (*.gen.go), the transactions and the stores that implement the
// ports of the use cases over them, and the outbox, into which the store of
// events writes the integration events of each change (events.go) and from
// which the relay publishes them (outbox.go). Generated types do not leave
// this package: the stores turn rows into domain objects and back
// (TPL-0011). The mapping from domain events to integration events is in
// adapter/event, so this package does not know the published contract.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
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

// HandleFact implements app.Transactions with platformpostgres.HandleFact,
// at the isolation level read committed. The table inbox holds the facts.
func (t *Transactions) HandleFact(ctx context.Context, fact event.Fact, fn func(app.Stores) error) (bool, error) {
	handled, err := platformpostgres.HandleFact(ctx, t.db, inboxStores, recordInInbox, fact,
		func(s withInbox) error { return fn(s.stores) })
	return handled, tooManyConflicts(err)
}

// RunJob implements app.Transactions with platformpostgres.RunJob, at the
// isolation level read committed. The table inbox holds the facts of the
// invocations too, beside those of the events.
func (t *Transactions) RunJob(ctx context.Context, inv job.Invocation, fn func(app.Stores) error) (job.Outcome, error) {
	outcome, err := platformpostgres.RunJob(ctx, t.db, inboxStores, recordInInbox, inv,
		func(s withInbox) error { return fn(s.stores) })
	return outcome, tooManyConflicts(err)
}

// ForgetInvocations returns the deletion of the facts of the invocations of
// the jobs of Reservation from its inbox, for the timer of the consumer
// (job.NewInvocationPruner, TPL-0036): one transaction of
// platformpostgres.Run that deletes the facts whose type starts with the
// prefix and that were handled before the instant.
func ForgetInvocations(db *platformpostgres.DB) job.ForgetInvocations {
	return func(ctx context.Context, prefix string, before time.Time) (int64, error) {
		var deleted int64
		err := platformpostgres.Run(ctx, db, func(tx pgx.Tx) *Queries { return New(tx) }, func(q *Queries) error {
			var err error
			deleted, err = q.DeleteJobInvocations(ctx, DeleteJobInvocationsParams{Prefix: prefix, Before: before})
			return err
		})
		if err != nil {
			return 0, fmt.Errorf("reservation: forget the invocations of the jobs handled before %s: %w", before.Format(time.RFC3339), err)
		}
		return deleted, nil
	}
}

// stores returns the stores of the transaction.
func stores(tx pgx.Tx) app.Stores {
	return storesOf(New(tx))
}

// storesOf returns the stores over the queries of one transaction.
func storesOf(q *Queries) app.Stores {
	return app.Stores{Reservations: reservations{q}, Keys: keys{q}, Events: events{q}, Rooms: rooms{q}, Usage: usage{q}}
}

// withInbox is what a transaction of HandleFact holds: the stores that the
// function of the use case receives, and the queries of the inbox, which
// the use case does not see.
type withInbox struct {
	q      *Queries
	stores app.Stores
}

// inboxStores returns the stores and the queries of the transaction.
func inboxStores(tx pgx.Tx) withInbox {
	q := New(tx)
	return withInbox{q: q, stores: storesOf(q)}
}

// recordInInbox records the fact in the inbox, and reports whether it is
// new (platformpostgres.RecordFact).
func recordInInbox(ctx context.Context, s withInbox, f event.Fact) (bool, error) {
	rows, err := s.q.RecordFact(ctx, RecordFactParams{FactID: f.ID, EventID: f.EventID, EventType: f.EventType})
	return rows == 1, err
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
		RemindedFor: remindedFor(r),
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

// Holding returns the confirmed reservations of the room that end after the
// instant, each locked until the transaction ends.
func (s reservations) Holding(ctx context.Context, room domain.RoomID, after time.Time) ([]app.Versioned, error) {
	rows, err := s.q.ListReservationsHoldingRoom(ctx, ListReservationsHoldingRoomParams{RoomID: uuid.UUID(room), After: after})
	if err != nil {
		return nil, fmt.Errorf("the reservations holding room %s: %w", room, err)
	}
	holding := make([]app.Versioned, 0, len(rows))
	for _, row := range rows {
		v, err := versioned(GetReservationRow(row))
		if err != nil {
			return nil, err
		}
		holding = append(holding, v)
	}
	return holding, nil
}

// DueForReminder returns the confirmed reservations that start after now and
// no later than until, whose organizer was not reminded of that start, limit
// of them at most, each locked until the transaction ends.
func (s reservations) DueForReminder(ctx context.Context, now, until time.Time, limit int) ([]app.Versioned, error) {
	maxRows, err := int32Of(limit)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListReservationsDueForReminder(ctx, ListReservationsDueForReminderParams{Now: now, Until: until, MaxRows: maxRows})
	if err != nil {
		return nil, fmt.Errorf("the reservations due for a reminder: %w", err)
	}
	due := make([]app.Versioned, 0, len(rows))
	for _, row := range rows {
		v, err := versioned(GetReservationRow(row))
		if err != nil {
			return nil, err
		}
		due = append(due, v)
	}
	return due, nil
}

// rooms implements app.RoomStore over the queries of one transaction. The
// hold and the lock of a room are advisory locks of the transaction on one
// key of the room (lockKey), shared for a hold and exclusive for a lock, so
// that no row of the room needs to exist before its retirement.
type rooms struct{ q *Queries }

// Hold holds the room, and then reads its retirement, in a statement of its
// own that sees what committed while the hold waited.
func (s rooms) Hold(ctx context.Context, room domain.RoomID) (time.Time, error) {
	if err := s.q.HoldRoom(ctx, lockKey(room)); err != nil {
		return time.Time{}, fmt.Errorf("hold room %s: %w", room, err)
	}
	retiredAt, err := s.q.GetRoomRetirement(ctx, uuid.UUID(room))
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("the retirement of room %s: %w", room, err)
	}
	return retiredAt, nil
}

// Retire locks the room, and then records its retirement, unless it is
// recorded already.
func (s rooms) Retire(ctx context.Context, room domain.RoomID, retiredAt, at time.Time) error {
	if err := s.q.LockRoom(ctx, lockKey(room)); err != nil {
		return fmt.Errorf("lock room %s: %w", room, err)
	}
	err := s.q.InsertRoomRetirement(ctx, InsertRoomRetirementParams{RoomID: uuid.UUID(room), RetiredAt: retiredAt, RecordedAt: at})
	if err != nil {
		return fmt.Errorf("record the retirement of room %s: %w", room, err)
	}
	return nil
}

// lockKey is the key of the advisory locks of the room: 64 bits of the hash
// FNV-1a of the name of the context and the id of the room. The keys of
// advisory locks are shared by every schema of the database, and the name
// keeps the rooms of Reservation apart from the keys of another context. Two
// rooms that share a key wait for each other, which costs time and nothing
// else.
func lockKey(room domain.RoomID) int64 {
	h := fnv.New64a()
	// The Write of a hash never fails.
	_, _ = h.Write([]byte("reservation.room"))
	_, _ = h.Write(room[:])
	var key int64
	for _, b := range h.Sum(nil) {
		key = key<<8 | int64(b)
	}
	return key
}

// usage implements app.UsageStore over the queries of one transaction.
type usage struct{ q *Queries }

// Summarize writes the usage of the rooms on the days from the midnight from
// up to the midnight until, both in UTC, at the time at, in the one statement
// SummarizeRoomUsage: the database computes it from the reservations that it
// holds, and no reservation leaves it.
func (s usage) Summarize(ctx context.Context, from, until, at time.Time) (app.UsageWrites, error) {
	row, err := s.q.SummarizeRoomUsage(ctx, SummarizeRoomUsageParams{Since: from, Until: until, SummarizedAt: at})
	if err != nil {
		return app.UsageWrites{}, fmt.Errorf("summarize the usage of the rooms: %w", err)
	}
	return app.UsageWrites{Written: int(row.Written), Removed: int(row.Removed)}, nil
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
		OrganizerID:    organizerID(r.Organizer()),
		OrganizerEmail: r.Organizer().Email(),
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
		organizer(row.OrganizerID, row.OrganizerEmail),
		status,
	)
	if row.RemindedFor != nil {
		r = r.RestoreReminder(*row.RemindedFor)
	}
	return app.Versioned{Reservation: r, Version: app.Version(row.Version)}, nil
}

// remindedFor is the column reminded_for of the reservation: null while its
// organizer was never reminded.
func remindedFor(r domain.Reservation) *time.Time {
	if r.RemindedFor().IsZero() {
		return nil
	}
	at := r.RemindedFor()
	return &at
}

// organizerID is the column organizer_id of the organizer: null for a
// reservation from before people signed in to book, which has no id.
func organizerID(o domain.Organizer) *string {
	if o.ID() == "" {
		return nil
	}
	id := o.ID()
	return &id
}

// organizer is the organizer that the columns organizer_id and
// organizer_email hold.
func organizer(id *string, email string) domain.Organizer {
	if id == nil {
		return domain.RestoreOrganizer("", email)
	}
	return domain.RestoreOrganizer(*id, email)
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
