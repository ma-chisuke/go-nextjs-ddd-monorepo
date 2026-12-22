//go:build integration

package facility

import (
	"context"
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

// Over the database, a retirement names the room that it retired, and so does
// a second one, which the rules refuse. The room and its event are deleted
// when the test ends.
func TestTheLineOfARetirementNamesTheRoom(t *testing.T) {
	t.Parallel()
	pool := postgrestest.Open(t, "facility")
	client, log := newAPI(t, platformpostgres.NewDB(pool))
	staff := client.As(staffID, "staff")
	res := staff.Do(http.MethodPost, "/rooms", newRoom("Room "+uuid.NewString()))
	if res.Status != http.StatusCreated {
		t.Fatalf("got status %d, want 201\n%s", res.Status, res.Body)
	}
	room := strings.TrimPrefix(res.Header.Get("Location"), "/rooms/")
	t.Cleanup(func() {
		for _, statement := range []string{"DELETE FROM outbox WHERE subject = $1", "DELETE FROM rooms WHERE id = $1::uuid"} {
			if _, err := pool.Exec(context.Background(), statement, room); err != nil {
				t.Errorf("cannot delete the rows of the test: %v", err)
			}
		}
	})

	for _, want := range []struct {
		status  int
		outcome string
	}{{http.StatusOK, logging.OutcomeSucceeded}, {http.StatusConflict, logging.OutcomeRefused}} {
		log.Reset()
		if res := staff.Do(http.MethodPost, "/rooms/"+room+"/retirement", nil); res.Status != want.status {
			t.Fatalf("got status %d, want %d\n%s", res.Status, want.status, res.Body)
		}
		wantLine(t, log, map[string]any{
			logging.UseCaseKey: "RetireRoom", logging.ActorKindKey: logging.ActorPerson, logging.ActorIDKey: staffID,
			logging.AggregateIDKey: room, logging.OutcomeKey: want.outcome,
		})
	}
}
