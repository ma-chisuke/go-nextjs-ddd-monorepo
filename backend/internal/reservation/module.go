// Package reservation is the Reservation bounded context: booking a room,
// rescheduling, and cancelling. See docs/contexts/reservation/.
//
// Reservation is the core subdomain, so it has a domain model with ports and
// adapters (TPL-0003, TPL-0004). This package wires the adapters, the mapping
// of its events, the use cases, the HTTP handler, the relay of the outbox,
// the handler of the events that it receives, and the handlers of its jobs
// together, and only cmd/reservation uses it. Other contexts reach Reservation through its HTTP
// API and its integration events, never through this package or its database
// schema (TPL-0005).
package reservation

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/outbox"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/retention"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/usecase"
	eventadapter "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/facility"
	reservationhttp "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/http"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/jobs"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// Deps is what the context needs from the process that runs it.
type Deps struct {
	// DB is the database of Reservation, connected as its runtime role. The
	// use cases run their work there in transactions (TPL-0032).
	DB *platformpostgres.DB
	// Logger receives the access log, the line of each use case that changes
	// something, and the errors of the context.
	Logger *slog.Logger
	// Now gives the current time.
	Now func() time.Time
	// FacilityAPIURL is the base URL of the Facility API, which tells the
	// capacity and the opening hours of each room.
	FacilityAPIURL string
	// PublicKeys gives the public keys of each caller that the API document
	// names. The API trusts the tokens of those callers and of no other
	// issuer, and does not start without the keys of each (TPL-0030,
	// TPL-0033).
	PublicKeys apitoken.PublicKeys
	// Signer signs the token of each call to the Facility API, as the
	// process of Reservation.
	Signer *apitoken.Signer
}

// NewHandler returns the HTTP handler of the Reservation API.
func NewHandler(deps Deps) (http.Handler, error) {
	rooms, err := facility.NewDirectory(facility.Config{BaseURL: deps.FacilityAPIURL, Signer: deps.Signer})
	if err != nil {
		return nil, err
	}
	reservations := app.New(
		postgres.NewTransactions(deps.DB),
		eventadapter.NewMapping(),
		rooms,
		app.ClockFunc(deps.Now),
		app.IDGeneratorFunc(newReservationID),
	)
	// Each use case that changes something writes the line of who did what,
	// with the id of the reservation that it made or was asked to change
	// (TPL-0035).
	return reservationhttp.NewHandler(reservationhttp.UseCases{
		BookRoom: usecase.Change(deps.Logger, "BookRoom", reservations.BookRoom,
			func(_ app.BookRoomInput, booked app.Versioned) usecase.Changed {
				return usecase.Changed{AggregateID: usecase.ID(booked.Reservation.ID())}
			}),
		GetReservation:   usecase.Read(reservations.GetReservation),
		ListReservations: usecase.Read(reservations.ListReservations),
		RescheduleReservation: usecase.Change(deps.Logger, "RescheduleReservation", reservations.RescheduleReservation,
			func(in app.RescheduleReservationInput, _ app.Versioned) usecase.Changed {
				return usecase.Changed{AggregateID: usecase.ID(in.Reservation)}
			}),
		CancelReservation: usecase.Change(deps.Logger, "CancelReservation", reservations.CancelReservation,
			func(in app.CancelReservationInput, _ app.Versioned) usecase.Changed {
				return usecase.Changed{AggregateID: usecase.ID(in.Reservation)}
			}),
	}, deps.PublicKeys, deps.Logger)
}

// RelayDeps is what the relay of the outbox of Reservation needs from the
// process that runs it.
type RelayDeps struct {
	// Pool connects to the database as the runtime role of Reservation.
	Pool *pgxpool.Pool
	// Logger receives each event that the relay publishes, and its errors.
	Logger *slog.Logger
	// Now gives the current time.
	Now func() time.Time
	// Config sets the pace of the relay. Its zero value takes the defaults
	// of package outbox.
	Config outbox.Config
}

