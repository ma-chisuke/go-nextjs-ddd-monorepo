//go:build integration

package facility

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres/postgrestest"
)

// Over the database, a registration that succeeds names the room that it
// made, and one that a rule refuses names none.
func TestTheLineOfARegistrationNamesTheRoom(t *testing.T) {
	t.Parallel()
	client, log := newAPI(t, platformpostgres.NewDB(postgrestest.Open(t, "facility")))
	staff := client.As(staffID, "staff")
	name := "Room " + uuid.NewString()
	res := staff.Do(http.MethodPost, "/rooms", newRoom(name))
	if res.Status != http.StatusCreated {
		t.Fatalf("got status %d, want 201\n%s", res.Status, res.Body)
	}
	room := strings.TrimPrefix(res.Header.Get("Location"), "/rooms/")
	wantLine(t, log, map[string]any{
		logging.UseCaseKey: "RegisterRoom", logging.ActorKindKey: logging.ActorPerson, logging.ActorIDKey: staffID,
		logging.AggregateIDKey: room, logging.OutcomeKey: logging.OutcomeSucceeded,
	})

	// The name is taken now: the rules refuse a second room of that name.
	log.Reset()
	if res := staff.Do(http.MethodPost, "/rooms", newRoom(name)); res.Status != http.StatusConflict {
		t.Fatalf("got status %d, want 409\n%s", res.Status, res.Body)
	}
	line := wantLine(t, log, map[string]any{logging.UseCaseKey: "RegisterRoom", logging.OutcomeKey: logging.OutcomeRefused})
	if _, ok := line[logging.AggregateIDKey]; ok {
		t.Errorf("the line of a refused registration names a room: %v", line)
	}
}
