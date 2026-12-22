// Package notification is the Notification bounded context: it handles the
// events of Reservation and sends mail to the organizer. See
// docs/contexts/notification/.
//
// This package wires the context together, and only cmd/notification uses
// it. Notification has no API: other contexts reach it only through the
// events that they publish (TPL-0005, TPL-0013).
package notification

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"

	eventadapter "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/adapter/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/adapter/ses"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/adapter/smtp"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/retention"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/usecase"
)

// Deps is what the context needs from the process that runs it.
type Deps struct {
	// DB is the database of Notification, connected as its runtime role. A
	// consumer of events uses the writer alone (TPL-0032).
	DB *platformpostgres.DB
	// Logger receives what the context did with each event, and the line of
	// each use case.
	Logger *slog.Logger
	// Now gives the current time.
	Now func() time.Time
	// SMTPAddr is the host and port of an SMTP server, such as
	// mailpit:1025. When it is set, Notification speaks plain SMTP to it,
	// without authentication or TLS, as the local environment does. When it
	// is empty, Notification sends its mail through Amazon SES, as it does in
	// AWS.
	SMTPAddr string
	// AWS is the configuration of the AWS SDK that awsconfig.Load returns.
	// Amazon SES is called with its region, credentials, and endpoint.
	AWS aws.Config
	// MailFrom is the address that the mail comes from, such as
	// "Room booking <rooms@example.com>".
	MailFrom string
}

// NewHandler returns the handler of the events that Notification receives:
// the handler of adapter/event over the use cases of app. Each use case
// writes the line of who did what, with the envelope of its event and the
// reservation that the mail is about (TPL-0035). It fails when the settings
// of the mail are not complete.
func NewHandler(deps Deps) (event.Handler, error) {
	mailer, err := newMailer(deps)
	if err != nil {
		return nil, err
	}
	notifier := app.NewNotifier(deps.DB, mailer, deps.Now, deps.Logger)
	return eventadapter.NewHandler(eventadapter.UseCases{
		NotifyConfirmation: usecase.ChangeWithoutResult(deps.Logger, "NotifyConfirmation", notifier.NotifyConfirmation,
			func(in app.NotifyConfirmationInput) usecase.Changed { return about(in.Fact, in.Confirmation.Booking) }),
		NotifyRescheduling: usecase.ChangeWithoutResult(deps.Logger, "NotifyRescheduling", notifier.NotifyRescheduling,
			func(in app.NotifyReschedulingInput) usecase.Changed { return about(in.Fact, in.Rescheduling.Booking) }),
		NotifyCancellation: usecase.ChangeWithoutResult(deps.Logger, "NotifyCancellation", notifier.NotifyCancellation,
			func(in app.NotifyCancellationInput) usecase.Changed { return about(in.Fact, in.Cancellation.Booking) }),
		NotifyReminder: usecase.ChangeWithoutResult(deps.Logger, "NotifyReminder", notifier.NotifyReminder,
			func(in app.NotifyReminderInput) usecase.Changed { return about(in.Fact, in.Reminder.Booking) }),
	})
}

// about names what a use case of a mail changed, for its line: the fact
// whose mail it sent, and the reservation that the mail is about.
func about(fact event.Fact, b app.Booking) usecase.Changed {
	return usecase.Changed{AggregateID: usecase.ID(b.Reservation), Fact: fact}
}

// NewPruner returns the job of the worker that deletes the mails that
// Notification sent longer ago than it may keep the address of the organizer.
// The AsyncAPI document of Notification declares how long that is, and the
// queues follow the same number (TPL-0031). Each run writes the line of the
// use case (TPL-0035). It needs DB, Logger, and Now.
func NewPruner(deps Deps) *retention.Pruner {
	mails := app.NewRetention(deps.DB)
	deleteMails := usecase.Change(deps.Logger, "DeleteMails", mails.DeleteMails,
		func(app.DeleteMailsInput, int64) usecase.Changed { return usecase.Changed{} })
	// The process of Notification deletes the mails (TPL-0030).
	process := app.ProcessActor("notification")
	return retention.NewPruner(func(ctx context.Context, before time.Time) (int64, error) {
		return deleteMails(ctx, app.DeleteMailsInput{Actor: process, Before: before})
	}, eventadapter.PersonalDataRetention, deps.Logger, deps.Now)
}

// newMailer chooses the mailer: SMTP when deps names an SMTP server, and
// Amazon SES when it does not. It logs which one sends the mail.
func newMailer(deps Deps) (app.Mailer, error) {
	if deps.SMTPAddr != "" {
		mailer, err := smtp.New(smtp.Config{Addr: deps.SMTPAddr, From: deps.MailFrom, Now: deps.Now})
		if err != nil {
			return nil, err
		}
		deps.Logger.Info("the mail goes out over SMTP",
			slog.String("mailer", "smtp"), slog.String("smtp_addr", deps.SMTPAddr))
		return mailer, nil
	}
	if deps.AWS.Region == "" {
		return nil, errors.New("notification: no SMTP server is set, and Amazon SES needs the region of the AWS configuration")
	}
	mailer, err := ses.New(ses.Config{Client: sesv2.NewFromConfig(deps.AWS), From: deps.MailFrom})
	if err != nil {
		return nil, err
	}
	deps.Logger.Info("the mail goes out through Amazon SES",
		slog.String("mailer", "ses"), slog.String("region", deps.AWS.Region))
	return mailer, nil
}
