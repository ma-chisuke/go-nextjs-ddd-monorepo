package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// The name of this context in the source and the types of its events.
const contextName = "reservation"

// The types of the integration events of Reservation. The JSON Schema of each
// is contracts/events/reservation/<Name>.v<N>.json.
var (
	typeReservationConfirmed = event.Type(contextName, "ReservationConfirmed", 1)
	typeReservationCancelled = event.Type(contextName, "ReservationCancelled", 1)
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

// reservationCancelledData is the data of reservation.ReservationCancelled.v1.
type reservationCancelledData struct {
	ReservationID  uuid.UUID `json:"reservationId"`
	RoomID         uuid.UUID `json:"roomId"`
	StartsAt       time.Time `json:"startsAt"`
	EndsAt         time.Time `json:"endsAt"`
	OrganizerEmail string    `json:"organizerEmail"`
}

// pendingEvent is the integration event of a domain event before its change
// is stored: everything but its sequence, which is the version that the
// statement of the change gives the reservation (TPL-0031).
type pendingEvent struct {
	// id is the id of the envelope, and factID the id of the fact that it
	// reports.
	id, factID uuid.UUID
	eventType  string
	subject    string
	at         time.Time
	data       json.RawMessage
}

// integrationEvent returns the integration event, with its ids, that
// publishes a domain event. The domain event is what happened in the words of
// this context; the integration event is the published contract of it
// (contracts/events/reservation/). A domain event without an integration
// event is an error, never dropped: a new type of domain event needs its
// case here, and its contract.
func integrationEvent(id, factID uuid.UUID, e domain.Event) (pendingEvent, error) {
	switch e := e.(type) {
	case domain.ReservationConfirmed:
		return newPendingEvent(id, factID, typeReservationConfirmed, e.Reservation, e.OccurredAt,
			reservationConfirmedData{
				ReservationID:  uuid.UUID(e.Reservation),
				RoomID:         uuid.UUID(e.Room),
				StartsAt:       e.Period.Start.UTC(),
				EndsAt:         e.Period.End.UTC(),
				Attendees:      e.Attendees,
				OrganizerEmail: e.Organizer,
			})
	case domain.ReservationCancelled:
		return newPendingEvent(id, factID, typeReservationCancelled, e.Reservation, e.OccurredAt,
			reservationCancelledData{
				ReservationID:  uuid.UUID(e.Reservation),
				RoomID:         uuid.UUID(e.Room),
				StartsAt:       e.Period.Start.UTC(),
				EndsAt:         e.Period.End.UTC(),
				OrganizerEmail: e.Organizer,
			})
	}
	return pendingEvent{}, fmt.Errorf("store reservation: the domain event %T has no integration event", e)
}

// newPendingEvent returns the integration event of the type about the
// reservation, with data marshaled as JSON.
func newPendingEvent(id, factID uuid.UUID, eventType string, reservation domain.ReservationID, at time.Time, data any) (pendingEvent, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return pendingEvent{}, fmt.Errorf("store reservation: event %s: data: %w", eventType, err)
	}
	return pendingEvent{id: id, factID: factID, eventType: eventType, subject: reservation.String(), at: at, data: raw}, nil
}

// envelope returns the envelope of the event, whose sequence is the version
// of the reservation after the change.
func (p pendingEvent) envelope(version int32) (event.Envelope, error) {
	return event.New(p.id, p.factID, event.Source(contextName), p.eventType, p.subject,
		event.Sequence(int64(version)), p.at, p.data)
}

// pendingEvents returns the integration events of the domain events of a
// change. Each one reports a fact of its own, so it gets a new fact id, and
// its envelope a new id, both UUIDs version 7. The relay publishes the events
// in the order of their ids, which is close to the order of their changes.
// The events are made before any of them is written. A domain event without a
// mapping fails the function of the use case, whose transaction rolls back,
// so the change stores nothing at all.
func pendingEvents(events []domain.Event) ([]pendingEvent, error) {
	out := make([]pendingEvent, 0, len(events))
	for _, e := range events {
		factID, err := uuid.NewV7()
		if err != nil {
			return nil, fmt.Errorf("store reservation: the fact id of an event: %w", err)
		}
		id, err := uuid.NewV7()
		if err != nil {
			return nil, fmt.Errorf("store reservation: the id of an event: %w", err)
		}
		p, err := integrationEvent(id, factID, e)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// insertEvents writes the events into the outbox, in the transaction of q,
// with version, the version of the reservation that the change stored in
// that transaction: the statement of the change returned it, so the sequence
// of each event is the version that the row holds. The row repeats the
// subject and the sequence of the envelope in columns of their own, by which
// the relay keeps the order of the events of one reservation (TPL-0031).
func insertEvents(ctx context.Context, q *Queries, events []pendingEvent, version int32, at time.Time) error {
	for _, p := range events {
		envelope, err := p.envelope(version)
		if err != nil {
			return err
		}
		payload, err := json.Marshal(envelope)
		if err != nil {
			return fmt.Errorf("store reservation: event %s: %w", envelope.Type, err)
		}
		row := InsertOutboxEventParams{
			ID:        envelope.ID,
			EventType: envelope.Type,
			Subject:   envelope.Subject,
			Sequence:  int64(version),
			Payload:   payload,
			CreatedAt: at,
		}
		if err := q.InsertOutboxEvent(ctx, row); err != nil {
			return err
		}
	}
	return nil
}
