//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event/eventtest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/outbox"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/outbox/outboxtest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
)

// The outbox is one queue for the whole database, so the tests of this
// package do not run in parallel. The database may still hold events of
// others, such as those of a service that shares it, or of a test that runs
// in another package or another copy of the repository. A test hands only its
// own events to the relay, and refuses the others (errNotMine), which leaves
// them in the outbox as they were.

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

// mine reports whether an event is about one of the rooms.
func mine(rooms ...app.Room) func(event.Envelope) bool {
	subjects := map[string]bool{}
	for _, r := range rooms {
		subjects[r.ID.String()] = true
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

// eventIDs returns the ids of the events about the rooms that the outbox
// holds, each room after the other.
func eventIDs(t *testing.T, pool *pgxpool.Pool, rooms ...app.Room) []uuid.UUID {
	t.Helper()
	var out []uuid.UUID
	for _, r := range rooms {
		for _, e := range storedEvents(t, pool, r.ID) {
			out = append(out, e.ID)
		}
	}
	return out
}

// isPublished reports whether the outbox marks the event of the room as
// published. A retired room has one event.
func isPublished(t *testing.T, pool *pgxpool.Pool, room app.Room) bool {
	t.Helper()
	events := storedEvents(t, pool, room.ID)
	if len(events) != 1 {
		t.Fatalf("the outbox holds %d events about the room %s, want 1", len(events), room.ID)
	}
	return events[0].published
}

// ascending reports whether each id is greater than the one before it.
func ascending(ids []uuid.UUID) bool {
	return slices.IsSortedFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }) &&
		len(slices.Compact(slices.Clone(ids))) == len(ids)
}

// retired registers and retires rooms of the given names, one after the
// other.
func (e env) retired(t *testing.T, names ...string) []app.Room {
	t.Helper()
	var rooms []app.Room
	for _, name := range names {
		rooms = append(rooms, e.retire(t, e.register(t, name)))
	}
	return rooms
}

