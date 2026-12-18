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
