package app

import (
	"context"
	"errors"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// The errors that the ports return. A use case turns each into a business
// error of its own, or passes it on wrapped.
var (
	// ErrNotFound: the store holds no such reservation or idempotency key.
	ErrNotFound = errors.New("not found")
	// ErrOverlap: the store refused a confirmed reservation because another
	// confirmed reservation of the room overlaps its period.
	ErrOverlap = errors.New("another confirmed reservation of the room overlaps the period")
	// ErrKeyTaken: the store holds the idempotency key already.
	ErrKeyTaken = errors.New("the idempotency key is stored already")
	// ErrTooManyConflicts: Run ran a function as often as it may, and each
	// run met a conflict with another transaction.
	ErrTooManyConflicts = errors.New("every run of the function met a conflict with another transaction")
	// ErrUnknownRoom: the directory of rooms knows no room with the id.
	ErrUnknownRoom = errors.New("the room does not exist")
	// ErrRoomsUnavailable: the directory of rooms did not answer in time,
	// or gave an answer that cannot be used.
	ErrRoomsUnavailable = errors.New("the directory of rooms does not answer")
)

// Transactions runs the database work of a use case as a function in one
// transaction (TPL-0032). The function receives the stores of that
// transaction, and nothing else reaches the database: no store exists
// outside a function.
type Transactions interface {
	// Run runs fn in one transaction on the writer, and commits when fn
	// returns nil. When fn returns an error, Run rolls back, so that nothing
	// of the run is stored, and returns the error.
	//
	// When a run meets a conflict with another transaction, such as a write
	// that finds a row changed since fn read it, Run runs fn again from its
	// start: fn reads anew, decides anew in the domain, and writes. After
	// three runs, Run returns ErrTooManyConflicts. A business error, or a
	// refusal of the store such as ErrOverlap, is no conflict: fn does not
	// run again.
	//
	// So fn touches the database alone, through its stores; a call of
	// another context goes before Run. fn gives its result back through
	// variables that each run sets anew.
	//
	// Run runs fn at the isolation level read committed: the versions of the
	// reservations and the constraints of the schema hold the rules of
	// Reservation. A use case whose decision rests on rows that it reads and
	// does not write would need the level serializable, which the platform
	// offers, through an option of Run that this port does not need yet.
	Run(ctx context.Context, fn func(Stores) error) error
	// ReadStale runs fn in one read-only transaction, on a reader of the
	// database when the service has one. What fn reads may lack the changes
	// of the last moments, so a use case reads there only where that does no
	// harm, and never what a person has just changed. The stores of fn can
	// only read.
	ReadStale(ctx context.Context, fn func(ReadStores) error) error
}

// Stores are the stores of one transaction of Run.
type Stores struct {
	Reservations ReservationStore
	Keys         KeyStore
	// Events keeps the integration events of each change in the same
	// transaction as the change, so that an event is kept if and only if its
	// change is: the relay of the outbox publishes them afterwards
	// (TPL-0013).
	Events EventStore
}

// ReadStores are the stores of one transaction of ReadStale. They only
// read, so a write there does not compile.
type ReadStores struct {
	Reservations ReservationReader
}

// ReservationReader reads reservations, with their versions.
type ReservationReader interface {
	// Get returns the reservation with the id, or ErrNotFound.
	Get(ctx context.Context, id domain.ReservationID) (Versioned, error)
	// Overlaps reports whether a confirmed reservation of the room, other
	// than except, overlaps the period.
	Overlaps(ctx context.Context, room domain.RoomID, period domain.Period, except domain.ReservationID) (bool, error)
	// List returns the reservations that q selects, in the order of their
	// start and then of their id.
	List(ctx context.Context, q ListQuery) ([]domain.Reservation, error)
}

// ReservationStore keeps reservations, with their versions. It refuses two
// confirmed reservations of one room whose periods overlap, even when two
// transactions store them at the same time.
type ReservationStore interface {
	ReservationReader
	// Add stores a new reservation at version 1, and returns the version. It
	// returns ErrOverlap when another confirmed reservation of the room
	// overlaps the period.
	Add(ctx context.Context, r domain.Reservation, at time.Time) (Version, error)
	// Update replaces the reservation, provided that the store still holds
	// it at version read, the version that the function read, and returns
	// the new version. When the reservation is at another version, another
	// transaction changed it since the function read it: Update returns a
	// conflict, after which Run runs the function again. It returns
	// ErrOverlap when another confirmed reservation of the room overlaps the
	// new period.
	Update(ctx context.Context, r domain.Reservation, read Version, at time.Time) (Version, error)
}

// KeyStore keeps the idempotency keys of the requests that booked
// reservations.
type KeyStore interface {
	// Find returns the idempotency key, or ErrNotFound.
	Find(ctx context.Context, key string) (IdempotencyKey, error)
	// Add stores the idempotency key with the reservation that it booked,
	// which the transaction stored before. It returns ErrKeyTaken when the
	// store holds the key already.
	Add(ctx context.Context, key IdempotencyKey, at time.Time) error
}

// EventStore keeps the integration events of the changes of reservations in
// the outbox, for its relay.
type EventStore interface {
	// Add stores the envelopes that publish a change of a reservation, which
	// EventMapping made, in the transaction of the change; at is the time of
	// the change. It refuses an envelope that is not valid.
	Add(ctx context.Context, envelopes []event.Envelope, at time.Time) error
}

// EventMapping turns the domain events of a change into the integration
// events that publish it: the envelopes of the published contract of
// Reservation, whose shape app does not know (TPL-0031). adapter/event
// implements it.
type EventMapping interface {
	// Envelopes returns the envelopes that publish the domain events of one
	// change of a reservation, which brought it to version: the version that
	// Add or Update of the reservation returned in the transaction of the
	// change, which every envelope carries as its sequence.
	//
	// A domain event may have no envelope, when it stays inside the context,
	// or several, such as two versions of one event while its consumers move
	// from one to the other. The envelopes of one domain event report one
	// fact, so they carry the same fact id. Envelopes returns an error for a
	// domain event that the mapping has no case for: the function of the
	// change then fails, and stores nothing.
	Envelopes(events []domain.Event, version Version) ([]event.Envelope, error)
}

// IdempotencyKey is the key that a client sent with a booking, stored with
// the fingerprint of the request and the reservation that it booked. A
// request that comes again with the key gets that reservation, and books
// nothing new.
type IdempotencyKey struct {
	Key string
	// Fingerprint identifies the content of the request, so that a key that
	// comes again with another request can be told apart from a repeat.
	Fingerprint string
	Reservation domain.ReservationID
}

// ListQuery selects reservations. A field that is nil selects everything.
type ListQuery struct {
	// Room selects the reservations of one room.
	Room *domain.RoomID
	// From selects the reservations that end after it.
	From *time.Time
	// To selects the reservations that start before it.
	To *time.Time
	// AfterStart and AfterID select the reservations that come after this
	// position in the order of the list. Their zero values select from the
	// beginning.
	AfterStart time.Time
	AfterID    domain.ReservationID
	// Limit is the largest number of reservations to return.
	Limit int
}

// RoomDirectory tells what Reservation needs to know about a room. The
// Facility context owns rooms, and an adapter asks its API.
type RoomDirectory interface {
	// Room returns the room with the id. It returns ErrUnknownRoom when no
	// room has the id, and ErrRoomsUnavailable when it cannot tell.
	Room(ctx context.Context, id domain.RoomID) (domain.Room, error)
}

// Clock tells the current time.
type Clock interface {
	Now() time.Time
}

// ClockFunc makes a function a Clock.
type ClockFunc func() time.Time

// Now returns f().
func (f ClockFunc) Now() time.Time { return f() }

// IDGenerator makes the ids of new reservations: UUIDs of version 7
// (TPL-0012).
type IDGenerator interface {
	NewReservationID() (domain.ReservationID, error)
}

// IDGeneratorFunc makes a function an IDGenerator.
type IDGeneratorFunc func() (domain.ReservationID, error)

// NewReservationID returns f().
func (f IDGeneratorFunc) NewReservationID() (domain.ReservationID, error) { return f() }
