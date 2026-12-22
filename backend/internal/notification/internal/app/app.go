// Package app holds the use cases of the Notification context: they send the
// organizer of a reservation a mail when the reservation is confirmed, when
// it is rescheduled, when it is cancelled, and when it starts soon.
//
// Notification is a supporting subdomain: it has one rule, send the mail of
// each fact once. So its use cases are transaction scripts that call the
// generated queries directly, and the context has no domain layer
// (TPL-0003). The handler in adapter/event reads the events of Reservation,
// and calls the use cases in the words of this package: app does not read the
// data of another context (TPL-0031).
package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/adapter/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
)

// Notifier sends the organizer of a reservation a mail for each fact that
// Notification learns about the reservation, one mail however often and in
// whichever version the event of the fact is delivered.
type Notifier struct {
	db     *platformpostgres.DB
	mailer Mailer
	now    func() time.Time
	logger *slog.Logger
}

// NewNotifier returns the use cases. db connects as the runtime role of
// Notification, and now gives the current time.
func NewNotifier(db *platformpostgres.DB, mailer Mailer, now func() time.Time, logger *slog.Logger) *Notifier {
	return &Notifier{db: db, mailer: mailer, now: now, logger: logger}
}

// NotifyConfirmationInput is what NotifyConfirmation needs.
type NotifyConfirmationInput struct {
	// Actor is who notifies: the process of Notification.
	Actor Actor
	// Fact is the fact that the event reports, which sends its mail once.
	Fact         event.Fact
	Confirmation Confirmation
}

// NotifyConfirmation sends the organizer the mail that the reservation is
// confirmed, unless the mail of the fact was sent before. It returns an error
// when the mail or the database fails: the event then comes again.
func (n *Notifier) NotifyConfirmation(ctx context.Context, in NotifyConfirmationInput) error {
	return n.notify(ctx, in.Fact, confirmedMail(in.Confirmation))
}

// NotifyReschedulingInput is what NotifyRescheduling needs.
type NotifyReschedulingInput struct {
	// Actor is who notifies: the process of Notification.
	Actor Actor
	// Fact is the fact that the event reports, which sends its mail once.
	Fact         event.Fact
	Rescheduling Rescheduling
}

// NotifyRescheduling sends the organizer the mail that the reservation was
// rescheduled, with its new period and attendees, unless the mail of the fact
// was sent before. It returns an error when the mail or the database fails:
// the event then comes again.
func (n *Notifier) NotifyRescheduling(ctx context.Context, in NotifyReschedulingInput) error {
	return n.notify(ctx, in.Fact, rescheduledMail(in.Rescheduling))
}

// NotifyCancellationInput is what NotifyCancellation needs.
type NotifyCancellationInput struct {
	// Actor is who notifies: the process of Notification.
	Actor Actor
	// Fact is the fact that the event reports, which sends its mail once.
	Fact         event.Fact
	Cancellation Cancellation
}

// NotifyCancellation sends the organizer the mail that the reservation is
// cancelled, unless the mail of the fact was sent before. It returns an error
// when the mail or the database fails: the event then comes again.
func (n *Notifier) NotifyCancellation(ctx context.Context, in NotifyCancellationInput) error {
	return n.notify(ctx, in.Fact, cancelledMail(in.Cancellation))
}

// NotifyReminderInput is what NotifyReminder needs.
type NotifyReminderInput struct {
	// Actor is who notifies: the process of Notification.
	Actor Actor
	// Fact is the fact that the event reports, which sends its mail once.
	Fact     event.Fact
	Reminder Reminder
}

// NotifyReminder sends the organizer the mail that the reservation starts
// soon, when and in which room, unless the mail of the fact was sent before.
// Reservation reports each start of a reservation once, so a reservation
// that was rescheduled since its reminder gets a mail for its new start. It
// returns an error when the mail or the database fails: the event then comes
// again.
func (n *Notifier) NotifyReminder(ctx context.Context, in NotifyReminderInput) error {
	return n.notify(ctx, in.Fact, reminderMail(in.Reminder))
}

// notify sends m once for the fact, through the inbox of Notification, the
// table notifications (TPL-0031): it records the mail, sends it, and commits,
// in one transaction that never runs twice (platformpostgres.ActOnFact). A
// second delivery of the fact finds the record, also one that comes while
// the first sends: its record waits for the transaction of the first. When
// the mail fails, the record rolls back.
func (n *Notifier) notify(ctx context.Context, fact event.Fact, m Message) error {
	record := func(ctx context.Context, q *postgres.Queries, f event.Fact) (bool, error) {
		rows, err := q.RecordNotification(ctx, postgres.RecordNotificationParams{
			FactID:         f.ID,
			EventID:        f.EventID,
			EventType:      f.EventType,
			RecipientEmail: m.To,
			Subject:        m.Subject,
			SentAt:         n.now(),
		})
		return rows == 1, err
	}
	send := func(ctx context.Context) error {
		if err := n.mailer.Send(ctx, m); err != nil {
			return fmt.Errorf("send the mail: %w", err)
		}
		return nil
	}
	sent, err := platformpostgres.ActOnFact(ctx, n.db, queries, record, fact, send)
	attrs := []any{
		slog.String(logging.FactIDKey, fact.ID.String()),
		slog.String(logging.EventIDKey, fact.EventID.String()),
		slog.String(logging.EventTypeKey, fact.EventType),
	}
	if err != nil {
		return fmt.Errorf("notification: fact %s of the event %s: %w", fact.ID, fact.EventID, err)
	}
	if sent {
		n.logger.InfoContext(ctx, "a mail was sent", attrs...)
	} else {
		n.logger.InfoContext(ctx, "the mail of the fact was sent before, so none was sent again", attrs...)
	}
	return nil
}

// Retention deletes what Notification may no longer keep: the records of
// the mails that it sent, with the addresses that they went to. The worker
// runs it while it runs (platform/retention).
type Retention struct {
	db *platformpostgres.DB
}

// NewRetention returns the use case. db connects as the runtime role of
// Notification.
func NewRetention(db *platformpostgres.DB) *Retention {
	return &Retention{db: db}
}

// DeleteMailsInput is what DeleteMails needs.
type DeleteMailsInput struct {
	// Actor is who deletes the mails: the process of Notification.
	Actor Actor
	// Before is the instant before which the mails were sent.
	Before time.Time
}

// DeleteMails deletes the records of the mails that were sent before the
// instant, with the addresses that they went to, and returns their number. An
// event of a fact whose record is gone sends its mail again, so a record must
// stay for at least as long as the queues keep a message.
func (r *Retention) DeleteMails(ctx context.Context, in DeleteMailsInput) (int64, error) {
	var deleted int64
	err := platformpostgres.Run(ctx, r.db, queries, func(q *postgres.Queries) error {
		var err error
		deleted, err = q.DeleteNotifications(ctx, in.Before)
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("notification: delete the mails sent before %s: %w", in.Before.Format(time.RFC3339), err)
	}
	return deleted, nil
}

// queries hands a function of a transaction the generated queries of that
// transaction.
func queries(tx pgx.Tx) *postgres.Queries {
	return postgres.New(tx)
}
