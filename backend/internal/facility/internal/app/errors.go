package app

// Kind is a kind of business error of the Facility context. The HTTP adapter
// maps every Kind to a problem, and the linter (exhaustive) fails when a
// Kind is added without its mapping (TPL-0008).
type Kind int

// The kinds of business error.
const (
	// KindRoomNotFound: no room has the given id.
	KindRoomNotFound Kind = iota + 1
	// KindRoomNameTaken: another room has the name.
	KindRoomNameTaken
	// KindInvalidOpeningHours: the room would close before it opens.
	KindInvalidOpeningHours
	// KindUnknownTimeZone: the time zone is not an IANA time zone.
	KindUnknownTimeZone
	// KindInvalidCursor: the cursor did not come from this API.
	KindInvalidCursor
	// KindTooManyConflicts: each run of the function of the use case met a
	// conflict with another transaction, and the runs are used up.
	KindTooManyConflicts
	// KindForbidden: the actor may not run the use case, such as a person
	// without the role staff who registers a room (TPL-0030).
	KindForbidden
	// KindRoomRetired: the room was retired already, and a room is retired
	// once.
	KindRoomRetired
)

// Kinds lists every Kind, for tests that must cover all of them.
func Kinds() []Kind {
	return []Kind{
		KindRoomNotFound, KindRoomNameTaken, KindInvalidOpeningHours, KindUnknownTimeZone, KindInvalidCursor,
		KindTooManyConflicts, KindForbidden, KindRoomRetired,
	}
}

// Error is a business error: the request was understood and a rule of the
// business rejects it.
type Error struct {
	Kind   Kind
	Detail string
}

func (e *Error) Error() string {
	return e.Detail
}

// Refused reports whether the error is a refusal, a problem of the caller's
// making, rather than a failure of the system: the line of the use case says
// which (TPL-0035). The switch has no default, so that the linter
// (exhaustive) asks a new Kind for its answer; the failures, and a kind that
// the switch does not know, fall through to false.
func (e *Error) Refused() bool {
	switch e.Kind {
	case KindRoomNotFound, KindRoomNameTaken, KindInvalidOpeningHours, KindUnknownTimeZone, KindInvalidCursor, KindForbidden,
		KindRoomRetired:
		return true
	case KindTooManyConflicts:
	}
	return false
}

func newError(kind Kind, detail string) *Error {
	return &Error{Kind: kind, Detail: detail}
}
