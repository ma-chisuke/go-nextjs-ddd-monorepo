// Package event holds the integration events of Reservation, both ways
// (TPL-0031). The mapping turns the domain events of Reservation into its
// integration events: the published contract of the context, whose JSON
// Schemas are in contracts/events/reservation/. A domain event is what
// happened in the words of this context; an integration event is what other
// contexts read of it. The handler (NewHandler) reads the events of other
// contexts that Reservation receives, such as the retirement of a room in
// Facility, and calls a use case in the words of Reservation.
//
// Nothing else in the context sees the shape of an event. A use case hands
// the domain events of a change to Mapping, through the port
// app.EventMapping, and hands the envelopes that it gets back to the store of
// adapter/postgres, which writes them to the outbox in the transaction of the
// change.
package event

import (
	"fmt"
	"time"

	"github.com/google/uuid"

	platformevent "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// The name of this context in the source and the types of its events.
const contextName = "reservation"

// The types of the integration events of Reservation. The JSON Schema of each
// is contracts/events/reservation/<Name>.v<N>.json, and a message of
// contracts/events/reservation.asyncapi.yaml refers to it.
var (
	typeReservationConfirmed   = platformevent.Type(contextName, "ReservationConfirmed", 1)
	typeReservationRescheduled = platformevent.Type(contextName, "ReservationRescheduled", 1)
	typeReservationCancelled   = platformevent.Type(contextName, "ReservationCancelled", 1)
	typeReservationReminderDue = platformevent.Type(contextName, "ReservationReminderDue", 1)
)

// reservationConfirmedData is the data of reservation.ReservationConfirmed.v1.
type reservationConfirmedData struct {
	ReservationID  uuid.UUID `json:"reservationId"`
	RoomID         uuid.UUID `json:"roomId"`
	StartsAt       time.Time `json:"startsAt"`
	EndsAt         time.Time `json:"endsAt"`
	Attendees      int32     `json:"attendees"`
	OrganizerEmail string    `json:"organizerEmail"`
}

// reservationRescheduledData is the data of
// reservation.ReservationRescheduled.v1.
type reservationRescheduledData struct {
	ReservationID  uuid.UUID `json:"reservationId"`
	RoomID         uuid.UUID `json:"roomId"`
	StartsAt       time.Time `json:"startsAt"`
	EndsAt         time.Time `json:"endsAt"`
	Attendees      int32     `json:"attendees"`
	OrganizerEmail string    `json:"organizerEmail"`
}

// reservationReminderDueData is the data of
// reservation.ReservationReminderDue.v1.
type reservationReminderDueData struct {
	ReservationID  uuid.UUID `json:"reservationId"`
	RoomID         uuid.UUID `json:"roomId"`
	StartsAt       time.Time `json:"startsAt"`
	EndsAt         time.Time `json:"endsAt"`
	Attendees      int32     `json:"attendees"`
	OrganizerEmail string    `json:"organizerEmail"`
}

// reservationCancelledData is the data of reservation.ReservationCancelled.v1.
type reservationCancelledData struct {
	ReservationID  uuid.UUID `json:"reservationId"`
	RoomID         uuid.UUID `json:"roomId"`
	StartsAt       time.Time `json:"startsAt"`
	EndsAt         time.Time `json:"endsAt"`
	OrganizerEmail string    `json:"organizerEmail"`
	// Reason is reasonRequested or reasonRoomRetired.
	Reason string `json:"reason"`
}

// The values of reason in reservation.ReservationCancelled.v1.
const (
	reasonRequested   = "requested"
	reasonRoomRetired = "room-retired"
)

// cancellationReason returns the value of reason in the contract for the
// reason of the domain. A reason without a value is an error, as a domain
// event without a case is: the event would say no reason.
func cancellationReason(r domain.CancellationReason) (string, error) {
	switch r {
	case domain.ReasonRequested:
		return reasonRequested, nil
	case domain.ReasonRoomRetired:
		return reasonRoomRetired, nil
	}
	return "", fmt.Errorf("reservation events: the reason of a cancellation %d has no value in the contract", r)
}

// published is one integration event of a domain event, before it gets its
// ids and its sequence.
type published struct {
	eventType   string
	reservation domain.ReservationID
	at          time.Time
	data        any
}

// publish returns the integration events that publish a domain event, in
// the order in which they are published.
//
// Each type of domain event has a case. A case returns one integration event,
// or several, such as the two versions of one event while its consumers move
// from the old one to the new one, each with its own type and data. A domain
// event that stays inside the context has a case too, which returns no
// integration event and says why. A domain event without a case is an error,
// never dropped: a new type of domain event needs its case here, and its
// contract.
func publish(e domain.Event) ([]published, error) {
	switch e := e.(type) {
	case domain.ReservationConfirmed:
		return one(typeReservationConfirmed, e.Reservation, e.OccurredAt, reservationConfirmedData{
			ReservationID:  uuid.UUID(e.Reservation),
			RoomID:         uuid.UUID(e.Room),
			StartsAt:       e.Period.Start.UTC(),
			EndsAt:         e.Period.End.UTC(),
			Attendees:      e.Attendees,
			OrganizerEmail: e.Organizer,
		}), nil
	case domain.ReservationRescheduled:
		return one(typeReservationRescheduled, e.Reservation, e.OccurredAt, reservationRescheduledData{
			ReservationID:  uuid.UUID(e.Reservation),
			RoomID:         uuid.UUID(e.Room),
			StartsAt:       e.Period.Start.UTC(),
			EndsAt:         e.Period.End.UTC(),
			Attendees:      e.Attendees,
			OrganizerEmail: e.Organizer,
		}), nil
	case domain.ReservationReminderDue:
		return one(typeReservationReminderDue, e.Reservation, e.OccurredAt, reservationReminderDueData{
			ReservationID:  uuid.UUID(e.Reservation),
			RoomID:         uuid.UUID(e.Room),
			StartsAt:       e.Period.Start.UTC(),
			EndsAt:         e.Period.End.UTC(),
			Attendees:      e.Attendees,
			OrganizerEmail: e.Organizer,
		}), nil
	case domain.ReservationCancelled:
		reason, err := cancellationReason(e.Reason)
		if err != nil {
			return nil, err
		}
		return one(typeReservationCancelled, e.Reservation, e.OccurredAt, reservationCancelledData{
			ReservationID:  uuid.UUID(e.Reservation),
			RoomID:         uuid.UUID(e.Room),
			StartsAt:       e.Period.Start.UTC(),
			EndsAt:         e.Period.End.UTC(),
			OrganizerEmail: e.Organizer,
			Reason:         reason,
		}), nil
	}
	return nil, fmt.Errorf("reservation events: the domain event %T has no case in the mapping", e)
}

// one returns the single integration event of the type about the
// reservation, which happened at at.
func one(eventType string, reservation domain.ReservationID, at time.Time, data any) []published {
	return []published{{eventType: eventType, reservation: reservation, at: at, data: data}}
}

// Mapping implements app.EventMapping with the cases of publish.
type Mapping struct {
	// publish returns the integration events of a domain event; a test may
	// give the mapping cases of its own.
	publish func(domain.Event) ([]published, error)
	// newID makes the ids of the envelopes and of the facts.
	newID func() (uuid.UUID, error)
}

var _ app.EventMapping = (*Mapping)(nil)

// NewMapping returns the mapping of Reservation, whose ids are UUIDs version
// 7 (TPL-0012).
func NewMapping() *Mapping {
	return &Mapping{publish: publish, newID: uuid.NewV7}
}

// Envelopes implements app.EventMapping. Each domain event reports a fact of
// its own, so it gets a new fact id, which every envelope of it carries, and
// each envelope gets a new id. The relay publishes the events in the order of
// their ids, which follows the order of the domain events. Every envelope
// carries version as its sequence, and the reservation of its domain event as
// its subject.
func (m *Mapping) Envelopes(events []domain.Event, version app.Version) ([]platformevent.Envelope, error) {
	sequence := platformevent.Sequence(int64(version))
	out := make([]platformevent.Envelope, 0, len(events))
	for _, e := range events {
		all, err := m.publish(e)
		if err != nil {
			return nil, err
		}
		factID, err := m.newID()
		if err != nil {
			return nil, fmt.Errorf("reservation events: the fact id of %T: %w", e, err)
		}
		for _, p := range all {
			id, err := m.newID()
			if err != nil {
				return nil, fmt.Errorf("reservation events: the id of %s: %w", p.eventType, err)
			}
			envelope, err := platformevent.New(id, factID, platformevent.Source(contextName), p.eventType,
				p.reservation.String(), sequence, p.at, p.data)
			if err != nil {
				return nil, fmt.Errorf("reservation events: %w", err)
			}
			out = append(out, envelope)
		}
	}
	return out, nil
}
