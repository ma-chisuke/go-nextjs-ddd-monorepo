package app

// Kind is a kind of business error that belongs to a use case rather than to
// a rule of the domain. The HTTP adapter maps every Kind to a problem, and the
// linter (exhaustive) fails when a Kind is added without its mapping
// (TPL-0008).
type Kind int

// The kinds of business error.
const (
	// KindReservationNotFound: no reservation has the given id.
	KindReservationNotFound Kind = iota + 1
	// KindUnknownRoom: the Facility context knows no room with the id.
	KindUnknownRoom
	// KindRoomAlreadyBooked: another confirmed reservation of the room
	// overlaps the period.
	KindRoomAlreadyBooked
	// KindVersionMismatch: the reservation changed since the client read it.
	KindVersionMismatch
	// KindIdempotencyKeyReused: the idempotency key came before with another
	// request.
	KindIdempotencyKeyReused
	// KindFacilityUnavailable: the rooms cannot be checked, because the
	// Facility context does not answer.
	KindFacilityUnavailable
	// KindInvalidCursor: the cursor did not come from this API.
	KindInvalidCursor
	// KindTooManyConflicts: each run of the function of the use case met a
	// conflict with another transaction, and the runs are used up.
	KindTooManyConflicts
	// KindForbidden: the actor may not run the use case, whatever it acts
	// on: a process that books a room, or a person whose token gives no id
	// or address that a reservation can keep for its organizer.
	KindForbidden
)

// Kinds lists every Kind, for the tests that must cover all of them.
func Kinds() []Kind {
	return []Kind{
		KindReservationNotFound, KindUnknownRoom, KindRoomAlreadyBooked, KindVersionMismatch,
		KindIdempotencyKeyReused, KindFacilityUnavailable, KindInvalidCursor, KindTooManyConflicts,
		KindForbidden,
	}
}

// Error is a business error of a use case: the request was understood, and
// the state of the system rejects it.
type Error struct {
	Kind Kind
	// Detail says, in a sentence for people, why the request was rejected.
	Detail string
	// Err is the cause, when one exists. It is for the log, never for the
	// client.
	Err error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Detail + " (cause: " + e.Err.Error() + ")"
	}
	return e.Detail
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error {
	return e.Err
}

// Refused reports whether the error is a refusal, a problem of the caller's
// making, rather than a failure of the system: the line of the use case says
// which (TPL-0035). The switch has no default, so that the linter
// (exhaustive) asks a new Kind for its answer; the failures, and a kind that
// the switch does not know, fall through to false.
func (e *Error) Refused() bool {
	switch e.Kind {
	case KindReservationNotFound, KindUnknownRoom, KindRoomAlreadyBooked, KindVersionMismatch,
		KindIdempotencyKeyReused, KindInvalidCursor, KindForbidden:
		return true
	case KindFacilityUnavailable, KindTooManyConflicts:
	}
	return false
}

func newError(kind Kind, detail string) *Error {
	return &Error{Kind: kind, Detail: detail}
}
