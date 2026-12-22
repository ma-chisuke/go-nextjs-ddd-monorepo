package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/outbox"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
)

// Outbox implements outbox.Source over the table outbox, connected as the
// runtime role of Facility. A use case writes each event there in the
// transaction of its change, through the store of events, and the relay of
// the platform reads it from here (TPL-0013).
type Outbox struct {
	db      *platformpostgres.DB
	queries *Queries
	now     func() time.Time
	logger  *slog.Logger
}

var _ outbox.Source = (*Outbox)(nil)

// NewOutbox returns the outbox over pool. now gives the instant at which
// Drain marks an event as published, and logger receives the events that
// cannot be read.
func NewOutbox(pool *pgxpool.Pool, now func() time.Time, logger *slog.Logger) *Outbox {
	return &Outbox{db: platformpostgres.NewDB(pool), queries: New(pool), now: now, logger: logger}
}

// Drain implements outbox.Source. It locks up to limit events that wait, the
// oldest first, with FOR UPDATE SKIP LOCKED: the events that another relay
// holds are left out, and another relay leaves out these, so no event goes
// to two relays at once. It leaves out an event while an earlier event of its
// subject waits, which keeps the order of the events of one room (TPL-0031):
// the columns subject and sequence of the rows say which is earlier, and the
// query decides it from the rows that are committed, so an event that
// another relay holds now is an earlier event that waits. It calls publish
// for each event, then marks the events for which publish returned nil, and
// commits. When Drain returns an error, the transaction rolled back and no
// event is marked.
//
// A row that does not hold a valid envelope under its own id, subject, and
// sequence is a bug of the code that wrote it. Drain does not hand it to
// publish: it logs the error, and leaves the row in the outbox like an event
// that publish refused. Such a row holds up the later events of its subject,
// as a refused event does, and no other event: the events of the other rooms
// go on.
func (o *Outbox) Drain(ctx context.Context, limit int, publish func(context.Context, event.Envelope) error) (int, error) {
	if limit <= 0 {
		return 0, nil
	}
	batch, err := int32Of(limit)
	if err != nil {
		return 0, err
	}
	var published []uuid.UUID
	// Once, and not Run: Drain publishes before it commits, and a new try
	// would publish the events again. When it fails, the relay drains again.
	err = platformpostgres.Once(ctx, o.db, o.queries.WithTx, func(q *Queries) error {
		rows, err := q.LockUnpublishedEvents(ctx, batch)
		if err != nil {
			return err
		}
		for _, row := range rows {
			e, err := envelopeOf(row)
			if err != nil {
				o.logger.ErrorContext(ctx, "an event of the outbox cannot be read, and stays in the outbox",
					slog.String(logging.EventIDKey, row.ID.String()), slog.Any("error", err))
				continue
			}
			// The relay logs the error of publish, and the event stays.
			if publish(ctx, e) != nil {
				continue
			}
			published = append(published, row.ID)
		}
		if len(published) == 0 {
			return nil
		}
		marked, err := q.MarkEventsPublished(ctx, MarkEventsPublishedParams{PublishedAt: o.now(), Ids: published})
		if err != nil {
			return err
		}
		if marked != int64(len(published)) {
			return fmt.Errorf("%d events were published, and %d were marked", len(published), marked)
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("drain the outbox: %w", err)
	}
	return len(published), nil
}

// envelopeOf returns the envelope that a row of the outbox holds, provided
// that the columns of the row that order it agree with the envelope.
func envelopeOf(row LockUnpublishedEventsRow) (event.Envelope, error) {
	e, err := event.Parse(row.Payload)
	if err != nil {
		return event.Envelope{}, err
	}
	switch {
	case e.ID != row.ID:
		return event.Envelope{}, fmt.Errorf("the row %s holds the event %s", row.ID, e.ID)
	case row.Subject != e.Subject:
		return event.Envelope{}, fmt.Errorf("the row %s has the subject %q, and its event %q", row.ID, row.Subject, e.Subject)
	case event.Sequence(row.Sequence) != e.Sequence:
		return event.Envelope{}, fmt.Errorf("the row %s has the sequence %d, and its event %q", row.ID, row.Sequence, e.Sequence)
	}
	return e, nil
}

// Oldest implements outbox.Source with one row of the index of the events
// that wait.
func (o *Outbox) Oldest(ctx context.Context) (time.Time, bool, error) {
	at, err := o.queries.OldestUnpublishedEvent(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("the oldest event of the outbox: %w", err)
	}
	return at, true, nil
}

// Prune implements outbox.Source.
func (o *Outbox) Prune(ctx context.Context, before time.Time) (int64, error) {
	n, err := o.queries.DeletePublishedEvents(ctx, before)
	if err != nil {
		return 0, fmt.Errorf("prune the outbox: %w", err)
	}
	return n, nil
}

// int32Of returns n as the integer of a query, or an error when it does not
// fit.
func int32Of(n int) (int32, error) {
	if n < math.MinInt32 || n > math.MaxInt32 {
		return 0, fmt.Errorf("drain the outbox: %d does not fit in an integer of a query", n)
	}
	return int32(n), nil
}