// NewRelay returns the relay that publishes the integration events of
// Reservation from its outbox to publisher, at least once each (TPL-0013).
// The process runs it with Run.
func NewRelay(deps RelayDeps, publisher outbox.Publisher) *outbox.Relay {
	source := postgres.NewOutbox(deps.Pool, deps.Now, deps.Logger)
	return outbox.NewRelay(source, publisher, deps.Logger, deps.Now, deps.Config)
}

// ConsumerDeps is what the consumer of Reservation, which handles the events
// of other contexts and runs the jobs of Reservation of the way queue, needs
// from the process that runs it; the mode job of the command, which runs a
// job of the way task, needs the same.
type ConsumerDeps struct {
	// DB is the database of Reservation, connected as its runtime role. A
	// consumer of events uses the writer alone (TPL-0032).
	DB *platformpostgres.DB
	// Logger receives what the context did with each event, and the line of
	// each use case.
	Logger *slog.Logger
	// Now gives the current time.
	Now func() time.Time
}

// NewEventHandler returns the handler of the events that Reservation
// receives: the handler of adapter/event over the use case RetireRoom, which
// writes the line of who did what, with the envelope of its event and the
// room that was retired (TPL-0035). The consumer of the process hands it each
// event of the queue of Reservation.
func NewEventHandler(deps ConsumerDeps) (event.Handler, error) {
	retirements := app.NewRetirements(postgres.NewTransactions(deps.DB), eventadapter.NewMapping(), app.ClockFunc(deps.Now))
	return eventadapter.NewHandler(eventadapter.UseCases{
		RetireRoom: usecase.Change(deps.Logger, "RetireRoom", retirements.RetireRoom,
			func(in app.RetireRoomInput, _ app.RoomRetirement) usecase.Changed {
				return usecase.Changed{AggregateID: usecase.ID(in.Room), Fact: in.Fact}
			}),
	}, deps.Logger)
}

// NewReminder returns the handler of the job remind-organizers: the handler
// of adapter/jobs over the use case RemindOrganizers, which writes the line
// of who did what, with the fact of the invocation (TPL-0035, TPL-0036). The
// consumer of the process hands it each invocation of the job that the
// queue of Reservation holds.
func NewReminder(deps ConsumerDeps) (job.Handler, error) {
	reminders := app.NewReminders(postgres.NewTransactions(deps.DB), eventadapter.NewMapping(), app.ClockFunc(deps.Now))
	return jobs.NewRemindOrganizers(usecase.Change(deps.Logger, "RemindOrganizers", reminders.RemindOrganizers,
		func(in app.RemindOrganizersInput, _ app.ReminderRun) usecase.Changed {
			return usecase.Changed{Fact: in.Invocation.Fact}
		}), deps.Logger)
}

// NewUsageSummary returns the handler of the job summarize-usage: the handler
// of adapter/jobs over the use case SummarizeUsage, which writes the line of
// who did what, as the process of Reservation; the run changes the usage of
// many rooms, so the line names no aggregate (TPL-0035, TPL-0036). The mode
// job of the command runs it once in each task of the job, under the lock of
// the job (job.RunTask).
func NewUsageSummary(deps ConsumerDeps) (job.Handler, error) {
	summaries := app.NewUsageSummaries(postgres.NewTransactions(deps.DB))
	return jobs.NewSummarizeUsage(usecase.Change(deps.Logger, "SummarizeUsage", summaries.SummarizeUsage,
		func(app.SummarizeUsageInput, app.UsageSummary) usecase.Changed {
			return usecase.Changed{}
		}), deps.Logger)
}

// NewInvocationPruner returns the timer of the consumer that deletes from the
// inbox of Reservation the facts of the invocations of its jobs, once no
// delivery of them can come again (job.InvocationRetention, TPL-0036). Each
// deletion writes the line of the use case DeleteInvocations, as the process
// of Reservation (TPL-0035).
func NewInvocationPruner(deps ConsumerDeps) *retention.Pruner {
	return job.NewInvocationPruner("reservation", domain.ProcessActor("reservation"),
		postgres.ForgetInvocations(deps.DB), deps.Logger, deps.Now)
}

// newReservationID makes the id of a new reservation: a UUID version 7
// (TPL-0012).
func newReservationID() (domain.ReservationID, error) {
	id, err := uuid.NewV7()
	return domain.ReservationID(id), err
}
