//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event/eventtest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/outbox"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/outbox/outboxtest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
	eventadapter "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app/apptest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// The outbox is one queue for the whole database, so the tests of this file
// do not run in parallel: none of them runs while the tests of the store
// look at their events. The database may still hold events of others, such
// as those of a service that shares it, or of a test that runs in another
// copy of the repository. A test hands only its own events to the relay, and
// refuses the others (errNotMine), which leaves them in the outbox as they
// were.

// batch is larger than the events of others that the outbox may hold, so
// that one Drain reaches the events of the test.
const batch = 1000

// errNotMine is what a test answers for an event of others.
var errNotMine = errors.New("the event is not one of this test")

// newOutbox returns the outbox over pool, which marks events at the instant
// that now returns, and logs to the returned buffer.
func newOutbox(pool *pgxpool.Pool, now func() time.Time) (*postgres.Outbox, *syncBuffer) {
	log := &syncBuffer{}
	return postgres.NewOutbox(pool, now, slog.New(slog.NewJSONHandler(log, nil))), log
}

// syncBuffer is a log that two goroutines can write.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// mine reports whether an event is about one of the reservations.
func mine(rs ...domain.Reservation) func(event.Envelope) bool {
	subjects := map[string]bool{}
	for _, r := range rs {
		subjects[r.ID().String()] = true
	}
	return func(e event.Envelope) bool { return subjects[e.Subject] }
}

// drained is what one Drain handed to publish.
type drained struct {
	// all holds the ids of every event that Drain handed to publish, in
	// order, those of others included.
	all []uuid.UUID
	// published holds the events of the test that publish accepted.
	published []event.Envelope
}

// drain runs one Drain that publishes the events that accept selects, and
// refuses the others.
func drain(ctx context.Context, t *testing.T, o *postgres.Outbox, limit int, accept func(event.Envelope) bool) (drained, int) {
	t.Helper()
	d, n, err := tryDrain(ctx, o, limit, accept)
	if err != nil {
		t.Fatal(err)
	}
	return d, n
}

// tryDrain is drain, which returns the error of Drain.
func tryDrain(ctx context.Context, o *postgres.Outbox, limit int, accept func(event.Envelope) bool) (drained, int, error) {
	var d drained
	n, err := o.Drain(ctx, limit, func(_ context.Context, e event.Envelope) error {
		d.all = append(d.all, e.ID)
		if !accept(e) {
			return errNotMine
		}
		d.published = append(d.published, e)
		return nil
	})
	return d, n, err
}

// idsOf returns the ids of the events.
func idsOf(events []event.Envelope) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(events))
	for _, e := range events {
		out = append(out, e.ID)
	}
	return out
}

// eventIDs returns the ids of the events about the reservations that the
// outbox holds, each reservation after the other.
func eventIDs(t *testing.T, pool *pgxpool.Pool, rs ...domain.Reservation) []uuid.UUID {
	t.Helper()
	var out []uuid.UUID
	for _, r := range rs {
		for _, e := range storedEvents(t, pool, r.ID()) {
			out = append(out, e.ID)
		}
	}
	return out
}

// isPublished reports whether the outbox marks the event of the reservation
// as published. The reservation has one event.
func isPublished(t *testing.T, pool *pgxpool.Pool, r domain.Reservation) bool {
	t.Helper()
	events := storedEvents(t, pool, r.ID())
	if len(events) != 1 {
		t.Fatalf("the outbox holds %d events about the reservation %s, want 1", len(events), r.ID())
	}
	return events[0].published
}

// ascending reports whether each id is greater than the one before it.
func ascending(ids []uuid.UUID) bool {
	return slices.IsSortedFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }) &&
		len(slices.Compact(slices.Clone(ids))) == len(ids)
}

