package domain_test

import (
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// An actor is a person, with an id and roles, or the process of a context,
// which has no roles (TPL-0030).
func TestActor(t *testing.T) {
	t.Parallel()
	person := domain.PersonActor("ann", []string{"staff"})
	if person.ID() != "ann" || person.IsProcess() {
		t.Errorf("the person ann is %+v", person)
	}
	if !person.HasRole("staff") || person.HasRole("auditor") {
		t.Errorf("the person with the role staff has the roles %+v", person)
	}
	if domain.PersonActor("ann", nil).HasRole("staff") {
		t.Error("a person without a role has the role staff")
	}

	process := domain.ProcessActor("notification")
	if process.ID() != "notification" || !process.IsProcess() || process.HasRole("staff") {
		t.Errorf("the process of notification is %+v", process)
	}
}
