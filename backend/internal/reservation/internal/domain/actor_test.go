package domain_test

import (
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// An actor is a person, with an id, an email address, and roles, or the
// process of a context, which has no address and no roles (TPL-0030).
func TestActor(t *testing.T) {
	t.Parallel()
	person := domain.PersonActor("ann", "ann@example.com", []string{domain.RoleStaff})
	if person.ID() != "ann" || person.Email() != "ann@example.com" || person.IsProcess() {
		t.Errorf("the person ann is %+v", person)
	}
	if !person.HasRole("staff") || person.HasRole("auditor") {
		t.Errorf("the person with the role staff has the roles %+v", person)
	}
	if domain.PersonActor("ann", "ann@example.com", nil).HasRole(domain.RoleStaff) {
		t.Error("a person without a role has the role staff")
	}

	process := domain.ProcessActor("notification")
	if process.ID() != "notification" || process.Email() != "" || !process.IsProcess() || process.HasRole(domain.RoleStaff) {
		t.Errorf("the process of notification is %+v", process)
	}
}