func TestDrainPublishesTheOldestEventsFirst(t *testing.T) {
	store, room, pool := newStore(t)
	o, _ := newOutbox(pool, time.Now)
	ctx := t.Context()
	first := add(t, store, room, hours(9, 10))
	second := add(t, store, room, hours(14, 15))
	third := add(t, store, room, hours(11, 12))
	all := mine(first, second, third)
	want := eventIDs(t, pool, first, second, third)
	if !ascending(want) {
		t.Fatalf("the ids of the events %v do not follow the order of the changes", want)
	}

	// Drain takes no more than its limit. Every event is refused here, so
	// none is marked.
	d, n := drain(ctx, t, o, 1, func(event.Envelope) bool { return false })
	if len(d.all) != 1 || n != 0 {
		t.Errorf("a Drain of 1 event handed %d events to publish and published %d, want 1 and 0", len(d.all), n)
	}

	// The second event is refused: it stays, and the others are marked.
	d, n = drain(ctx, t, o, batch, func(e event.Envelope) bool { return all(e) && e.Subject != second.ID().String() })
	if !ascending(d.all) {
		t.Errorf("Drain handed the events %v to publish, want them in the order of their ids", d.all)
	}
	if got, wantPublished := idsOf(d.published), []uuid.UUID{want[0], want[2]}; !slices.Equal(got, wantPublished) {
		t.Errorf("Drain published %v, want the first and the third events %v", got, wantPublished)
	}
	if n != 2 {
		t.Errorf("Drain returned %d, want the 2 events that it published", n)
	}
	for _, e := range d.published {
		eventtest.AssertMatchesContract(t, e)
	}
	if !isPublished(t, pool, first) || isPublished(t, pool, second) || !isPublished(t, pool, third) {
		t.Error("the outbox does not mark exactly the first and the third events as published")
	}

	// The refused event comes again, and nothing else of the test.
	d, n = drain(ctx, t, o, batch, all)
	if got := idsOf(d.published); !slices.Equal(got, []uuid.UUID{want[1]}) || n != 1 {
		t.Errorf("the next Drain published %v (%d), want only the refused event %s", got, n, want[1])
	}
	d, n = drain(ctx, t, o, batch, all)
	if len(d.published) != 0 || n != 0 {
		t.Errorf("a Drain after every event was published published %v (%d), want nothing", idsOf(d.published), n)
	}
	if !isPublished(t, pool, second) {
		t.Error("the outbox does not mark the second event as published")
	}
}

