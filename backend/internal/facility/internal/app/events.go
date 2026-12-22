package app

import (
	"time"

	"github.com/google/uuid"
)

// Event is a fact about a room that a use case names, so that other
// contexts learn of it: the mapping of adapter/event turns it into the
// integration events of the published contract of Facility, which app does
// not know (TPL-0031). Facility has no domain layer, so its facts are here,
// next to the use cases that name them (TPL-0003).
type Event interface {
	event()
}

// RoomRetired is the fact that a room was retired, at RetiredAt. A room is
// retired once, so a room has one such fact.
type RoomRetired struct {
	Room      uuid.UUID
	RetiredAt time.Time
}

func (RoomRetired) event() {}
