//go:build integration

package reservation

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres/postgrestest"
)

// newFacility starts a stand-in for the Facility API that knows one room, and
// returns its URL and the id of the room. The room is open from 09:00 to
// 18:00 in Tokyo, for eight people.
func newFacility(t *testing.T) (string, string) {
	t.Helper()
	room := uuid.NewString()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rooms/"+room {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id": "` + room + `", "name": "Aoba", "capacity": 8, "openFrom": "09:00", "openUntil": "18:00",
			"timeZone": "Asia/Tokyo", "createdAt": "2026-11-18T09:00:00Z"}`))
	}))
	t.Cleanup(server.Close)
	return server.URL, room
}

// Over the database, a booking that succeeds names the reservation that it
// made; one that the rules refuse names none, and so does one that fails
// because Facility does not answer, a business error of the system's making.
func TestTheLineOfABookingSaysHowItEnded(t *testing.T) {
	t.Parallel()
	db := platformpostgres.NewDB(postgrestest.Open(t, "reservation"))
	facility, room := newFacility(t)
	client, log := newAPI(t, db, facility)
	res := client.Do(http.MethodPost, "/reservations", newReservation(room, "2030-01-15"), apitest.Header("Idempotency-Key", uuid.NewString()))
	if res.Status != http.StatusCreated {
		t.Fatalf("got status %d, want 201\n%s", res.Status, res.Body)
	}
	reservation := strings.TrimPrefix(res.Header.Get("Location"), "/reservations/")
	wantLine(t, log, map[string]any{
		logging.UseCaseKey: "BookRoom", logging.ActorKindKey: logging.ActorPerson, logging.ActorIDKey: apitest.PersonID,
		logging.AggregateIDKey: reservation, logging.OutcomeKey: logging.OutcomeSucceeded,
	})

	// The room is taken for the period now: the rules refuse a second
	// booking of it.
	log.Reset()
	res = client.Do(http.MethodPost, "/reservations", newReservation(room, "2030-01-15"), apitest.Header("Idempotency-Key", uuid.NewString()))
	if res.Status != http.StatusConflict {
		t.Fatalf("got status %d, want 409\n%s", res.Status, res.Body)
	}
	line := wantLine(t, log, map[string]any{logging.UseCaseKey: "BookRoom", logging.OutcomeKey: logging.OutcomeRefused})
	if _, ok := line[logging.AggregateIDKey]; ok {
		t.Errorf("the line of a refused booking names a reservation: %v", line)
	}

	// Facility does not answer.
	away, awayLog := newAPI(t, db, "http://127.0.0.1:1")
	res = away.Do(http.MethodPost, "/reservations", newReservation(room, "2030-01-16"), apitest.Header("Idempotency-Key", uuid.NewString()))
	if res.Status != http.StatusServiceUnavailable {
		t.Fatalf("got status %d, want 503\n%s", res.Status, res.Body)
	}
	wantLine(t, awayLog, map[string]any{logging.UseCaseKey: "BookRoom", logging.OutcomeKey: logging.OutcomeFailed})
}