// Two relays drain the outbox at the same time: the first one holds its
// events inside publish while the second one runs. The second one does not
// wait for the first, and takes none of its events, so no event is published
// twice.
func TestOverlappingDrainsPublishEachEventOnce(t *testing.T) {
	store, room, pool := newStore(t)
	o, _ := newOutbox(pool, time.Now)
	var rs []domain.Reservation
	for h := 9; h < 13; h++ {
		rs = append(rs, add(t, store, room, hours(h, h+1)))
	}
	all := mine(rs...)

	held, release := make(chan struct{}), make(chan struct{})
	var first drained
	done := make(chan error, 1)
	go func() {
		var hold sync.Once
		_, err := o.Drain(t.Context(), 2, func(_ context.Context, e event.Envelope) error {
			hold.Do(func() {
				close(held)
				<-release
			})
			first.all = append(first.all, e.ID)
			if !all(e) {
				return errNotMine
			}
			first.published = append(first.published, e)
			return nil
		})
		done <- err
	}()
	select {
	case <-held:
	case err := <-done:
		t.Fatalf("the first relay returned before it took an event: %v", err)
	}
	// A second relay that waited for the locks of the first one would wait
	// forever here, because the first one goes on only after the second one
	// returns; the deadline turns that into a failure.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	second, _, secondErr := tryDrain(ctx, o, batch, all)
	cancel()
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if secondErr != nil {
		t.Fatalf("the second relay: %v", secondErr)
	}

	for _, id := range second.all {
		if slices.Contains(first.all, id) {
			t.Errorf("both relays took the event %s", id)
		}
	}
	published := append(idsOf(first.published), idsOf(second.published)...)
	slices.SortFunc(published, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	if want := eventIDs(t, pool, rs...); !slices.Equal(published, want) {
		t.Errorf("the two relays published %v, want each of the events %v once", published, want)
	}
	t.Logf("the first relay published %d events of the test, and the second one %d", len(first.published), len(second.published))
}

// envelopeAbout returns a valid envelope with the id about the subject at
// the version. Its data names the room of the test, so that the test deletes
// its row at the end.
func envelopeAbout(t *testing.T, id uuid.UUID, subject string, version int64, room domain.RoomID) event.Envelope {
	t.Helper()
	e, err := event.New(id, newUUID(t), event.Source("reservation"), "reservation.Broken.v1", subject, event.Sequence(version), at,
		map[string]string{"roomId": uuid.UUID(room).String()})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// insertRow writes a row into the outbox by hand, as a writer with a bug
// would, or a writer of before the columns subject and sequence.
func insertRow(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, subject *string, sequence *int64, payload any) {
	t.Helper()
	const insert = `INSERT INTO outbox (id, event_type, subject, sequence, payload, created_at)
		VALUES ($1, 'reservation.Broken.v1', $2, $3, $4, $5)`
	if _, err := pool.Exec(t.Context(), insert, id, subject, sequence, payload, at); err != nil {
		t.Fatal(err)
	}
}

// isMarked reports whether the outbox marks the row as published.
func isMarked(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) bool {
	t.Helper()
	var published bool
	if err := pool.QueryRow(t.Context(), "SELECT published_at IS NOT NULL FROM outbox WHERE id = $1", id).Scan(&published); err != nil {
		t.Fatal(err)
	}
	return published
}

// An event that cannot be read is a bug of the code that wrote it: it is
// logged and stays in the outbox. It holds up the later events of the
// subject in its row, as an event that the broker refused does, and the
// events of the other subjects are published. A row of before the column
// subject, whose subject is null, holds up no other event.
func TestDrainGoesOnPastAnEventThatCannotBeRead(t *testing.T) {
	store, room, pool := newStore(t)
	o, log := newOutbox(pool, time.Now)
	ctx := t.Context()
	ptr := func(s string) *string { return &s }
	seq := func(n int64) *int64 { return &n }

	// Bad rows, older than the event of the test: one that is not an
	// envelope, one that holds an envelope under another id, one whose
	// subject is not that of its envelope, and one without a subject that is
	// not an envelope either.
	broken, misplaced, mislabeled := newUUID(t).String(), newUUID(t).String(), newUUID(t).String()
	notAnEnvelope, otherID, otherSubject, oldAndBroken := newUUID(t), newUUID(t), newUUID(t), newUUID(t)
	roomOnly := fmt.Sprintf(`{"data": {"roomId": %q}}`, uuid.UUID(room))
	insertRow(t, pool, notAnEnvelope, ptr(broken), seq(1), roomOnly)
	insertRow(t, pool, otherID, ptr(misplaced), seq(1), envelopeAbout(t, newUUID(t), misplaced, 1, room))
	insertRow(t, pool, otherSubject, ptr(mislabeled), seq(1), envelopeAbout(t, otherSubject, newUUID(t).String(), 1, room))
	insertRow(t, pool, oldAndBroken, nil, nil, roomOnly)
	unreadable := []uuid.UUID{notAnEnvelope, otherID, otherSubject, oldAndBroken}
	// A valid event after the row of its subject that is not an envelope, and
	// a valid event of before the column subject.
	behind := envelopeAbout(t, newUUID(t), broken, 2, room)
	insertRow(t, pool, behind.ID, ptr(broken), seq(2), behind)
	old := envelopeAbout(t, newUUID(t), newUUID(t).String(), 1, room)
	insertRow(t, pool, old.ID, nil, nil, old)
	r := add(t, store, room, hours(10, 11))

	ours := func(e event.Envelope) bool { return mine(r)(e) || e.ID == behind.ID || e.ID == old.ID }
	d, n := drain(ctx, t, o, batch, ours)
	want := append([]uuid.UUID{old.ID}, eventIDs(t, pool, r)...)
	if got := idsOf(d.published); !slices.Equal(got, want) || n != 2 {
		t.Errorf("Drain published %v (%d), want the event of before the column and the event of the test %v", got, n, want)
	}
	for _, id := range append(slices.Clone(unreadable), behind.ID) {
		if slices.Contains(d.all, id) {
			t.Errorf("Drain handed the row %s to publish, which cannot be read or waits behind one: %v", id, d.all)
		}
		if isMarked(t, pool, id) {
			t.Errorf("the row %s is marked as published", id)
		}
	}
	for _, id := range unreadable {
		if !strings.Contains(log.String(), `"level":"ERROR","msg":"an event of the outbox cannot be read, and stays in the outbox","event_id":"`+id.String()+`"`) {
			t.Errorf("the log does not report the row %s that cannot be read:\n%s", id, log)
		}
	}
	if strings.Contains(log.String(), behind.ID.String()) {
		t.Errorf("the log reports the event %s, which is valid and waits:\n%s", behind.ID, log)
	}
}

// The relay publishes the events of one reservation in the order of their
// sequence (TPL-0031). An event that the broker refused holds up the later
// events of its reservation, and the events of the other reservations go
// on. One Drain takes one event of a reservation at most.
func TestDrainKeepsTheOrderOfAReservation(t *testing.T) {
	store, room, pool := newStore(t)
	o, _ := newOutbox(pool, time.Now)
	ctx := t.Context()

	// A reservation that is booked, rescheduled, and cancelled, and another
	// one that is booked.
	r := add(t, store, room, hours(9, 10))
	room8 := domain.Room{ID: room, Capacity: 8, Hours: domain.OpeningHours{Closes: domain.NewTimeOfDay(23, 0)}}
	moved, events, err := r.Reschedule(room8, hours(12, 13), 6, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) { return change(ctx, st, moved, events, 1) }); err != nil {
		t.Fatal(err)
	}
	cancelled, events, err := moved.Cancel(at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) { return change(ctx, st, cancelled, events, 2) }); err != nil {
		t.Fatal(err)
	}
	other := add(t, store, room, hours(15, 16))
	history, otherEvent := eventIDs(t, pool, r), eventIDs(t, pool, other)
	if len(history) != 3 || len(otherEvent) != 1 {
		t.Fatalf("the outbox holds %d and %d events of the two reservations, want 3 and 1", len(history), len(otherEvent))
	}
	all := mine(r, other)

	// The broker refuses the booking of the first reservation: its later
	// events are not even tried, and the event of the other one goes out.
	d, n := drain(ctx, t, o, batch, func(e event.Envelope) bool { return all(e) && e.ID != history[0] })
	if got := idsOf(d.published); !slices.Equal(got, otherEvent) || n != 1 {
		t.Errorf("Drain published %v (%d), want the event of the other reservation %v alone", got, n, otherEvent)
	}
	if !slices.Contains(d.all, history[0]) || slices.Contains(d.all, history[1]) || slices.Contains(d.all, history[2]) {
		t.Errorf("Drain handed %v to publish, want the first event of the reservation %s and none of its later ones", d.all, history[0])
	}

	// Then each Drain publishes the next event of the reservation, in the
	// order of the sequence, and nothing more.
	for i, id := range history {
		d, n := drain(ctx, t, o, batch, all)
		if got := idsOf(d.published); !slices.Equal(got, []uuid.UUID{id}) || n != 1 {
			t.Fatalf("Drain %d published %v (%d), want the event %d of the reservation %s alone", i+1, got, n, i+1, id)
		}
		if want := event.Sequence(int64(i + 1)); d.published[0].Sequence != want {
			t.Errorf("Drain %d published the sequence %q, want %q", i+1, d.published[0].Sequence, want)
		}
	}
	if d, n := drain(ctx, t, o, batch, all); len(d.published) != 0 || n != 0 {
		t.Errorf("a Drain after every event was published published %v (%d), want nothing", idsOf(d.published), n)
	}
}

