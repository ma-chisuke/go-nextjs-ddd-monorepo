package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// The organizer of a booking is the person who books: an id of 1 to 255
// characters, and an email address, under the rules that the API document
// applied while the request named the organizer.
func TestNewOrganizer(t *testing.T) {
	t.Parallel()
	longestID := strings.Repeat("i", domain.LongestPersonID)
	// 254 characters: 64 at the left of @, and the rest at the right.
	longestEmail := strings.Repeat("l", 64) + "@" + strings.Repeat("d", domain.LongestEmail-65)
	tests := []struct {
		name      string
		id, email string
		ok        bool
	}{
		{"an id and an address", "ann", "ann@example.com", true},
		{"the shortest address", "ann", "a@b", true},
		{"the longest id", longestID, "ann@example.com", true},
		{"the longest address", "ann", longestEmail, true},
		{"an id and an address in other scripts", "아나", "아나@例え.jp", true},
		{"no id", "", "ann@example.com", false},
		{"an id one character too long", longestID + "i", "ann@example.com", false},
		{"an id of 255 characters in 510 bytes", strings.Repeat("é", domain.LongestPersonID), "ann@example.com", true},
		{"an id with U+0000", "an\x00n", "ann@example.com", false},
		{"no address", "ann", "", false},
		{"an address without @", "ann", "ann.example.com", false},
		{"an address with nothing before @", "ann", "@example.com", false},
		{"an address with nothing after @", "ann", "ann@", false},
		{"an address with two @", "ann", "ann@example@com", false},
		{"an address with a space", "ann", "ann smith@example.com", false},
		{"an address with a tab", "ann", "ann@example.com\t", false},
		{"an address with a space of another script", "ann", "ann　@example.com", false},
		{"an address with U+0000", "ann", "ann\x00@example.com", false},
		{"an address one character too long", "ann", "l" + longestEmail, false},
		{"an address of 254 characters in more bytes", "ann", strings.Repeat("é", 64) + "@" + strings.Repeat("é", domain.LongestEmail-65), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			o, err := domain.NewOrganizer(tt.id, tt.email)
			if !tt.ok {
				var business *domain.Error
				if err == nil || errors.As(err, &business) {
					t.Errorf("got %+v, %v, want an error that is no business error of the domain", o, err)
				}
				return
			}
			if err != nil || o.ID() != tt.id || o.Email() != tt.email {
				t.Errorf("got %+v, %v, want the organizer %q with the address %q", o, err, tt.id, tt.email)
			}
		})
	}
}

// The error of a refused organizer states the rule of the id or of the
// address that it breaks, and repeats neither: both are personal data.
func TestNewOrganizerErrors(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ id, email, want string }{
		{"", "secret@example.com", "the id of a person has 1 to 255 characters and no U+0000"},
		{"secret-id", "secret", "an email address has at most 254 characters, and one @ between characters that are neither @, nor white space, nor U+0000"},
	} {
		if _, err := domain.NewOrganizer(tt.id, tt.email); err == nil || err.Error() != tt.want {
			t.Errorf("got %v, want %q", err, tt.want)
		}
	}
}

// Only the organizer reschedules a reservation; the organizer, or a person
// with the role staff, cancels it. A process does neither, and nobody but
// staff touches a reservation without the id of its organizer (TPL-0030).
func TestWhoMayChangeAReservation(t *testing.T) {
	t.Parallel()
	ann := organizer(t, "ann")
	mine := domain.Restore(reservationID, roomID, on(20, 10, 0, 11, 0), 4, ann, domain.StatusConfirmed)
	// A reservation from before people signed in has the address alone.
	old := domain.Restore(reservationID, roomID, on(20, 10, 0, 11, 0), 4,
		domain.RestoreOrganizer("", "ann@example.com"), domain.StatusConfirmed)
	tests := []struct {
		name               string
		reservation        domain.Reservation
		actor              domain.Actor
		reschedule, cancel bool
	}{
		{"the organizer", mine, domain.PersonActor("ann", "ann@example.com", nil), true, true},
		{"the organizer, with another address now", mine, domain.PersonActor("ann", "ann@example.org", nil), true, true},
		{"the organizer, of the staff", mine, domain.PersonActor("ann", "ann@example.com", []string{"staff"}), true, true},
		{"another person", mine, domain.PersonActor("bob", "bob@example.com", nil), false, false},
		{"another person with the address of the organizer", mine, domain.PersonActor("bob", "ann@example.com", nil), false, false},
		{"another person of the staff", mine, domain.PersonActor("bob", "bob@example.com", []string{"staff"}), false, true},
		{"another person with another role", mine, domain.PersonActor("bob", "bob@example.com", []string{"auditor"}), false, false},
		{"a process named as the organizer", mine, domain.ProcessActor("ann"), false, false},
		{"a process", mine, domain.ProcessActor("notification"), false, false},
		{"a person, on a reservation without the id of its organizer", old, domain.PersonActor("ann", "ann@example.com", nil), false, false},
		{"a person without an id, on a reservation without the id of its organizer", old, domain.PersonActor("", "ann@example.com", nil), false, false},
		{"staff, on a reservation without the id of its organizer", old, domain.PersonActor("bob", "bob@example.com", []string{"staff"}), false, true},
		{"a process without a name, on a reservation without the id of its organizer", old, domain.ProcessActor(""), false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			check := func(operation string, err error, may bool) {
				t.Helper()
				if may {
					if err != nil {
						t.Errorf("%s: got %v, want the actor to be allowed", operation, err)
					}
					return
				}
				wantKind(t, err, domain.KindNotTheOrganizer)
			}
			check("reschedule", tt.reservation.MayReschedule(tt.actor), tt.reschedule)
			check("cancel", tt.reservation.MayCancel(tt.actor), tt.cancel)
		})
	}
}

// A refusal says what the actor would need, and tells a reservation without
// the id of its organizer from one of another person.
func TestWhoMayChangeAReservationDetails(t *testing.T) {
	t.Parallel()
	mine := domain.Restore(reservationID, roomID, on(20, 10, 0, 11, 0), 4, organizer(t, "ann"), domain.StatusConfirmed)
	old := domain.Restore(reservationID, roomID, on(20, 10, 0, 11, 0), 4,
		domain.RestoreOrganizer("", "ann@example.com"), domain.StatusConfirmed)
	bob := domain.PersonActor("bob", "bob@example.com", nil)
	for _, tt := range []struct {
		name string
		err  error
		want string
	}{
		{"rescheduling the reservation of another person", mine.MayReschedule(bob), "Only the organizer of the reservation reschedules it."},
		{"rescheduling a reservation without the id of its organizer", old.MayReschedule(bob), "The reservation was booked before people signed in to book, so it has no organizer who may reschedule it."},
		{"cancelling the reservation of another person", mine.MayCancel(bob), "Only the organizer of the reservation, or a person with the role staff, cancels it."},
		{"cancelling a reservation without the id of its organizer", old.MayCancel(bob), "The reservation was booked before people signed in to book: only a person with the role staff cancels it."},
	} {
		if tt.err == nil || tt.err.Error() != tt.want {
			t.Errorf("%s: got %v, want %q", tt.name, tt.err, tt.want)
		}
	}
}

// organizer returns the person with the id, at example.com, as an organizer.
func organizer(t *testing.T, id string) domain.Organizer {
	t.Helper()
	o, err := domain.NewOrganizer(id, id+"@example.com")
	if err != nil {
		t.Fatal(err)
	}
	return o
}
