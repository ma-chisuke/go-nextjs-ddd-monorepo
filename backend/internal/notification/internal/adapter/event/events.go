// Package event is the handler of the events that Notification consumes
// (TPL-0031). It reads the data of each event of Reservation, translates it
// into the words of Notification, and calls a use case of app.
//
// It is the anticorruption layer between the events of Reservation and
// Notification: nothing else in the context sees the shape of an event. A
// property that Notification does not read is ignored, so Reservation can add
// properties without breaking it (TPL-0013).
package event

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/app"
	platformevent "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/usecase"
)

// ErrUnknownType is what the handler returns for an event of a type that
// Notification does not read. Such an event means that the subscription of
// Notification and its code disagree, so it is not dropped: it comes again,
// and ends in the dead-letter queue of Notification, where a person finds it
// (TPL-0031).
var ErrUnknownType = errors.New("the type is not one that Notification reads")

// UseCases are the use cases of app.Notifier that the handler calls, as
// module.go hands them over: through usecase.ChangeWithoutResult, each writes
// the line of who did what, with the envelope of its event (TPL-0035).
type UseCases struct {
	NotifyConfirmation func(context.Context, app.NotifyConfirmationInput) error
	NotifyRescheduling func(context.Context, app.NotifyReschedulingInput) error
	NotifyCancellation func(context.Context, app.NotifyCancellationInput) error
	NotifyReminder     func(context.Context, app.NotifyReminderInput) error
}

// process is the actor of every use case that the handler calls: the
// process of Notification, which handles the events (TPL-0030).
var process = app.ProcessActor("notification")

// NewHandler returns the handler of the events that Notification receives.
// It hands each event of a type that it reads, with its fact, to a use case
// of notifier, which sends the mail of the fact once. It returns an error for
// an event of another type (ErrUnknownType), for data that breaks the
// contract of its type, and for an error of the use case: the event then
// comes again, and after the last attempt waits in the dead-letter queue. It
// fails when notifier lacks a use case.
func NewHandler(notifier UseCases) (platformevent.Handler, error) {
	if err := usecase.Complete(notifier); err != nil {
		return nil, err
	}
	return func(ctx context.Context, e platformevent.Envelope) error {
		if err := handle(ctx, notifier, e); err != nil {
			return fmt.Errorf("notification: event %s of type %s: %w", e.ID, e.Type, err)
		}
		return nil
	}, nil
}

// handle has a case for each type of event that the AsyncAPI document of
// Notification receives (subscription.gen.go). The JSON Schema of the data of
// each is in contracts/events/reservation/.
func handle(ctx context.Context, notifier UseCases, e platformevent.Envelope) error {
	switch receivedType(e.Type) {
	case reservationReservationConfirmedV1:
		var c confirmation
		if err := read(e.Data, &c); err != nil {
			return err
		}
		return notifier.NotifyConfirmation(ctx, app.NotifyConfirmationInput{
			Actor:        process,
			Fact:         e.Fact(),
			Confirmation: app.Confirmation{Booking: c.translate(), Attendees: c.Attendees},
		})
	case reservationReservationRescheduledV1:
		var r rescheduling
		if err := read(e.Data, &r); err != nil {
			return err
		}
		return notifier.NotifyRescheduling(ctx, app.NotifyReschedulingInput{
			Actor:        process,
			Fact:         e.Fact(),
			Rescheduling: app.Rescheduling{Booking: r.translate(), Attendees: r.Attendees},
		})
	case reservationReservationCancelledV1:
		var c cancellation
		if err := read(e.Data, &c); err != nil {
			return err
		}
		return notifier.NotifyCancellation(ctx, app.NotifyCancellationInput{
			Actor:        process,
			Fact:         e.Fact(),
			Cancellation: app.Cancellation{Booking: c.translate(), RoomRetired: c.Reason == reasonRoomRetired},
		})
	case reservationReservationReminderDueV1:
		var r reminder
		if err := read(e.Data, &r); err != nil {
			return err
		}
		return notifier.NotifyReminder(ctx, app.NotifyReminderInput{
			Actor:    process,
			Fact:     e.Fact(),
			Reminder: app.Reminder{Booking: r.translate(), Attendees: r.Attendees},
		})
	default:
		return ErrUnknownType
	}
}