func TestDrainPublishesTheOldestEventsFirst(t *testing.T) {
	e := newEnv(t)
	o, _ := newOutbox(e.pool, time.Now)
	ctx := t.Context()
	rooms := e.retired(t, "Aoba", "Birch", "Cedar")
	first, second, third := rooms[0], rooms[1], rooms[2]
	all := mine(rooms...)
	want := eventIDs(t, e.pool, rooms...)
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
	d, n = drain(ctx, t, o, batch, func(ev event.Envelope) bool { return all(ev) && ev.Subject != second.ID.String() })
	if !ascending(d.all) {
		t.Errorf("Drain handed the events %v to publish, want them in the order of their ids", d.all)
	}
	if got, wantPublished := idsOf(d.published), []uuid.UUID{want[0], want[2]}; !slices.Equal(got, wantPublished) {
		t.Errorf("Drain published %v, want the first and the third events %v", got, wantPublished)
	}
	if n != 2 {
		t.Errorf("Drain returned %d, want the 2 events that it published", n)
	}
	for _, ev := range d.published {
		eventtest.AssertMatchesContract(t, ev)
	}
	if !isPublished(t, e.pool, first) || isPublished(t, e.pool, second) || !isPublished(t, e.pool, third) {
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
	if !isPublished(t, e.pool, second) {
		t.Error("the outbox does not mark the second event as published")
	}
}

// Two relays drain the outbox at the same time: the first one holds its
// events inside publish while the second one runs. The second one does not
// wait for the first, and takes none of its events, so no event is published
// twice.
func TestOverlappingDrainsPublishEachEventOnce(t *testing.T) {
	e := newEnv(t)
	o, _ := newOutbox(e.pool, time.Now)
	rooms := e.retired(t, "Aoba", "Birch", "Cedar", "Dogwood")
	all := mine(rooms...)

	held, release := make(chan struct{}), make(chan struct{})
	var first drained
	done := make(chan error, 1)
	go func() {
		var hold sync.Once
		_, err := o.Drain(t.Context(), 2, func(_ context.Context, ev event.Envelope) error {
			hold.Do(func() {
				close(held)
				<-release
			})
			first.all = append(first.all, ev.ID)
			if !all(ev) {
				return errNotMine
			}
			first.published = append(first.published, ev)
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
	if want := eventIDs(t, e.pool, rooms...); !slices.Equal(published, want) {
		t.Errorf("the two relays published %v, want each of the events %v once", published, want)
	}
}

// envelopeAbout returns a valid envelope with the id about the subject at
// the version. Its data names the marker of the test, so that the test
// deletes its row at the end.
func (e env) envelopeAbout(t *testing.T, id uuid.UUID, subject string, version int64) event.Envelope {
	t.Helper()
	ev, err := event.New(id, newUUID(t), event.Source("facility"), "facility.Broken.v1", subject, event.Sequence(version), at,
		map[string]string{"roomId": e.marker.String()})
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// insertRow writes a row into the outbox by hand, as a writer with a bug
// would.
func insertRow(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, subject string, sequence int64, payload any) {
	t.Helper()
	const insert = `INSERT INTO outbox (id, event_type, subject, sequence, payload, created_at)
		VALUES ($1, 'facility.Broken.v1', $2, $3, $4, $5)`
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
// events of the other subjects are published.
func TestDrainGoesOnPastAnEventThatCannotBeRead(t *testing.T) {
	e := newEnv(t)
	o, log := newOutbox(e.pool, time.Now)
	ctx := t.Context()

	// Bad rows, older than the event of the test: one that is not an
	// envelope, one that holds an envelope under another id, one whose
	// subject is not that of its envelope, and one whose sequence is not.
	broken, misplaced, mislabeled, misnumbered := newUUID(t).String(), newUUID(t).String(), newUUID(t).String(), newUUID(t).String()
	notAnEnvelope, otherID, otherSubject, otherSequence := newUUID(t), newUUID(t), newUUID(t), newUUID(t)
	markerOnly := fmt.Sprintf(`{"data": {"roomId": %q}}`, e.marker)
	insertRow(t, e.pool, notAnEnvelope, broken, 1, markerOnly)
	insertRow(t, e.pool, otherID, misplaced, 1, e.envelopeAbout(t, newUUID(t), misplaced, 1))
	insertRow(t, e.pool, otherSubject, mislabeled, 1, e.envelopeAbout(t, otherSubject, newUUID(t).String(), 1))
	insertRow(t, e.pool, otherSequence, misnumbered, 1, e.envelopeAbout(t, otherSequence, misnumbered, 2))
	unreadable := []uuid.UUID{notAnEnvelope, otherID, otherSubject, otherSequence}
	// A valid event after the row of its subject that is not an envelope.
	behind := e.envelopeAbout(t, newUUID(t), broken, 2)
	insertRow(t, e.pool, behind.ID, broken, 2, behind)
	room := e.retired(t, "Aoba")[0]

	ours := func(ev event.Envelope) bool { return mine(room)(ev) || ev.ID == behind.ID }
	d, n := drain(ctx, t, o, batch, ours)
	if got, want := idsOf(d.published), eventIDs(t, e.pool, room); !slices.Equal(got, want) || n != 1 {
		t.Errorf("Drain published %v (%d), want the event of the test %v", got, n, want)
	}
	for _, id := range append(slices.Clone(unreadable), behind.ID) {
		if slices.Contains(d.all, id) {
			t.Errorf("Drain handed the row %s to publish, which cannot be read or waits behind one: %v", id, d.all)
		}
		if isMarked(t, e.pool, id) {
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

// The relay publishes the events of one room in the order of their sequence,
// and the id orders only the events of one sequence: two tasks whose clocks
// differ can give a later change the lower id (TPL-0031). An event that the
// broker refused holds up the later events of its room, and the events of
// the other rooms go on. One Drain takes one event of a room at most. A room
// has one event of its own, its retirement, so the test writes the events of
// one subject by hand.
func TestDrainKeepsTheOrderOfARoom(t *testing.T) {
	e := newEnv(t)
	o, _ := newOutbox(e.pool, time.Now)
	ctx := t.Context()
	subject := newUUID(t).String()
	lowerID, middleID, higherID := newUUID(t), newUUID(t), newUUID(t)
	insertRow(t, e.pool, lowerID, subject, 3, e.envelopeAbout(t, lowerID, subject, 3))
	insertRow(t, e.pool, middleID, subject, 2, e.envelopeAbout(t, middleID, subject, 2))
	insertRow(t, e.pool, higherID, subject, 1, e.envelopeAbout(t, higherID, subject, 1))
	history := []uuid.UUID{higherID, middleID, lowerID}
	other := e.retired(t, "Aoba")[0]
	otherEvent := eventIDs(t, e.pool, other)
	all := func(ev event.Envelope) bool { return ev.Subject == subject || mine(other)(ev) }

	// The broker refuses the first event of the subject: its later events
	// are not even tried, and the event of the other room goes out.
	d, n := drain(ctx, t, o, batch, func(ev event.Envelope) bool { return all(ev) && ev.ID != history[0] })
	if got := idsOf(d.published); !slices.Equal(got, otherEvent) || n != 1 {
		t.Errorf("Drain published %v (%d), want the event of the other room %v alone", got, n, otherEvent)
	}
	if !slices.Contains(d.all, history[0]) || slices.Contains(d.all, history[1]) || slices.Contains(d.all, history[2]) {
		t.Errorf("Drain handed %v to publish, want the first event of the subject %s and none of its later ones", d.all, history[0])
	}

	// Then each Drain publishes the next event of the subject, in the order
	// of the sequence, and nothing more.
	for i, id := range history {
		d, n := drain(ctx, t, o, batch, all)
		if got := idsOf(d.published); !slices.Equal(got, []uuid.UUID{id}) || n != 1 {
			t.Fatalf("Drain %d published %v (%d), want the event %d of the subject, %s, alone", i+1, got, n, i+1, id)
		}
	}
	if d, n := drain(ctx, t, o, batch, all); len(d.published) != 0 || n != 0 {
		t.Errorf("a Drain after every event was published published %v (%d), want nothing", idsOf(d.published), n)
	}
}

// Another relay that holds the event of a subject, and has not published it
// yet, holds up the later events of that subject, and not the events of the
// others. When it rolls back, the event waits again, before the later ones;
// when it commits the mark, the next event goes out.
func TestAnEventThatAnotherRelayHoldsHoldsUpItsSubject(t *testing.T) {
	e := newEnv(t)
	o, _ := newOutbox(e.pool, time.Now)
	ctx := t.Context()
	subject := newUUID(t).String()
	history := []uuid.UUID{newUUID(t), newUUID(t)}
	for i, id := range history {
		insertRow(t, e.pool, id, subject, int64(i+1), e.envelopeAbout(t, id, subject, int64(i+1)))
	}
	other := e.retired(t, "Aoba")[0]
	otherEvent := eventIDs(t, e.pool, other)
	all := func(ev event.Envelope) bool { return ev.Subject == subject || mine(other)(ev) }

	// hold locks the first event as a relay does, drains the outbox, which
	// must publish want, and ends the transaction of the lock with end.
	hold := func(want []uuid.UUID, end func(pgx.Tx) error) {
		t.Helper()
		tx, err := e.pool.Begin(ctx)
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
			t.Errorf("while another relay holds the first event, Drain handed %v to publish, want none of the subject %v", d.all, history)
		}
		if err := end(tx); err != nil {
			t.Fatal(err)
		}
	}

	// The other relay fails, and rolls back: the first event comes next. The
	// event of the other room went out meanwhile.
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
	e := newEnv(t)
	ctx := t.Context()
	rooms := e.retired(t, "Aoba", "Birch", "Cedar")
	old, recent, waiting := rooms[0], rooms[1], rooms[2]

	// The instants are long past, so that Prune removes no event that
	// another test or a service published.
	day1 := time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)
	day2 := day1.Add(24 * time.Hour)
	now := day1
	o, _ := newOutbox(e.pool, func() time.Time { return now })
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
	if got := storedEvents(t, e.pool, old.ID); len(got) != 0 {
		t.Errorf("the event published before the instant is still there: %+v", got)
	}
	if !isPublished(t, e.pool, recent) {
		t.Error("the event published at the instant is gone, or not marked")
	}
	if isPublished(t, e.pool, waiting) {
		t.Error("the event that waits is marked as published")
	}
}

// The whole path: a retirement through the use case stores its event, and
// the relay of the platform publishes it once, as its contract says, in the
// trace of the request that retired the room.
func TestTheRelayPublishesARetirement(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	room := e.register(t, "Aoba")
	inRequest, request := telemetrytest.Start(t, "POST /rooms/{roomId}/retirement")
	defer request.End()
	retired, err := e.rooms.RetireRoom(inRequest, app.RetireRoomInput{Actor: staff, Room: room.ID})
	if err != nil {
		t.Fatal(err)
	}

	ours := mine(retired)
	publisher := &outboxtest.Publisher{Refuse: func(ev event.Envelope) bool { return !ours(ev) }}
	o, _ := newOutbox(e.pool, time.Now)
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
	for _, ev := range publisher.Published() {
		if ours(ev) {
			published = append(published, ev)
		}
	}
	if len(published) != 1 {
		t.Fatalf("the relay published %d events of the retirement, want 1", len(published))
	}
	got := published[0]
	eventtest.AssertMatchesContract(t, got)
	if got.Type != typeRetired || got.Source != "/contexts/facility" || got.Sequence != "0000000000000000002" ||
		got.FactID == uuid.Nil || got.FactID == got.ID {
		t.Errorf("the relay published %+v, want %s from /contexts/facility, at version 2, with a fact id of its own", got, typeRetired)
	}
	if want := fmt.Sprintf(`{"roomId": %q, "retiredAt": "2030-06-03T09:00:00Z"}`, room.ID); string(got.Data) != want {
		t.Errorf("the relay published the data\n%s\nwant\n%s", got.Data, want)
	}
	if !isPublished(t, e.pool, retired) {
		t.Error("the outbox does not mark the event as published")
	}
	traced := request.SpanContext()
	if want := "00-" + traced.TraceID().String() + "-" + traced.SpanID().String() + "-01"; got.TraceParent != want {
		t.Errorf("the relay published the traceparent %q, want %q, the span of the request that retired the room", got.TraceParent, want)
	}
	if spans := telemetrytest.Named(traced.TraceID(), "publish "+typeRetired); len(spans) != 1 || spans[0].Parent.SpanID() != traced.SpanID() {
		t.Errorf("the trace of the request has the spans of the publication %+v, want one, a child of the request", spans)
	}
}

// Oldest tells when the oldest event that waits was stored: the first by id.
// The test writes an event under an id of the first millisecond of UUID
// version 7, which no event of others comes before, and at an instant of its
// own; once the event is published, Oldest names another one, or none.
func TestOldestIsWhenTheFirstEventThatWaitsWasStored(t *testing.T) {
	e := newEnv(t)
	o, _ := newOutbox(e.pool, time.Now)
	ctx := t.Context()
	first := newUUID(t)
	copy(first[:6], make([]byte, 6))
	stored := at.Add(-1000 * time.Hour).Add(time.Duration(first[15]) * time.Millisecond)
	const insert = `INSERT INTO outbox (id, event_type, subject, sequence, payload, created_at)
		VALUES ($1, 'facility.Broken.v1', $2, 1, $3, $4)`
	subject := newUUID(t).String()
	if _, err := e.pool.Exec(ctx, insert, first, subject, e.envelopeAbout(t, first, subject, 1), stored); err != nil {
		t.Fatal(err)
	}

	got, waiting, err := o.Oldest(ctx)
	if err != nil || !waiting || !got.Equal(stored) {
		t.Errorf("Oldest = %v, %t, %v, want %v, true, nil", got, waiting, err, stored)
	}
	if _, n := drain(ctx, t, o, batch, func(ev event.Envelope) bool { return ev.ID == first }); n != 1 {
		t.Fatalf("Drain published %d events, want the event of the test", n)
	}
	got, waiting, err = o.Oldest(ctx)
	if err != nil || (waiting && got.Equal(stored)) {
		t.Errorf("Oldest = %v, %t, %v after the event was published, want another event or none", got, waiting, err)
	}
}