// The sequence orders the events of a reservation, and the id only the
// events of one sequence: two tasks whose clocks differ can give a later
// change the lower id.
func TestDrainOrdersAReservationBySequenceNotById(t *testing.T) {
	_, room, pool := newStore(t)
	o, _ := newOutbox(pool, time.Now)
	subject := newUUID(t).String()
	lowerID, higherID := newUUID(t), newUUID(t)
	second, first := envelopeAbout(t, lowerID, subject, 2, room), envelopeAbout(t, higherID, subject, 1, room)
	version := func(n int64) *int64 { return &n }
	insertRow(t, pool, lowerID, &subject, version(2), second)
	insertRow(t, pool, higherID, &subject, version(1), first)
	ours := func(e event.Envelope) bool { return e.Subject == subject }

	for _, want := range []uuid.UUID{higherID, lowerID} {
		d, n := drain(t.Context(), t, o, batch, ours)
		if got := idsOf(d.published); !slices.Equal(got, []uuid.UUID{want}) || n != 1 {
			t.Fatalf("Drain published %v (%d), want %s alone", got, n, want)
		}
	}
}

// Another relay that holds the event of a reservation, and has not published
// it yet, holds up the later events of that reservation, and not the events
// of the others. When it rolls back, the event waits again, before the later
// ones; when it commits the mark, the next event goes out.
func TestAnEventThatAnotherRelayHoldsHoldsUpItsReservation(t *testing.T) {
	store, room, pool := newStore(t)
	o, _ := newOutbox(pool, time.Now)
	ctx := t.Context()
	r := add(t, store, room, hours(9, 10))
	moved, events, err := r.Reschedule(domain.Room{ID: room, Capacity: 8, Hours: domain.OpeningHours{Closes: domain.NewTimeOfDay(23, 0)}}, hours(12, 13), 6, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run(ctx, store, func(st app.Stores) (app.Version, error) { return change(ctx, st, moved, events, 1) }); err != nil {
		t.Fatal(err)
	}
	other := add(t, store, room, hours(15, 16))
	history, otherEvent := eventIDs(t, pool, r), eventIDs(t, pool, other)
	all := mine(r, other)

	// hold locks the first event as a relay does, drains the outbox, which
	// must publish want, and ends the transaction of the lock with end.
	hold := func(want []uuid.UUID, end func(pgx.Tx) error) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
		if _, err := tx.Exec(ctx, "SELECT id FROM outbox WHERE id = $1 FOR UPDATE", history[0]); err != nil {
			t.Fatal(err)
		}
		d, n := drain(ctx, t, o, batch, all)
		if got := idsOf(d.published); !slices.Equal(got, want) || n != len(want) {
			t.Errorf("while another relay holds the first event, Drain published %v (%d), want %v", got, n, want)
		}
		if slices.Contains(d.all, history[0]) || slices.Contains(d.all, history[1]) {
			t.Errorf("while another relay holds the first event, Drain handed %v to publish, want none of the reservation %v", d.all, history)
		}
		if err := end(tx); err != nil {
			t.Fatal(err)
		}
	}

	// The other relay fails, and rolls back: the first event comes next. The
	// event of the other reservation went out meanwhile.
	hold(otherEvent, func(tx pgx.Tx) error { return tx.Rollback(ctx) })
	if d, _ := drain(ctx, t, o, batch, func(event.Envelope) bool { return false }); !slices.Contains(d.all, history[0]) || slices.Contains(d.all, history[1]) {
		t.Errorf("after the other relay rolled back, Drain handed %v to publish, want the first event %s and not the second", d.all, history[0])
	}

	// The other relay publishes it, and commits the mark: the second event
	// comes next.
	hold(nil, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE outbox SET published_at = now() WHERE id = $1", history[0]); err != nil {
			return err
		}
		return tx.Commit(ctx)
	})
	if d, n := drain(ctx, t, o, batch, all); !slices.Equal(idsOf(d.published), history[1:]) || n != 1 {
		t.Errorf("after the other relay published the first event, Drain published %v (%d), want the second event %s", idsOf(d.published), n, history[1])
	}
}

