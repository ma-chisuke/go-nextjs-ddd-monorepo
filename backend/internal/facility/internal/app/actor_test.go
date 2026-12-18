package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/postgres"
)

// Only a person with the role staff may register a room; a process has no
// roles (TPL-0030).
func TestOnlyStaffMayRegisterARoom(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		actor Actor
		may   bool
	}{
		{"a person of the staff", PersonActor("ann", []string{"auditor", "staff"}), true},
		{"a person without a role", PersonActor("ann", nil), false},
		{"a person with another role", PersonActor("ann", []string{"auditor"}), false},
		{"the process of a context", ProcessActor("reservation"), false},
	}
	for _, tt := range tests {
		err := mayRegisterRoom(tt.actor)
		if tt.may {
			if err != nil {
				t.Errorf("%s may not register a room: %v", tt.name, err)
			}
			continue
		}
		var business *Error
		if !errors.As(err, &business) || business.Kind != KindForbidden {
			t.Errorf("%s: got %v, want the business error forbidden", tt.name, err)
			continue
		}
		if business.Detail != "Registering a room needs the role staff." {
			t.Errorf("%s: got the detail %q, want the role that registering needs", tt.name, business.Detail)
		}
	}
}

// untouched is a database that a use case must not reach.
type untouched struct {
	t *testing.T
}

func (u untouched) Run(context.Context, func(postgres.Querier) error) error {
	u.t.Error("the use case started a transaction")
	return nil
}

func (u untouched) ReadStale(context.Context, func(postgres.Reads) error) error {
	u.t.Error("the use case started a transaction")
	return nil
}

// RegisterRoom asks for the role at its start: a person without it learns
// so before any other rule of a room, and before the database is reached.
func TestRegisterRoomDecidesOnTheRoleFirst(t *testing.T) {
	t.Parallel()
	rooms := NewRooms(untouched{t}, time.Now)
	_, err := rooms.RegisterRoom(t.Context(), RegisterRoomInput{
		Actor:     PersonActor("ann", nil),
		Name:      "Aoba",
		Capacity:  8,
		OpenFrom:  18 * 60,
		OpenUntil: 9 * 60,
		TimeZone:  "Mars/Olympus",
	})
	var business *Error
	if !errors.As(err, &business) || business.Kind != KindForbidden {
		t.Errorf("got %v, want the business error forbidden", err)
	}
}

func TestTheActorOfAPersonAndOfAProcess(t *testing.T) {
	t.Parallel()
	person := PersonActor("ann", []string{"staff"})
	if person.ID() != "ann" || person.IsProcess() || !person.HasRole("staff") || person.HasRole("auditor") {
		t.Errorf("the person ann with the role staff is %+v", person)
	}
	process := ProcessActor("reservation")
	if process.ID() != "reservation" || !process.IsProcess() || process.HasRole("staff") {
		t.Errorf("the process of reservation is %+v", process)
	}
}
