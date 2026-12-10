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
)

// The types of the events that Notification reads. The JSON Schema of the
// data of each is in contracts/events/reservation/, and
// contracts/events/notification.asyncapi.yaml receives them.
var (
	typeReservationConfirmed   = platformevent.Type("reservation", "ReservationConfirmed", 1)
	typeReservationRescheduled = platformevent.Type("reservation", "ReservationRescheduled", 1)
	typeReservationCancelled   = platformevent.Type("reservation", "ReservationCancelled", 1)
)

// ErrUnknownType is what the handler returns for an event of a type that
// Notification does not read. Such an event means that the subscription of
// Notification and its code disagree, so it is not dropped: it comes again,
// and ends in the dead-letter queue of Notification, where a person finds it
// (TPL-0031).
var ErrUnknownType = errors.New("the type is not one that Notification reads")

// Notifier is what the handler calls: the use cases of app.Notifier.
type Notifier interface {
	NotifyConfirmation(ctx context.Context, fact platformevent.Fact, c app.Confirmation) error
	NotifyRescheduling(ctx context.Context, fact platformevent.Fact, r app.Rescheduling) error
	NotifyCancellation(ctx context.Context, fact platformevent.Fact, c app.Cancellation) error
}

// NewHandler returns the handler of the events that Notification receives.
// It hands each event of a type that it reads, with its fact, to a use case
// of notifier, which sends the mail of the fact once. It returns an error for
// an event of another type (ErrUnknownType), for data that breaks the
// contract of its type, and for an error of the use case: the event then
// comes again, and after the last attempt waits in the dead-letter queue.
func NewHandler(notifier Notifier) platformevent.Handler {
	return func(ctx context.Context, e platformevent.Envelope) error {
		if err := handle(ctx, notifier, e); err != nil {
			return fmt.Errorf("notification: event %s of type %s: %w", e.ID, e.Type, err)
		}
		return nil
	}
}

func handle(ctx context.Context, notifier Notifier, e platformevent.Envelope) error {
	switch e.Type {
	case typeReservationConfirmed:
		var c confirmation
		if err := read(e.Data, &c); err != nil {
			return err
		}
		return notifier.NotifyConfirmation(ctx, e.Fact(), app.Confirmation{Booking: c.translate(), Attendees: c.Attendees})
	case typeReservationRescheduled:
		var r rescheduling
		if err := read(e.Data, &r); err != nil {
			return err
		}
		return notifier.NotifyRescheduling(ctx, e.Fact(), app.Rescheduling{Booking: r.translate(), Attendees: r.Attendees})
	case typeReservationCancelled:
		var c cancellation
		if err := read(e.Data, &c); err != nil {
			return err
		}
		return notifier.NotifyCancellation(ctx, e.Fact(), app.Cancellation{Booking: c.translate()})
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
	// Organizer is the email address of the person who organizes the
	// meeting.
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
// reservation is cancelled, and its room is free for its period.
type cancellation struct {
	booking
}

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
		problems = append(problems, fmt.Errorf("organizerEmail %q is not an email address", b.Organizer))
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