func TestPruneRemovesOnlyOldPublishedEvents(t *testing.T) {
	store, room, pool := newStore(t)
	ctx := t.Context()
	old, recent, waiting := add(t, store, room, hours(9, 10)), add(t, store, room, hours(10, 11)), add(t, store, room, hours(11, 12))

	// The instants are long past, so that Prune removes no event that
	// another test or a service published.
	day1 := time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)
	day2 := day1.Add(24 * time.Hour)
	now := day1
	o, _ := newOutbox(pool, func() time.Time { return now })
	drain(ctx, t, o, batch, mine(old))
	now = day2
	drain(ctx, t, o, batch, mine(recent))

	n, err := o.Prune(ctx, day2)
	if err != nil {
		t.Fatal(err)
	}
	if n < 1 {
		t.Errorf("Prune removed %d events, want at least the old one", n)
	}
	if got := storedEvents(t, pool, old.ID()); len(got) != 0 {
		t.Errorf("the event published before the instant is still there: %+v", got)
	}
	if !isPublished(t, pool, recent) {
		t.Error("the event published at the instant is gone, or not marked")
	}
	if isPublished(t, pool, waiting) {
		t.Error("the event that waits is marked as published")
	}
}

// The whole path: a booking through the use case stores its event, and the
// relay of the platform publishes it once, as its contract says.
func TestTheRelayPublishesABooking(t *testing.T) {
	store, room, pool := newStore(t)
	ctx := t.Context()
	rooms := apptest.NewRooms(domain.Room{ID: room, Capacity: 8, Hours: domain.OpeningHours{Closes: domain.NewTimeOfDay(23, 0)}})
	newID := app.IDGeneratorFunc(func() (domain.ReservationID, error) {
		id, err := uuid.NewV7()
		return domain.ReservationID(id), err
	})
	// The booking runs in the span of its request, whose trace its event
	// carries on (TPL-0035).
	inRequest, request := telemetrytest.Start(t, "POST /reservations")
	defer request.End()
	booked, err := app.New(store, eventadapter.NewMapping(), rooms, apptest.NewClock(at.Add(-24*time.Hour)), newID).BookRoom(inRequest, app.BookRoomInput{
		Actor:          domain.PersonActor("it-organizer", "organizer@example.com", nil),
		IdempotencyKey: "relay-" + uuid.UUID(room).String(),
		Room:           room,
		Period:         hours(10, 11),
		Attendees:      3,
	})
	if err != nil {
		t.Fatal(err)
	}

	ours := mine(booked.Reservation)
	publisher := &outboxtest.Publisher{Refuse: func(e event.Envelope) bool { return !ours(e) }}
	o, _ := newOutbox(pool, time.Now)
	relay := outbox.NewRelay(o, publisher, slog.New(slog.DiscardHandler), time.Now, outbox.Config{Batch: batch})
	flush := func() {
		t.Helper()
		if _, err := relay.Flush(ctx); err != nil && !errors.Is(err, outboxtest.ErrRefused) {
			t.Fatal(err)
		}
	}
	flush()
	flush()

	var published []event.Envelope
	for _, e := range publisher.Published() {
		if ours(e) {
			published = append(published, e)
		}
	}
	if len(published) != 1 {
		t.Fatalf("the relay published %d events of the booking, want 1", len(published))
	}
	e := published[0]
	eventtest.AssertMatchesContract(t, e)
	if e.Type != typeConfirmed || e.Source != "/contexts/reservation" {
		t.Errorf("the relay published the event %s from %s, want %s from /contexts/reservation", e.Type, e.Source, typeConfirmed)
	}
	if e.Sequence != event.Sequence(int64(booked.Version)) || e.FactID == uuid.Nil || e.FactID == e.ID {
		t.Errorf("the relay published the sequence %q and the fact id %s, want %q, the version of the booking, and a fact id of its own",
			e.Sequence, e.FactID, event.Sequence(int64(booked.Version)))
	}
	// PostgreSQL keeps jsonb in a form of its own, so the data comes back
	// with the same members in another order.
	wantData := fmt.Sprintf(`{"reservationId":%q,"roomId":%q,"startsAt":"2030-06-03T10:00:00Z","endsAt":"2030-06-03T11:00:00Z","attendees":3,"organizerEmail":"organizer@example.com"}`,
		booked.Reservation.ID(), uuid.UUID(room))
	var got, want map[string]any
	if err := json.Unmarshal(e.Data, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(wantData), &want); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got, want) {
		t.Errorf("the relay published the data\n%s\nwant\n%s", e.Data, wantData)
	}
	if !isPublished(t, pool, booked.Reservation) {
		t.Error("the outbox does not mark the event as published")
	}
	traced := request.SpanContext()
	if want := "00-" + traced.TraceID().String() + "-" + traced.SpanID().String() + "-01"; e.TraceParent != want {
		t.Errorf("the relay published the traceparent %q, want %q, the span of the request that booked", e.TraceParent, want)
	}
	if spans := telemetrytest.Named(traced.TraceID(), "publish "+typeConfirmed); len(spans) != 1 || spans[0].Parent.SpanID() != traced.SpanID() {
		t.Errorf("the trace of the request has the spans of the publication %+v, want one, a child of the request", spans)
	}
}

