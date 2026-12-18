//go:build integration

package event_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/adapter/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/app/apptest"
	platformevent "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres/postgrestest"
)

// now is the time at which the use case sends its mail.
var now = time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)

// handlerInTheDatabase returns the handler of Notification as the worker
// runs it: over the use case and the real database, connected as the runtime
// role of Notification, with a mailer in memory.
func handlerInTheDatabase(t *testing.T) (platformevent.Handler, *apptest.Mailer, *pgxpool.Pool) {
	t.Helper()
	pool := postgrestest.Open(t, "notification")
	mailer := &apptest.Mailer{}
	notifier := app.NewNotifier(platformpostgres.NewDB(pool), mailer, func() time.Time { return now }, slog.New(slog.DiscardHandler))
	return event.NewHandler(notifier), mailer, pool
}

const confirmedData = `{
	"reservationId": "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a",
	"roomId": "0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f",
	"startsAt": "2026-11-20T01:00:00Z",
	"endsAt": "2026-11-20T02:00:00Z",
	"attendees": 4,
	"organizerEmail": "organizer@example.com"
}`

// confirmed returns a new event ReservationConfirmed. The record of its fact
// is deleted when the test ends.
func confirmed(t *testing.T, pool *pgxpool.Pool) platformevent.Envelope {
	t.Helper()
	return fresh(t, pool, typeConfirmed)
}

// fresh returns a new event of the type, whose data holds what every type
// that Notification reads needs. The record of its fact is deleted when the
// test ends.
func fresh(t *testing.T, pool *pgxpool.Pool, eventType string) platformevent.Envelope {
	t.Helper()
	e := envelope(t, eventType, confirmedData)
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM notifications WHERE fact_id = $1", e.FactID); err != nil {
			t.Errorf("cannot delete the record of the test: %v", err)
		}
	})
	return e
}

// again returns another envelope of the fact of e, with an id of its own, as
// a publisher sends while it publishes two versions of an event.
func again(t *testing.T, e platformevent.Envelope) platformevent.Envelope {
	t.Helper()
	other, err := platformevent.New(uuid.Must(uuid.NewV7()), e.FactID, e.Source, e.Type, e.Subject, e.Sequence, e.Time, e.Data)
	if err != nil {
		t.Fatal(err)
	}
	return other
}

// record is the row of the notifications table for a fact.
type record struct {
	eventID                       uuid.UUID
	eventType, recipient, subject string
	sentAt                        time.Time
}

