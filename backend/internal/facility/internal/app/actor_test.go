package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/postgres"
)

// Only a person with the role staff may register a room, or retire one; a
// process has no roles (TPL-0030).
func TestOnlyStaffMayRegisterOrRetireARoom(t *testing.T) {
	t.Parallel()
	rules := []struct {
		name   string
		may    func(Actor) error
		detail string
	}{
		{"register a room", mayRegisterRoom, "Registering a room needs the role staff."},
		{"retire a room", mayRetireRoom, "Retiring a room needs the role staff."},
	}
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
	for _, rule := range rules {
		for _, tt := range tests {
			err := rule.may(tt.actor)
			if tt.may {
				if err != nil {
					t.Errorf("%s may not %s: %v", tt.name, rule.name, err)
				}
				continue
			}
			var business *Error
			if !errors.As(err, &business) || business.Kind != KindForbidden {
				t.Errorf("%s, %s: got %v, want the business error forbidden", tt.name, rule.name, err)
				continue
			}
			if business.Detail != rule.detail {
				t.Errorf("%s, %s: got the detail %q, want the role that it needs", tt.name, rule.name, business.Detail)
			}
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

// RetireRoom asks for the role at its start: a person without it learns so
// before the database is reached, and so whether the room exists.
func TestRetireRoomDecidesOnTheRoleFirst(t *testing.T) {
	t.Parallel()
	rooms := NewRooms(untouched{t}, time.Now)
	for _, actor := range []Actor{PersonActor("ann", nil), ProcessActor("reservation")} {
		_, err := rooms.RetireRoom(t.Context(), RetireRoomInput{Actor: actor, Room: uuid.New()})
		var business *Error
		if !errors.As(err, &business) || business.Kind != KindForbidden {
			t.Errorf("%+v: got %v, want the business error forbidden", actor, err)
		}
	}
}

// Without the mapping of its events, a retirement fails before it reaches the
// database, rather than retire a room without its event. WithMapping gives
// the mapping to a copy, and leaves the use cases that it copies as they were.
func TestRetireRoomNeedsTheMapping(t *testing.T) {
	t.Parallel()
	rooms := NewRooms(untouched{t}, time.Now)
	staff := PersonActor("ann", []string{RoleStaff})
	_, err := rooms.RetireRoom(t.Context(), RetireRoomInput{Actor: staff, Room: uuid.New()})
	if !errors.Is(err, errNoMapping) {
		t.Errorf("got %v, want the error of the missing mapping", err)
	}
	if with := rooms.WithMapping(nil); with == rooms || rooms.mapping != nil {
		t.Error("WithMapping changed the use cases that it copies")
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
