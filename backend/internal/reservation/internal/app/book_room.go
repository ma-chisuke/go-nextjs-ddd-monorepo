package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// BookRoomInput is what BookRoom needs.
type BookRoomInput struct {
	// Actor is who books the room: a person, who becomes its organizer.
	Actor domain.Actor
	// IdempotencyKey is chosen by the client once for each booking. A
	// request that comes again with the key gets the reservation of the
	// first one.
	IdempotencyKey string
	Room           domain.RoomID
	Period         domain.Period
	Attendees      int32
}

// BookRoom books a room. The actor is the organizer of the reservation: a
// person, with the id and the email address of the token (TPL-0030). The
// domain applies the rules of a booking to the room as Facility describes
// it, or as retired when Reservation recorded its retirement since, and the
// store refuses a period that another confirmed reservation of the room
// overlaps. The new reservation is stored with its idempotency key and the
// event ReservationConfirmed, in one transaction, which holds the room
// (RoomStore.Hold) before the domain decides.
//
// A request whose idempotency key was stored before gets the reservation of
// that key, provided that it is the same request of the same person; nothing
// new is booked, and no event is stored.
func (s *Reservations) BookRoom(ctx context.Context, in BookRoomInput) (Versioned, error) {
	// Who books comes first: an actor who cannot book learns nothing of the
	// keys, the room, or the other reservations.
	organizer, err := mayBook(in.Actor)
	if err != nil {
		return Versioned{}, err
	}
	fingerprint, err := in.fingerprint()
	if err != nil {
		return Versioned{}, fmt.Errorf("book room: %w", err)
	}
	// A repeat needs nothing of Facility, so the key is looked for first.
	if v, answered, err := s.lookForRepeat(ctx, in.IdempotencyKey, fingerprint); answered {
		return v, err
	}
	// Facility answers before the transaction: the function touches the
	// database alone (TPL-0032). So do the generator of ids and the clock.
	room, err := s.room(ctx, in.Room)
	if err != nil {
		return Versioned{}, err
	}
	id, err := s.ids.NewReservationID()
	if err != nil {
		return Versioned{}, fmt.Errorf("book room: new id: %w", err)
	}
	now := s.clock.Now()
	key := IdempotencyKey{Key: in.IdempotencyKey, Fingerprint: fingerprint, Reservation: id}
	booked, err := inTransaction(ctx, s.tx, func(st Stores) (Versioned, error) {
		// The domain decides on the room as it is when the room is held: a
		// retirement that Reservation recorded since Facility answered
		// refuses the booking, and none can be recorded before it commits.
		heldRoom, err := held(ctx, st.Rooms, room)
		if err != nil {
			return Versioned{}, err
		}
		r, events, err := domain.Book(id, heldRoom, in.Period, in.Attendees, organizer, now)
		if err != nil {
			return Versioned{}, err
		}
		if err := checkFree(ctx, st.Reservations, r); err != nil {
			// The reservation in the way may be the first try of this
			// request, stored after the look above: a client that gave up
			// on it sent it again with the same key. Then this request
			// repeats it, as it does when the store refuses the write below.
			if v, answered, repeatErr := repeated(ctx, st, in.IdempotencyKey, fingerprint); answered {
				return v, repeatErr
			}
			return Versioned{}, err
		}
		version, err := st.Reservations.Add(ctx, r, now)
		if err != nil {
			return Versioned{}, err
		}
		if err := st.Keys.Add(ctx, key, now); err != nil {
			return Versioned{}, err
		}
		if err := s.publish(ctx, st, events, version, now); err != nil {
			return Versioned{}, fmt.Errorf("events: %w", err)
		}
		return Versioned{Reservation: r, Version: version}, nil
	})
	if errors.Is(err, ErrOverlap) || errors.Is(err, ErrKeyTaken) {
		// Another request was stored between the checks above and the write,
		// and the transaction ended with the refusal. If the other request
		// came with the same key, this request repeats it.
		v, answered, repeatErr := s.lookForRepeat(ctx, in.IdempotencyKey, fingerprint)
		switch {
		case answered:
			return v, repeatErr
		case errors.Is(err, ErrOverlap):
			return Versioned{}, alreadyBooked(in.Period)
		}
	}
	if err != nil {
		return Versioned{}, fmt.Errorf("book room: %w", err)
	}
	return booked, nil
}

// lookForRepeat runs repeated in a transaction of its own.
func (s *Reservations) lookForRepeat(ctx context.Context, key, fingerprint string) (v Versioned, answered bool, err error) {
	type answer struct {
		v        Versioned
		answered bool
	}
	a, err := inTransaction(ctx, s.tx, func(st Stores) (answer, error) {
		v, answered, err := repeated(ctx, st, key, fingerprint)
		return answer{v: v, answered: answered}, err
	})
	return a.v, a.answered, err
}

// repeated looks for the idempotency key. answered is false when the key is
// new, and the booking goes on. Otherwise v and err are the answer to the
// request: when the key came before with the same request, v is the
// reservation that it booked; with another request, err says that the key was
// reused; and when the store fails, err is its failure.
func repeated(ctx context.Context, st Stores, key, fingerprint string) (v Versioned, answered bool, err error) {
	stored, err := st.Keys.Find(ctx, key)
	if errors.Is(err, ErrNotFound) {
		return Versioned{}, false, nil
	}
	if err != nil {
		return Versioned{}, true, fmt.Errorf("book room: idempotency key: %w", err)
	}
	if stored.Fingerprint != fingerprint {
		return Versioned{}, true, newError(KindIdempotencyKeyReused,
			"The Idempotency-Key came before with another request. Use a new key for each booking.")
	}
	v, err = st.Reservations.Get(ctx, stored.Reservation)
	if err != nil {
		return Versioned{}, true, fmt.Errorf("book room: the reservation of the idempotency key: %w", err)
	}
	return v, true, nil
}

// fingerprint identifies the content of the request: two requests with the
// same fingerprint book the same room, for the same instants, for the same
// attendees, in the name of the same person, whom the id of the actor
// names.
func (in BookRoomInput) fingerprint() (string, error) {
	content, err := json.Marshal(struct {
		Room      uuid.UUID `json:"room"`
		Start     time.Time `json:"start"`
		End       time.Time `json:"end"`
		Attendees int32     `json:"attendees"`
		Organizer string    `json:"organizer"`
	}{uuid.UUID(in.Room), in.Period.Start.UTC(), in.Period.End.UTC(), in.Attendees, in.Actor.ID()})
	if err != nil {
		return "", fmt.Errorf("fingerprint: %w", err)
	}
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:]), nil
}

// mayBook decides whether the actor may book a room, and returns the
// organizer of the booking. A person may, and becomes the organizer, with
// the id and the email address of the token. A process books nothing,
// because a person organizes a reservation, and its mails go to that person
// (TPL-0030). Neither may a person whose id or address the reservation
// cannot keep: the token, not the request, gave them.
func mayBook(actor domain.Actor) (domain.Organizer, error) {
	if actor.IsProcess() {
		return domain.Organizer{}, newError(KindForbidden, "Booking a room needs a person, who organizes the reservation; a process books nothing.")
	}
	organizer, err := domain.NewOrganizer(actor.ID(), actor.Email())
	if err != nil {
		return domain.Organizer{}, newError(KindForbidden,
			"The person who books organizes the reservation, and the token names no id or email address that a reservation can keep: "+err.Error()+".")
	}
	return organizer, nil
}
