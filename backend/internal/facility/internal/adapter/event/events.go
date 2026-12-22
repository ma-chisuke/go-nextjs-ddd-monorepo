// Package event is the mapping from the facts of Facility to its integration
// events (TPL-0031): the published contract of the context, whose JSON
// Schemas are in contracts/events/facility/. A fact is what happened in the
// words of this context, named by a use case, since Facility has no domain
// layer (TPL-0003); an integration event is what other contexts read of it.
//
// Nothing else in the context sees the shape of an event. A use case hands
// the facts of a change to Mapping, through the port app.EventMapping, and
// hands the envelopes that it gets back to the store of events of
// adapter/postgres, which writes them to the outbox in the transaction of the
// change.
package event

import (
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/app"
	platformevent "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
)

// The name of this context in the source and the types of its events.
const contextName = "facility"

// The types of the integration events of Facility. The JSON Schema of each is
// contracts/events/facility/<Name>.v<N>.json, and a message of
// contracts/events/facility.asyncapi.yaml refers to it.
var typeRoomRetired = platformevent.Type(contextName, "RoomRetired", 1)

// roomRetiredData is the data of facility.RoomRetired.v1.
type roomRetiredData struct {
	RoomID    uuid.UUID `json:"roomId"`
	RetiredAt time.Time `json:"retiredAt"`
}

// published is one integration event of a fact, before it gets its ids and
// its sequence.
type published struct {
	eventType string
	room      uuid.UUID
	at        time.Time
	data      any
}

// publish returns the integration events that publish a fact, in the order in
// which they are published.
//
// Each type of fact has a case. A case returns one integration event, or
// several, such as the two versions of one event while its consumers move
// from the old one to the new one, each with its own type and data. A fact
// that stays inside the context has a case too, which returns no integration
// event and says why. A fact without a case is an error, never dropped: a new
// type of fact needs its case here, and its contract.
//
// Facility names one type of fact, so its case is an if; the next type turns
// it into a switch on the type.
func publish(e app.Event) ([]published, error) {
	if e, ok := e.(app.RoomRetired); ok {
		return one(typeRoomRetired, e.Room, e.RetiredAt, roomRetiredData{
			RoomID:    e.Room,
			RetiredAt: e.RetiredAt.UTC(),
		}), nil
	}
	return nil, fmt.Errorf("facility events: the fact %T has no case in the mapping", e)
}

// one returns the single integration event of the type about the room, which
// happened at at.
func one(eventType string, room uuid.UUID, at time.Time, data any) []published {
	return []published{{eventType: eventType, room: room, at: at, data: data}}
}

// Mapping implements app.EventMapping with the cases of publish.
type Mapping struct {
	// publish returns the integration events of a fact; a test may give the
	// mapping cases of its own.
	publish func(app.Event) ([]published, error)
	// newID makes the ids of the envelopes and of the facts.
	newID func() (uuid.UUID, error)
}

var _ app.EventMapping = (*Mapping)(nil)

// NewMapping returns the mapping of Facility, whose ids are UUIDs version 7
// (TPL-0012).
func NewMapping() *Mapping {
	return &Mapping{publish: publish, newID: uuid.NewV7}
}

// Envelopes implements app.EventMapping. Each fact gets a new fact id, which
// every envelope of it carries, and each envelope gets a new id. The relay
// publishes the events in the order of their ids, which follows the order of
// the facts. Every envelope carries version as its sequence, and the room of
// its fact as its subject.
func (m *Mapping) Envelopes(events []app.Event, version app.Version) ([]platformevent.Envelope, error) {
	sequence := platformevent.Sequence(int64(version))
	out := make([]platformevent.Envelope, 0, len(events))
	for _, e := range events {
		all, err := m.publish(e)
		if err != nil {
			return nil, err
		}
		factID, err := m.newID()
		if err != nil {
			return nil, fmt.Errorf("facility events: the fact id of %T: %w", e, err)
		}
		for _, p := range all {
			id, err := m.newID()
			if err != nil {
				return nil, fmt.Errorf("facility events: the id of %s: %w", p.eventType, err)
			}
			envelope, err := platformevent.New(id, factID, platformevent.Source(contextName), p.eventType,
				p.room.String(), sequence, p.at, p.data)
			if err != nil {
				return nil, fmt.Errorf("facility events: %w", err)
			}
			out = append(out, envelope)
		}
	}
	return out, nil
}
