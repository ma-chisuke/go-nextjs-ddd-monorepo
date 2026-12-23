package reservation

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/usecase"
	eventadapter "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/event"
	reservationhttp "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/http"
)

// The wiring gives the directory of Facility a timeout that the directory
// accepts: one that leaves a request of the API time to answer when Facility
// does not (TPL-0033). With another, the API would not start.
func TestNewHandlerWiresTheAPI(t *testing.T) {
	t.Parallel()
	handler, err := NewHandler(Deps{
		Logger:         slog.New(slog.DiscardHandler),
		Now:            time.Now,
		FacilityAPIURL: "http://facility:8080",
		PublicKeys:     apitest.PublicKeys(t),
		Signer:         apitest.Signer(t, "reservation"),
	})
	if err != nil || handler == nil {
		t.Fatalf("got the handler %v and the error %v, want a handler", handler, err)
	}
}

// newAPI returns a client of the API that NewHandler wires over db and the
// Facility API at facilityURL, and the log of the API.
func newAPI(t *testing.T, db *platformpostgres.DB, facilityURL string) (*apitest.Client, *bytes.Buffer) {
	t.Helper()
	var log bytes.Buffer
	handler, err := NewHandler(Deps{
		DB:             db,
		Logger:         slog.New(slog.NewJSONHandler(&log, nil)),
		Now:            time.Now,
		FacilityAPIURL: facilityURL,
		PublicKeys:     apitest.PublicKeys(t),
		Signer:         apitest.Signer(t, "reservation"),
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := reservationhttp.Document()
	if err != nil {
		t.Fatal(err)
	}
	return apitest.New(t, doc, handler, "reservation"), &log
}

// useCaseLines returns the lines of the use cases in a log.
func useCaseLines(t *testing.T, log *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for line := range strings.Lines(log.String()) {
		var fields map[string]any
		if err := json.Unmarshal([]byte(line), &fields); err != nil {
			t.Fatalf("%v in the log:\n%s", err, log.String())
		}
		if fields["msg"] == usecase.Message {
			lines = append(lines, fields)
		}
	}
	return lines
}

// wantLine checks that the log holds the line of one use case, with the
// fields of want, and returns it.
func wantLine(t *testing.T, log *bytes.Buffer, want map[string]any) map[string]any {
	t.Helper()
	lines := useCaseLines(t, log)
	if len(lines) != 1 {
		t.Fatalf("the log holds %d lines of a use case, want 1:\n%s", len(lines), log.String())
	}
	for key, value := range want {
		if lines[0][key] != value {
			t.Errorf("the line has %s = %v, want %v:\n%s", key, lines[0][key], value, log.String())
		}
	}
	return lines[0]
}

// newReservation is the body of a booking of the room.
func newReservation(room, day string) map[string]any {
	return map[string]any{"roomId": room, "startsAt": day + "T10:00:00+09:00", "endsAt": day + "T11:00:00+09:00", "attendees": 4}
}

// The use cases that change a reservation write the line of who did what,
// with the reservation that they were asked to change. The database does not
// answer, so each one fails; a use case that reads writes no line.
func TestTheUseCasesWriteTheirLines(t *testing.T) {
	t.Parallel()
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	const reservation = "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a"
	tests := []struct {
		useCase, method, target string
		body                    any
		options                 []apitest.Option
		// aggregate is the reservation that the line names, if any.
		aggregate any
	}{
		{"BookRoom", http.MethodPost, "/reservations", newReservation(reservation, "2026-11-20"),
			[]apitest.Option{apitest.Header("Idempotency-Key", "k1")}, nil},
		{"RescheduleReservation", http.MethodPatch, "/reservations/" + reservation, map[string]any{"attendees": 2},
			[]apitest.Option{apitest.Header("If-Match", `"1"`)}, reservation},
		{"CancelReservation", http.MethodPost, "/reservations/" + reservation + "/cancellation", nil,
			[]apitest.Option{apitest.Header("If-Match", `"1"`)}, reservation},
	}
	for _, tt := range tests {
		t.Run(tt.useCase, func(t *testing.T) {
			t.Parallel()
			client, log := newAPI(t, platformpostgres.NewDB(pool), "http://127.0.0.1:1")
			if res := client.Do(tt.method, tt.target, tt.body, tt.options...); res.Status < http.StatusInternalServerError {
				t.Fatalf("got status %d, want a failure\n%s", res.Status, res.Body)
			}
			line := wantLine(t, log, map[string]any{
				logging.UseCaseKey: tt.useCase, logging.ActorKindKey: logging.ActorPerson, logging.ActorIDKey: apitest.PersonID,
				logging.OutcomeKey: logging.OutcomeFailed, "level": "INFO",
			})
			if line[logging.AggregateIDKey] != tt.aggregate {
				t.Errorf("the line names the reservation %v, want %v", line[logging.AggregateIDKey], tt.aggregate)
			}
		})
	}
	t.Run("reading", func(t *testing.T) {
		t.Parallel()
		client, log := newAPI(t, platformpostgres.NewDB(pool), "http://127.0.0.1:1")
		client.Do(http.MethodGet, "/reservations/"+reservation, nil)
		client.Do(http.MethodGet, "/reservations", nil)
		if lines := useCaseLines(t, log); len(lines) != 0 {
			t.Errorf("the use cases that read wrote %v", lines)
		}
	})
}

// The handler that NewEventHandler wires is the handler of adapter/event: it
// answers an event of a type that Reservation does not receive with its
// error, before the database is needed.
func TestTheEventHandlerHandlesEvents(t *testing.T) {
	t.Parallel()
	handler, err := NewEventHandler(ConsumerDeps{Logger: slog.New(slog.DiscardHandler), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	e, err := event.New(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), event.Source("facility"), "facility.RoomRegistered.v1",
		"0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f", event.Sequence(1), time.Now(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := handler(t.Context(), e); !errors.Is(err, eventadapter.ErrUnknownType) {
		t.Errorf("the handler = %v, want eventadapter.ErrUnknownType", err)
	}
}

// RetireRoom writes its line as the process of Reservation, with the
// envelope of its event and the room that was retired: one line for the
// event, however many reservations it cancels. The database is not there, so
// it fails.
func TestTheLineOfARetirement(t *testing.T) {
	t.Parallel()
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var log bytes.Buffer
	handler, err := NewEventHandler(ConsumerDeps{DB: platformpostgres.NewDB(pool), Logger: slog.New(slog.NewJSONHandler(&log, nil)), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	const room = "0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f"
	e, err := event.New(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), event.Source("facility"), "facility.RoomRetired.v1", room,
		event.Sequence(2), time.Now(), json.RawMessage(`{"roomId": "`+room+`", "retiredAt": "2026-11-20T00:00:00Z"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := handler(t.Context(), e); err == nil {
		t.Fatal("the handler retired the room without a database")
	}
	wantLine(t, &log, map[string]any{
		logging.UseCaseKey: "RetireRoom", logging.ActorKindKey: logging.ActorProcess, logging.ActorIDKey: "reservation",
		logging.EventIDKey: e.ID.String(), logging.EventTypeKey: "facility.RoomRetired.v1", logging.FactIDKey: e.FactID.String(),
		logging.AggregateIDKey: room, logging.OutcomeKey: logging.OutcomeFailed,
	})
}

// SummarizeUsage writes its line as the process of Reservation, without an
// aggregate or an envelope: a run of the way task has no invocation in an
// inbox. The database is not there, so the run fails.
func TestTheLineOfASummaryOfTheUsage(t *testing.T) {
	t.Parallel()
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var log bytes.Buffer
	handler, err := NewUsageSummary(ConsumerDeps{DB: platformpostgres.NewDB(pool), Logger: slog.New(slog.NewJSONHandler(&log, nil)), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	run := job.Invocation{Context: "reservation", Job: "summarize-usage", ScheduledTime: time.Now().UTC().Truncate(time.Second)}
	if _, err := handler(t.Context(), run); err == nil {
		t.Fatal("the handler summarized the usage without a database")
	}
	line := wantLine(t, &log, map[string]any{
		logging.UseCaseKey: "SummarizeUsage", logging.ActorKindKey: logging.ActorProcess, logging.ActorIDKey: "reservation",
		logging.OutcomeKey: logging.OutcomeFailed,
	})
	for _, key := range []string{logging.AggregateIDKey, logging.FactIDKey, logging.EventIDKey} {
		if _, ok := line[key]; ok {
			t.Errorf("the line of the summary names %s: %v", key, line)
		}
	}
}