// Oldest tells when the oldest event that waits was stored: the first by id.
// The test writes an event under an id of the first millisecond of UUID
// version 7, which no event of others comes before, and at an instant of its
// own; once the event is published, Oldest names another one, or none.
func TestOldestIsWhenTheFirstEventThatWaitsWasStored(t *testing.T) {
	_, room, pool := newStore(t)
	o, _ := newOutbox(pool, time.Now)
	ctx := t.Context()
	first := newUUID(t)
	copy(first[:6], make([]byte, 6))
	stored := at.Add(-1000 * time.Hour).Add(time.Duration(first[15]) * time.Millisecond)
	const insert = `INSERT INTO outbox (id, event_type, payload, created_at)
		VALUES ($1, 'reservation.Broken.v1', $2, $3)`
	if _, err := pool.Exec(ctx, insert, first, envelopeAbout(t, first, newUUID(t).String(), 1, room), stored); err != nil {
		t.Fatal(err)
	}

	got, waiting, err := o.Oldest(ctx)
	if err != nil || !waiting || !got.Equal(stored) {
		t.Errorf("Oldest = %v, %t, %v, want %v, true, nil", got, waiting, err, stored)
	}
	if _, n := drain(ctx, t, o, batch, func(e event.Envelope) bool { return e.ID == first }); n != 1 {
		t.Fatalf("Drain published %d events, want the event of the test", n)
	}
	got, waiting, err = o.Oldest(ctx)
	if err != nil || (waiting && got.Equal(stored)) {
		t.Errorf("Oldest = %v, %t, %v after the event was published, want another event or none", got, waiting, err)
	}
}
