package http

import (
	"context"
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
)

// The operations build the actor of a use case from the verified caller of
// the request, and fail without one: every operation needs a token, so a
// request without a caller is a bug, which answers 500.
func TestTheActorIsTheCaller(t *testing.T) {
	t.Parallel()
	if _, err := actor(context.Background()); err == nil {
		t.Error("a request without a caller has an actor")
	}

	person, err := actor(apitoken.WithCaller(context.Background(),
		apitoken.Caller{Kind: apitoken.Person, ID: "someone", Email: "someone@example.com", Roles: []string{"staff"}}))
	if err != nil {
		t.Fatal(err)
	}
	if person.ID() != "someone" || person.Email() != "someone@example.com" || person.IsProcess() || !person.HasRole("staff") {
		t.Errorf("the person someone with the address and the role staff became %+v", person)
	}

	process, err := actor(apitoken.WithCaller(context.Background(),
		apitoken.Caller{Kind: apitoken.Process, ID: "notification", Roles: []string{}}))
	if err != nil {
		t.Fatal(err)
	}
	if process.ID() != "notification" || process.Email() != "" || !process.IsProcess() || process.HasRole("staff") {
		t.Errorf("the process of notification became %+v", process)
	}
}
