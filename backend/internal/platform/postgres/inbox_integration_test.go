//go:build integration

package postgres_test

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres/postgrestest"
)

// inbox is the inbox of a consumer of the tests, in a scratch schema: the
// table inbox, unique on the fact id, as a context declares it in its
// schema.sql, and the table effects, into which a consumer whose effect is
// inside the database writes its effect.
type inbox struct {
	db   *postgres.DB
	pool *pgxpool.Pool
	// marker is a comment in the insert of the record, by which the test
	// finds that insert in pg_stat_activity among those of other tests.
	marker string
	// records counts the calls of record.
	records atomic.Int32
}

func newInbox(t *testing.T) *inbox {
	t.Helper()
	pool := postgrestest.Scratch(t)
	for _, statement := range []string{
		"CREATE TABLE inbox (fact_id uuid PRIMARY KEY, event_id uuid NOT NULL, event_type text NOT NULL)",
		"CREATE TABLE effects (fact_id uuid NOT NULL, event_id uuid NOT NULL)",
	} {
		if _, err := pool.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	return &inbox{db: postgres.NewDB(pool), pool: pool, marker: "inbox-test-" + strings.ToLower(rand.Text())}
}

// record records the fact as a context does with its generated queries.
func (i *inbox) record(ctx context.Context, tx pgx.Tx, f event.Fact) (bool, error) {
	i.records.Add(1)
	tag, err := tx.Exec(ctx, "/* "+i.marker+" */ INSERT INTO inbox (fact_id, event_id, event_type) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING",
		f.ID, f.EventID, f.EventType)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// effect is the work of a consumer whose effect is inside the database.
func effect(ctx context.Context, tx pgx.Tx, f event.Fact) error {
	_, err := tx.Exec(ctx, "INSERT INTO effects (fact_id, event_id) VALUES ($1, $2)", f.ID, f.EventID)
	return err
}

// stored returns the ids of the envelopes that the table holds, in the order
// of their insertion.
func (i *inbox) stored(t *testing.T, table string) []uuid.UUID {
	t.Helper()
	rows, err := i.pool.Query(t.Context(), "SELECT event_id FROM "+pgx.Identifier{table}.Sanitize()+" ORDER BY ctid")
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// waitForAWaitingRecord returns when an insert of the record waits for a
// lock: the record of a second delivery waits for the transaction of the
// first.
func (i *inbox) waitForAWaitingRecord(t *testing.T) {
	t.Helper()
	const query = `SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid()
		AND wait_event_type = 'Lock' AND query LIKE '%' || $1 || '%'`
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var waiting int
		if err := i.pool.QueryRow(t.Context(), query, i.marker).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the second delivery did not wait for the first within 10 seconds")
}

// envelopes returns n envelopes of one fact, each with an id of its own, as
// the versions of an event: the type of the first is version 1, of the second
// version 2, and so on.
func envelopes(t *testing.T, n int) []event.Envelope {
	t.Helper()
	fact := uuid.Must(uuid.NewV7())
	made := make([]event.Envelope, n)
	for i := range made {
		e, err := event.New(uuid.Must(uuid.NewV7()), fact, event.Source("publisher"), event.Type("publisher", "ThingHappened", i+1),
			"thing-1", event.Sequence(1), time.Now(), map[string]int{})
		if err != nil {
			t.Fatal(err)
		}
		made[i] = e
	}
	return made
}

// handle hands the fact of e to HandleFact, with effect as its work.
func (i *inbox) handle(ctx context.Context, e event.Envelope, work func(pgx.Tx) error) (bool, error) {
	return postgres.HandleFact(ctx, i.db, tx, i.record, e.Fact(), work)
}

// One fact, delivered twice as one envelope and once as another version of
// its event, has its effect once, inside the database.
func TestHandleFactHasTheEffectOfAFactOnce(t *testing.T) {
	t.Parallel()
	in := newInbox(t)
	ctx := t.Context()
	versions := envelopes(t, 2)
	deliveries := []event.Envelope{versions[0], versions[0], versions[1]}
	for n, e := range deliveries {
		handled, err := in.handle(ctx, e, func(tx pgx.Tx) error { return effect(ctx, tx, e.Fact()) })
		if err != nil {
			t.Fatal(err)
		}
		if want := n == 0; handled != want {
			t.Errorf("delivery %d: HandleFact = %t, want %t", n+1, handled, want)
		}
	}
	first := []uuid.UUID{versions[0].ID}
	if got := in.stored(t, "effects"); !slices.Equal(got, first) {
		t.Errorf("the effects are those of %v, want one, of the first delivery %v", got, first)
	}
	if got := in.stored(t, "inbox"); !slices.Equal(got, first) {
		t.Errorf("the inbox holds %v, want the first delivery %v", got, first)
	}
}

// The record and the work are one transaction: when the work fails, the
// fact is not recorded, and the next delivery has the effect. After a
// conflict, Run runs the function again, record included.
func TestHandleFactRecordsTheFactWithTheWork(t *testing.T) {
	t.Parallel()
	in := newInbox(t)
	ctx := t.Context()
	e := envelopes(t, 1)[0]

	errBusiness := errors.New("a rule refuses the work")
	handled, err := in.handle(ctx, e, func(tx pgx.Tx) error {
		if err := effect(ctx, tx, e.Fact()); err != nil {
			return err
		}
		return errBusiness
	})
	if !errors.Is(err, errBusiness) || handled {
		t.Fatalf("HandleFact = %t, %v, want false and the error of the work", handled, err)
	}
	if got := in.stored(t, "inbox"); len(got) != 0 {
		t.Fatalf("the failed work left the record %v, want none", got)
	}

	tries := 0
	handled, err = in.handle(ctx, e, func(tx pgx.Tx) error {
		tries++
		if err := effect(ctx, tx, e.Fact()); err != nil {
			return err
		}
		if tries == 1 {
			return postgres.ErrConflict
		}
		return nil
	})
	if err != nil || !handled || tries != 2 || in.records.Load() != 3 {
		t.Errorf("HandleFact = %t, %v after %d tries and %d records in all, want true, nil after 2 tries and 3 records",
			handled, err, tries, in.records.Load())
	}
	if got := in.stored(t, "effects"); len(got) != 1 {
		t.Errorf("the effects are %v, want one", got)
	}
}

// Two deliveries of one fact at the same moment, as one envelope or as two
// versions, have one effect: the record of the second waits for the
// transaction of the first, and finds the fact after its commit. After its
// rollback, the second has the effect.
func TestHandleFactAtTheSameMoment(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		versions int
		first    error
	}{
		{"one envelope, and the first delivery commits", 1, nil},
		{"two versions, and the first delivery commits", 2, nil},
		{"two versions, and the first delivery fails", 2, errors.New("the work of the first delivery fails")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := newInbox(t)
			ctx := withTimeout(t)
			versions := envelopes(t, tt.versions)
			first, second := versions[0], versions[len(versions)-1]
			held, release := make(chan struct{}), make(chan struct{})
			// The first delivery waits for release; a test that fails early
			// releases it before the pool closes.
			let := sync.OnceFunc(func() { close(release) })
			t.Cleanup(let)

			firstDone := make(chan error, 1)
			go func() {
				_, err := in.handle(ctx, first, func(tx pgx.Tx) error {
					if err := effect(ctx, tx, first.Fact()); err != nil {
						return err
					}
					close(held)
					<-release
					return tt.first
				})
				firstDone <- err
			}()
			<-held
			secondDone := make(chan error, 1)
			var secondHandled bool
			go func() {
				var err error
				secondHandled, err = in.handle(ctx, second, func(tx pgx.Tx) error { return effect(ctx, tx, second.Fact()) })
				secondDone <- err
			}()
			in.waitForAWaitingRecord(t)
			let()

			if err := <-firstDone; !errors.Is(err, tt.first) {
				t.Errorf("the first delivery returned %v, want %v", err, tt.first)
			}
			if err := <-secondDone; err != nil {
				t.Errorf("the second delivery returned %v, want nil", err)
			}
			want := first.ID
			if tt.first != nil {
				want = second.ID
			}
			if secondHandled != (tt.first != nil) {
				t.Errorf("the second delivery reports %t, want %t", secondHandled, tt.first != nil)
			}
			if got := in.stored(t, "effects"); !slices.Equal(got, []uuid.UUID{want}) {
				t.Errorf("the effects are those of %v, want one, of %s", got, want)
			}
		})
	}
}

// acts counts the effects of a consumer whose effect is outside the
// database, such as a mail, by the id of the envelope.
type acts struct {
	done []uuid.UUID
	n    atomic.Int32
}

func (a *acts) act(e event.Envelope, err error) func(context.Context) error {
	return func(context.Context) error {
		a.n.Add(1)
		if err != nil {
			return err
		}
		a.done = append(a.done, e.ID)
		return nil
	}
}

// One fact, delivered twice as one envelope and once as another version of
// its event, has its effect outside the database once.
func TestActOnFactActsOnAFactOnce(t *testing.T) {
	t.Parallel()
	in := newInbox(t)
	ctx := t.Context()
	versions := envelopes(t, 2)
	var a acts
	for n, e := range []event.Envelope{versions[0], versions[0], versions[1]} {
		acted, err := postgres.ActOnFact(ctx, in.db, tx, in.record, e.Fact(), a.act(e, nil))
		if err != nil {
			t.Fatal(err)
		}
		if want := n == 0; acted != want {
			t.Errorf("delivery %d: ActOnFact = %t, want %t", n+1, acted, want)
		}
	}
	first := []uuid.UUID{versions[0].ID}
	if !slices.Equal(a.done, first) {
		t.Errorf("the effects are those of %v, want one, of the first delivery %v", a.done, first)
	}
	if got := in.stored(t, "inbox"); !slices.Equal(got, first) {
		t.Errorf("the inbox holds %v, want the first delivery %v", got, first)
	}
}

// When the effect fails, the record rolls back and the error comes back, so
// that the event comes again; the next delivery acts. A conflict in the
// record is returned as well, and nothing runs again: a new try could act
// twice.
func TestActOnFactRunsOnce(t *testing.T) {
	t.Parallel()
	in := newInbox(t)
	ctx := t.Context()
	e := envelopes(t, 1)[0]
	var a acts

	down := errors.New("the mail server is down")
	acted, err := postgres.ActOnFact(ctx, in.db, tx, in.record, e.Fact(), a.act(e, down))
	if !errors.Is(err, down) || acted || a.n.Load() != 1 {
		t.Fatalf("ActOnFact = %t, %v after %d acts, want false and the error of the act after 1", acted, err, a.n.Load())
	}
	if got := in.stored(t, "inbox"); len(got) != 0 {
		t.Fatalf("the failed act left the record %v, want none", got)
	}

	conflicting := func(context.Context, pgx.Tx, event.Fact) (bool, error) {
		in.records.Add(1)
		return false, postgres.ErrConflict
	}
	before := in.records.Load()
	acted, err = postgres.ActOnFact(ctx, in.db, tx, conflicting, e.Fact(), a.act(e, nil))
	if !errors.Is(err, postgres.ErrConflict) || acted || in.records.Load() != before+1 || a.n.Load() != 1 {
		t.Errorf("ActOnFact = %t, %v after %d records and %d acts, want false and the conflict after 1 record and no act",
			acted, err, in.records.Load()-before, a.n.Load()-1)
	}

	if acted, err := postgres.ActOnFact(ctx, in.db, tx, in.record, e.Fact(), a.act(e, nil)); err != nil || !acted {
		t.Fatalf("the next delivery: ActOnFact = %t, %v, want true, nil", acted, err)
	}
	if got := in.stored(t, "inbox"); !slices.Equal(got, []uuid.UUID{e.ID}) {
		t.Errorf("the inbox holds %v, want %s", got, e.ID)
	}
}

// Once the effect has happened, the record commits even when the context of
// the event ends: losing it would let the effect happen twice.
func TestActOnFactCommitsAfterTheContextEnds(t *testing.T) {
	t.Parallel()
	in := newInbox(t)
	e := envelopes(t, 1)[0]
	ctx, cancel := context.WithCancel(t.Context())
	acted, err := postgres.ActOnFact(ctx, in.db, tx, in.record, e.Fact(), func(context.Context) error {
		cancel()
		return nil
	})
	if err != nil || !acted {
		t.Fatalf("ActOnFact = %t, %v, want true, nil", acted, err)
	}
	if got := in.stored(t, "inbox"); !slices.Equal(got, []uuid.UUID{e.ID}) {
		t.Errorf("the inbox holds %v, want %s", got, e.ID)
	}
}

// Two deliveries of one fact at the same moment, as one envelope or as two
// versions, act once: the record of the second waits for the transaction of
// the first. When the act of the first fails, the second acts.
func TestActOnFactAtTheSameMoment(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		versions int
		first    error
	}{
		{"one envelope, and the first delivery acts", 1, nil},
		{"two versions, and the first delivery acts", 2, nil},
		{"two versions, and the act of the first delivery fails", 2, errors.New("the mail server is down")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := newInbox(t)
			ctx := withTimeout(t)
			versions := envelopes(t, tt.versions)
			first, second := versions[0], versions[len(versions)-1]
			held, release := make(chan struct{}), make(chan struct{})
			// The first delivery waits for release; a test that fails early
			// releases it before the pool closes.
			let := sync.OnceFunc(func() { close(release) })
			t.Cleanup(let)
			var effects atomic.Int32

			firstDone := make(chan error, 1)
			go func() {
				_, err := postgres.ActOnFact(ctx, in.db, tx, in.record, first.Fact(), func(context.Context) error {
					close(held)
					<-release
					if tt.first == nil {
						effects.Add(1)
					}
					return tt.first
				})
				firstDone <- err
			}()
			<-held
			secondDone := make(chan error, 1)
			go func() {
				_, err := postgres.ActOnFact(ctx, in.db, tx, in.record, second.Fact(), func(context.Context) error {
					effects.Add(1)
					return nil
				})
				secondDone <- err
			}()
			in.waitForAWaitingRecord(t)
			let()

			if err := <-firstDone; !errors.Is(err, tt.first) {
				t.Errorf("the first delivery returned %v, want %v", err, tt.first)
			}
			if err := <-secondDone; err != nil {
				t.Errorf("the second delivery returned %v, want nil", err)
			}
			if n := effects.Load(); n != 1 {
				t.Errorf("the deliveries acted %d times, want once", n)
			}
			want := first.ID
			if tt.first != nil {
				want = second.ID
			}
			if got := in.stored(t, "inbox"); !slices.Equal(got, []uuid.UUID{want}) {
				t.Errorf("the inbox holds %v, want %s", got, want)
			}
		})
	}
}
