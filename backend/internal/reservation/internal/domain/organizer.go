package domain

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The bounds of what a reservation keeps of its organizer.
const (
	// LongestPersonID is the most characters of the id of a person, which
	// the provider with which people sign in gives: OpenID Connect allows
	// at most 255 ASCII characters for its subject.
	LongestPersonID = 255
	// LongestEmail is the most characters of an email address (RFC 5321).
	LongestEmail = 254
)

// Organizer is the person who booked a reservation, as the reservation keeps
// them: the id of the person, which the provider with which people sign in
// gives, and the email address at the time of the booking, to which the
// mails about the reservation go. A reservation from before people signed in
// to book has the address alone, and no id (TPL-0030).
type Organizer struct {
	id    string
	email string
}

// NewOrganizer returns the person with the id and the email address as the
// organizer of a new booking. The id has 1 to LongestPersonID characters and
// no U+0000. The address has at most LongestEmail characters, and one @
// between characters that are neither @, nor white space, nor U+0000: the
// rules that the API document applied while a request named the organizer.
//
// Both come from the token of the person who books, not from the request, so
// a value that breaks these rules is no business error of the request, and
// the error is no Error of a Kind: the use case decides that the person may
// not book. The error states the rule that the value breaks, and does not
// repeat the value, which is personal data.
func NewOrganizer(id, email string) (Organizer, error) {
	if n := utf8.RuneCountInString(id); n == 0 || n > LongestPersonID || strings.ContainsRune(id, 0) {
		return Organizer{}, fmt.Errorf("the id of a person has 1 to %d characters and no U+0000", LongestPersonID)
	}
	if !isEmailAddress(email) {
		return Organizer{}, fmt.Errorf(
			"an email address has at most %d characters, and one @ between characters that are neither @, nor white space, nor U+0000",
			LongestEmail)
	}
	return Organizer{id: id, email: email}, nil
}

// RestoreOrganizer rebuilds the organizer of a reservation that was booked
// before, from what the store holds, and checks no rule. id is "" for a
// reservation from before people signed in to book.
func RestoreOrganizer(id, email string) Organizer {
	return Organizer{id: id, email: email}
}

// ID returns the id of the person who booked, or "" for a reservation from
// before people signed in to book.
func (o Organizer) ID() string { return o.id }

// Email returns the email address of the organizer at the time of the
// booking.
func (o Organizer) Email() string { return o.email }

// isEmailAddress reports whether s has at most LongestEmail characters, and
// one @ between characters that are neither @, nor white space, nor U+0000.
func isEmailAddress(s string) bool {
	// Without @, Cut leaves the domain empty.
	local, domain, _ := strings.Cut(s, "@")
	return local != "" && domain != "" && !strings.Contains(domain, "@") &&
		utf8.RuneCountInString(s) <= LongestEmail &&
		!strings.ContainsFunc(s, func(r rune) bool { return r == 0 || unicode.IsSpace(r) })
}

// MayReschedule decides whether the actor may reschedule the reservation: its
// organizer alone may (TPL-0030). A person with the role staff may not
// reschedule the reservation of another person, a process reschedules
// nothing, and nobody reschedules a reservation from before people signed in
// to book, which has no organizer id.
//
// The rule needs the reservation, so a use case asks it as soon as it has
// read the reservation, before any other rule about it: an actor who may not
// change the reservation learns nothing more of it than what reading it
// shows.
func (r Reservation) MayReschedule(actor Actor) error {
	switch {
	case r.organizedBy(actor):
		return nil
	case r.organizer.id == "":
		return newError(KindNotTheOrganizer,
			"The reservation was booked before people signed in to book, so it has no organizer who may reschedule it.")
	}
	return newError(KindNotTheOrganizer, "Only the organizer of the reservation reschedules it.")
}

// MayCancel decides whether the actor may cancel the reservation: its
// organizer may, and so may a person with the role RoleStaff, also when the
// reservation is of another person or has no organizer id (TPL-0030). A
// process cancels nothing. A use case asks it as it asks MayReschedule.
func (r Reservation) MayCancel(actor Actor) error {
	switch {
	case r.organizedBy(actor) || actor.HasRole(RoleStaff):
		return nil
	case r.organizer.id == "":
		return newError(KindNotTheOrganizer,
			"The reservation was booked before people signed in to book: only a person with the role "+RoleStaff+" cancels it.")
	}
	return newError(KindNotTheOrganizer,
		"Only the organizer of the reservation, or a person with the role "+RoleStaff+", cancels it.")
}

// organizedBy reports whether the actor is the person who booked the
// reservation. A process is no person, whatever its name, and a reservation
// without an organizer id was booked by nobody whom an actor names.
func (r Reservation) organizedBy(actor Actor) bool {
	return !actor.IsProcess() && r.organizer.id != "" && actor.ID() == r.organizer.id
}