// records returns the rows for the fact of the event.
func records(t *testing.T, pool *pgxpool.Pool, e platformevent.Envelope) []record {
	t.Helper()
	rows, err := pool.Query(t.Context(),
		"SELECT event_id, event_type, recipient_email, subject, sent_at FROM notifications WHERE fact_id = $1", e.FactID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var found []record
	for rows.Next() {
		var r record
		if err := rows.Scan(&r.eventID, &r.eventType, &r.recipient, &r.subject, &r.sentAt); err != nil {
			t.Fatal(err)
		}
		found = append(found, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return found
}

// wantOneMail fails the test unless one mail was sent, and its fact has one
// record, of the envelope sent.
func wantOneMail(t *testing.T, mailer *apptest.Mailer, pool *pgxpool.Pool, sent platformevent.Envelope) {
	t.Helper()
	mails := mailer.Sent()
	if len(mails) != 1 {
		t.Fatalf("%d mails were sent, want 1", len(mails))
	}
	found := records(t, pool, sent)
	if len(found) != 1 {
		t.Fatalf("the fact has %d records, want 1", len(found))
	}
	want := record{eventID: sent.ID, eventType: sent.Type, recipient: mails[0].To, subject: mails[0].Subject, sentAt: now}
	if got := found[0]; got.eventID != want.eventID || got.eventType != want.eventType || got.recipient != want.recipient ||
		got.subject != want.subject || !got.sentAt.Equal(want.sentAt) {
		t.Errorf("the record is %+v, want %+v", got, want)
	}
}

func TestAnEventSendsOneMailAndRecordsIt(t *testing.T) {
	t.Parallel()
	handle, mailer, pool := handlerInTheDatabase(t)
	e := confirmed(t, pool)

	if err := handle(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	wantOneMail(t, mailer, pool, e)
	if to := mailer.Sent()[0].To; to != "organizer@example.com" {
		t.Errorf("the mail went to %q, want the organizer", to)
	}
}

// Each type of event that Notification reads sends a mail of its own, which
// says what happened to the reservation.
func TestEachTypeSendsItsOwnMail(t *testing.T) {
	t.Parallel()
	for eventType, subject := range map[string]string{
		typeConfirmed:   "Reservation confirmed: Fri, 20 Nov 2026 01:00 UTC",
		typeRescheduled: "Reservation rescheduled: Fri, 20 Nov 2026 01:00 UTC",
		typeCancelled:   "Reservation cancelled: Fri, 20 Nov 2026 01:00 UTC",
	} {
		t.Run(eventType, func(t *testing.T) {
			t.Parallel()
			handle, mailer, pool := handlerInTheDatabase(t)
			e := fresh(t, pool, eventType)
			if err := handle(t.Context(), e); err != nil {
				t.Fatal(err)
			}
			wantOneMail(t, mailer, pool, e)
			if got := mailer.Sent()[0].Subject; got != subject {
				t.Errorf("the mail of %s has the subject %q, want %q", eventType, got, subject)
			}
		})
	}
}

// Delivery is at least once: the same event again sends nothing, and neither
// does another envelope of its fact (TPL-0031).
func TestTheSameFactAgainSendsNothing(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		again func(*testing.T, platformevent.Envelope) platformevent.Envelope
	}{
		{"the same envelope", func(_ *testing.T, e platformevent.Envelope) platformevent.Envelope { return e }},
		{"another envelope of the fact", again},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			handle, mailer, pool := handlerInTheDatabase(t)
			e := confirmed(t, pool)
			for _, delivery := range []platformevent.Envelope{e, tt.again(t, e), tt.again(t, e)} {
				if err := handle(t.Context(), delivery); err != nil {
					t.Fatal(err)
				}
			}
			wantOneMail(t, mailer, pool, e)
		})
	}
}

// A mail that fails leaves no record, so the event, which comes again,
// sends it then.
func TestAFailedMailLeavesNoRecord(t *testing.T) {
	t.Parallel()
	handle, mailer, pool := handlerInTheDatabase(t)
	e := confirmed(t, pool)
	down := errors.New("the mail server is down")

	mailer.Fail(down)
	if err := handle(t.Context(), e); !errors.Is(err, down) {
		t.Fatalf("the handler = %v, want the error of the mailer", err)
	}
	if found := records(t, pool, e); len(found) != 0 {
		t.Fatalf("the failed mail left %d records, want none", len(found))
	}

	mailer.Fail(nil)
	if err := handle(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	wantOneMail(t, mailer, pool, e)
}

// DeleteMails deletes the records of the mails sent before the instant, and
// keeps the others. The times are long before those of the other tests, which
// run meanwhile in the same table.
func TestOldMailsAreDeleted(t *testing.T) {
	t.Parallel()
	pool := postgrestest.Open(t, "notification")
	db := platformpostgres.NewDB(pool)
	sentAt := func(at time.Time) platformevent.Envelope {
		t.Helper()
		e := confirmed(t, pool)
		notifier := app.NewNotifier(db, &apptest.Mailer{}, func() time.Time { return at }, slog.New(slog.DiscardHandler))
		if err := event.NewHandler(notifier)(t.Context(), e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	limit := time.Date(2001, time.January, 15, 0, 0, 0, 0, time.UTC)
	old, kept := sentAt(limit.Add(-time.Second)), sentAt(limit)

	n, err := app.NewRetention(db).DeleteMails(t.Context(), app.DeleteMailsInput{Actor: app.ProcessActor("notification"), Before: limit})
	if err != nil {
		t.Fatal(err)
	}
	if n < 1 {
		t.Errorf("DeleteMails deleted %d mails, want at least the old one", n)
	}
	if found := records(t, pool, old); len(found) != 0 {
		t.Errorf("the mail sent before the instant is still there: %+v", found)
	}
	if found := records(t, pool, kept); len(found) != 1 {
		t.Errorf("the mail sent at the instant has %d records, want 1", len(found))
	}
}

// Two deliveries of one fact at the same moment send one mail, as one
// envelope or as two: the insert of the second waits for the transaction of
// the first. The cases run one after the other, because each looks for a
// waiting insert of its own.
func TestConcurrentDeliveriesSendOneMail(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		// first is how the mail of the first delivery ends.
		first error
		// twoEnvelopes makes the second delivery another envelope of the
		// fact.
		twoEnvelopes bool
	}{
		{name: "the first delivery sends, so the second sends nothing"},
		{name: "the first delivery fails, so the second sends", first: errors.New("the mail server is down")},
		{name: "two envelopes of one fact: the first sends, so the second sends nothing", twoEnvelopes: true},
		{name: "two envelopes of one fact: the first fails, so the second sends", first: errors.New("the mail server is down"), twoEnvelopes: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			handle, mailer, pool := handlerInTheDatabase(t)
			e := confirmed(t, pool)
			second := e
			if tt.twoEnvelopes {
				second = again(t, e)
			}
			held, release := mailer.Hold()

			firstDone := make(chan error, 1)
			go func() { firstDone <- handle(t.Context(), e) }()
			// The first delivery has recorded the fact, and is sending.
			<-held
			secondDone := make(chan error, 1)
			go func() { secondDone <- handle(t.Context(), second) }()
			waitForAWaitingInsert(t, pool)
			release(tt.first)

			if err := <-firstDone; !errors.Is(err, tt.first) {
				t.Errorf("the first delivery returned %v, want %v", err, tt.first)
			}
			if err := <-secondDone; err != nil {
				t.Errorf("the second delivery returned %v, want nil", err)
			}
			sent := e
			if tt.first != nil {
				sent = second
			}
			wantOneMail(t, mailer, pool, sent)
		})
	}
}

// waitForAWaitingInsert returns when a session of the runtime role waits for
// a lock in an insert into notifications.
func waitForAWaitingInsert(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	const query = `SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND usename = current_user AND pid <> pg_backend_pid()
		AND wait_event_type = 'Lock' AND query LIKE '%INSERT INTO notifications (%'`
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var waiting int
		if err := pool.QueryRow(t.Context(), query).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the second delivery did not wait for the first within 10 seconds")
}
