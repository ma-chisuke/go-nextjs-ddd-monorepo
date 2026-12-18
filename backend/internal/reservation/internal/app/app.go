// Package app holds the use cases of the Reservation context, one file for
// each business operation, and the ports through which they reach the world:
// the transactions of the database with their stores, the mapping from
// domain events to integration events, the directory of rooms, the clock,
// and the generator of ids (TPL-0004).
//
// A use case asks the other ports first, and then runs its database work as
// a function in one transaction (TPL-0032): it reads what the domain needs,
// asks the domain to apply the rules, and stores the result together with
// the integration events that the mapping makes of the domain events of the
// change; other contexts learn of a change through these events. app hands
// the envelopes on, and never reads or builds their data (TPL-0031). The
// rules themselves are in the domain package; the errors that belong to a
// use case, such as a reservation that does not exist, are the kinds in
// errors.go.
package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// Version counts the changes of a reservation, starting at 1. A change names
// the version that it read, and fails when the reservation changed since, so
// that no change overwrites another one unseen.
type Version int

// Versioned is a reservation as the store holds it, with its version.
type Versioned struct {
	Reservation domain.Reservation
	Version     Version
}

// Reservations holds the use cases of the context.
type Reservations struct {
	tx      Transactions
	mapping EventMapping
	rooms   RoomDirectory
	clock   Clock
	ids     IDGenerator
}

// New returns the use cases over the given ports.
func New(tx Transactions, mapping EventMapping, rooms RoomDirectory, clock Clock, ids IDGenerator) *Reservations {
	return &Reservations{tx: tx, mapping: mapping, rooms: rooms, clock: clock, ids: ids}
}

// inTransaction runs fn through Run, and returns what its last run returned:
// each run sets the result anew. A conflict that outlasted every run becomes
// the business error of its own, which tells the client to send the request
// again.
func inTransaction[T any](ctx context.Context, tx Transactions, fn func(Stores) (T, error)) (T, error) {
	var result T
	err := tx.Run(ctx, func(st Stores) error {
		var err error
		result, err = fn(st)
		return err
	})
	if errors.Is(err, ErrTooManyConflicts) {
		err = &Error{
			Kind:   KindTooManyConflicts,
			Detail: "Other changes of the same data came in between on every try. Send the request again.",
			Err:    err,
		}
	}
	return result, err
}

// room asks the directory for the room with the id.
func (s *Reservations) room(ctx context.Context, id domain.RoomID) (domain.Room, error) {
	room, err := s.rooms.Room(ctx, id)
	switch {
	case errors.Is(err, ErrUnknownRoom):
		return domain.Room{}, newError(KindUnknownRoom, fmt.Sprintf("No room has the id %s.", id))
	case errors.Is(err, ErrRoomsUnavailable):
		return domain.Room{}, &Error{
			Kind:   KindFacilityUnavailable,
			Detail: "The rooms cannot be checked now. Try again later.",
			Err:    err,
		}
	case err != nil:
		return domain.Room{}, fmt.Errorf("room %s: %w", id, err)
	}
	return room, nil
}

// checkFree checks that no other confirmed reservation of the room overlaps
// the period of r. The store checks again when it stores r, because another
// transaction may store an overlapping reservation in between; this check
// gives the common case a clear answer early.
func checkFree(ctx context.Context, reservations ReservationReader, r domain.Reservation) error {
	taken, err := reservations.Overlaps(ctx, r.Room(), r.Period(), r.ID())
	if err != nil {
		return fmt.Errorf("overlap: %w", err)
	}
	if taken {
		return alreadyBooked(r)
	}
	return nil
}

func alreadyBooked(r domain.Reservation) *Error {
	return newError(KindRoomAlreadyBooked, fmt.Sprintf(
		"Another reservation of the room overlaps the period from %s to %s.",
		r.Period().Start.UTC().Format(time.RFC3339), r.Period().End.UTC().Format(time.RFC3339)))
}

// get reads the reservation with the id.
func get(ctx context.Context, reservations ReservationReader, id domain.ReservationID) (Versioned, error) {
	v, err := reservations.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return Versioned{}, newError(KindReservationNotFound, fmt.Sprintf("No reservation has the id %s.", id))
	}
	if err != nil {
		return Versioned{}, fmt.Errorf("get reservation %s: %w", id, err)
	}
	return v, nil
}

// load reads the reservation with the id for a change, provided that the
// rule may of the domain lets the actor make the change, and that the
// reservation is still at the version that the client read. The rule comes
// first, as soon as the reservation is read (TPL-0030): an actor who may not
// change the reservation learns nothing more of it, such as its version, and
// is refused whatever the client read. A reservation at another version is a
// business error, which no new run of the function changes: the client
// reads the reservation again, and decides again.
func load(ctx context.Context, reservations ReservationReader, id domain.ReservationID, read Version, may func(domain.Reservation) error) (Versioned, error) {
	v, err := get(ctx, reservations, id)
	if err != nil {
		return Versioned{}, err
	}
	if err := may(v.Reservation); err != nil {
		return Versioned{}, err
	}
	if v.Version != read {
		return Versioned{}, versionMismatch(v.Version, read)
	}
	return v, nil
}

// update stores the changed reservation, which the function read at version
// read, and the events of the change. When another transaction changed the
// reservation since the function read it, the store answers with a
// conflict, which goes back to Run as it is, so that the function runs
// again.
func (s *Reservations) update(ctx context.Context, st Stores, r domain.Reservation, events []domain.Event, read Version, now time.Time) (Versioned, error) {
	version, err := st.Reservations.Update(ctx, r, read, now)
	switch {
	case errors.Is(err, ErrOverlap):
		return Versioned{}, alreadyBooked(r)
	case err != nil:
		return Versioned{}, fmt.Errorf("update %s: %w", r.ID(), err)
	}
	if err := s.publish(ctx, st, events, version, now); err != nil {
		return Versioned{}, fmt.Errorf("update %s: events: %w", r.ID(), err)
	}
	return Versioned{Reservation: r, Version: version}, nil
}

// publish turns the domain events of a change into integration events
// through the mapping, and stores them in the transaction of the change.
// version is the version that the statement of the change returned, so the
// sequence of each event is the version that the row holds (TPL-0031).
func (s *Reservations) publish(ctx context.Context, st Stores, events []domain.Event, version Version, now time.Time) error {
	envelopes, err := s.mapping.Envelopes(events, version)
	if err != nil {
		return err
	}
	return st.Events.Add(ctx, envelopes, now)
}

func versionMismatch(current, read Version) *Error {
	return newError(KindVersionMismatch, fmt.Sprintf(
		"The reservation is at version %d, and the request names version %d. Read it again.", current, read))
}