// booking is what every event tells about a reservation.
type booking struct {
	ReservationID uuid.UUID `json:"reservationId"`
	RoomID        uuid.UUID `json:"roomId"`
	StartsAt      time.Time `json:"startsAt"`
	EndsAt        time.Time `json:"endsAt"`
	// Organizer is the email address of the person who made the
	// booking.
	Organizer string `json:"organizerEmail"`
}

// confirmation is the data of reservation.ReservationConfirmed.v1: a room
// was booked, and the new reservation holds it for its period.
type confirmation struct {
	booking

	Attendees int `json:"attendees"`
}

// rescheduling is the data of reservation.ReservationRescheduled.v1: the
// reservation was rescheduled, and holds its room for its new period, with
// its new attendees. The data holds the whole reservation after the change.
type rescheduling struct {
	booking

	Attendees int `json:"attendees"`
}

// cancellation is the data of reservation.ReservationCancelled.v1: the
// reservation is cancelled, and holds its room no more.
type cancellation struct {
	booking

	// Reason says why the reservation was cancelled. Notification reads
	// reasonRoomRetired alone; a missing value, requested, and any other
	// value are no reason that the mail states.
	Reason string `json:"reason"`
}

// reminder is the data of reservation.ReservationReminderDue.v1: the
// reservation starts soon, and its organizer is due a reminder of that
// start.
type reminder struct {
	booking

	Attendees int `json:"attendees"`
}

// reasonRoomRetired is the reason of a cancellation because the room was
// retired.
const reasonRoomRetired = "room-retired"

// checker is the data of an event, which reports the properties that the
// contract requires and that the data lacks, or that Notification cannot
// use.
type checker interface {
	check() []error
}

// read reads data into v, and checks it. An error says that the data is not
// what the contract of its type promises.
func read(data json.RawMessage, v checker) error {
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("the data cannot be read: %w", err)
	}
	if problems := v.check(); len(problems) > 0 {
		return fmt.Errorf("the data is not valid: %w", errors.Join(problems...))
	}
	return nil
}

func (c *confirmation) check() []error {
	return append(c.booking.check(), checkAttendees(c.Attendees)...)
}

func (r *rescheduling) check() []error {
	return append(r.booking.check(), checkAttendees(r.Attendees)...)
}

// checkAttendees reports attendees that a reservation cannot have.
func checkAttendees(attendees int) []error {
	if attendees < 1 {
		return []error{errors.New("attendees is missing or below 1")}
	}
	return nil
}

func (r *reminder) check() []error {
	return append(r.booking.check(), checkAttendees(r.Attendees)...)
}

func (c *cancellation) check() []error {
	return c.booking.check()
}

func (b *booking) check() []error {
	var problems []error
	if b.ReservationID == uuid.Nil {
		problems = append(problems, errors.New("reservationId is missing"))
	}
	if b.RoomID == uuid.Nil {
		problems = append(problems, errors.New("roomId is missing"))
	}
	if b.StartsAt.IsZero() {
		problems = append(problems, errors.New("startsAt is missing"))
	}
	if b.EndsAt.IsZero() {
		problems = append(problems, errors.New("endsAt is missing"))
	}
	address, err := mail.ParseAddress(b.Organizer)
	if err != nil || strings.ContainsAny(b.Organizer, "\r\n") {
		// The error goes to the log, which outlives the event, so it does not
		// say what the value was (TPL-0031).
		problems = append(problems, errors.New("organizerEmail is not an email address"))
	} else {
		// "Ann <ann@example.com>" becomes "ann@example.com".
		b.Organizer = address.Address
	}
	return problems
}

// translate returns the booking in the words of Notification.
func (b booking) translate() app.Booking {
	return app.Booking{
		Reservation: b.ReservationID,
		Room:        b.RoomID,
		Start:       b.StartsAt,
		End:         b.EndsAt,
		Organizer:   b.Organizer,
	}
}
