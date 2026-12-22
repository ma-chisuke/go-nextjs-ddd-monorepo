package facility

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	facilityhttp "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/http"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/usecase"
)

// staffID is the person of the staff in whose name the tests register rooms.
const staffID = "staff-1"

// newRoom is the body of a registration.
func newRoom(name string) map[string]any {
	return map[string]any{"name": name, "capacity": 8, "openFrom": "09:00", "openUntil": "18:00", "timeZone": "Asia/Tokyo"}
}

// newAPI returns a client of the API that NewHandler wires over db, and the
// log of the API.
func newAPI(t *testing.T, db *platformpostgres.DB) (*apitest.Client, *bytes.Buffer) {
	t.Helper()
	var log bytes.Buffer
	handler, err := NewHandler(Deps{
		DB:         db,
		Logger:     slog.New(slog.NewJSONHandler(&log, nil)),
		Now:        time.Now,
		PublicKeys: apitest.PublicKeys(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := facilityhttp.Document()
	if err != nil {
		t.Fatal(err)
	}
	return apitest.New(t, doc, handler, "facility"), &log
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

// unreachable returns a database that no request reaches.
func unreachable(t *testing.T) *platformpostgres.DB {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return platformpostgres.NewDB(pool)
}

// The registration and the retirement of a room write the line of who did
// what: refused for a person without the role staff, failed when the
// database does not answer. A use case that reads writes none.
func TestTheUseCasesWriteTheirLines(t *testing.T) {
	t.Parallel()
	t.Run("refused", func(t *testing.T) {
		t.Parallel()
		client, log := newAPI(t, unreachable(t))
		if res := client.As("guest-1").Do(http.MethodPost, "/rooms", newRoom("Aoba")); res.Status != http.StatusForbidden {
			t.Fatalf("got status %d, want 403\n%s", res.Status, res.Body)
		}
		line := wantLine(t, log, map[string]any{
			logging.UseCaseKey: "RegisterRoom", logging.ActorKindKey: logging.ActorPerson, logging.ActorIDKey: "guest-1",
			logging.OutcomeKey: logging.OutcomeRefused, "level": "INFO",
		})
		if _, ok := line[logging.AggregateIDKey]; ok {
			t.Errorf("the line of a refused registration names a room: %v", line)
		}
	})
	t.Run("failed", func(t *testing.T) {
		t.Parallel()
		client, log := newAPI(t, unreachable(t))
		if res := client.As(staffID, "staff").Do(http.MethodPost, "/rooms", newRoom("Aoba")); res.Status != http.StatusInternalServerError {
			t.Fatalf("got status %d, want 500\n%s", res.Status, res.Body)
		}
		wantLine(t, log, map[string]any{
			logging.UseCaseKey: "RegisterRoom", logging.ActorKindKey: logging.ActorPerson, logging.ActorIDKey: staffID,
			logging.OutcomeKey: logging.OutcomeFailed, "level": "INFO",
		})
		// The error keeps its own line.
		if !strings.Contains(log.String(), `"level":"ERROR","msg":"operation failed"`) {
			t.Errorf("the error has no line of its own:\n%s", log.String())
		}
	})
	t.Run("retirement refused", func(t *testing.T) {
		t.Parallel()
		client, log := newAPI(t, unreachable(t))
		room := "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a"
		if res := client.As("guest-1").Do(http.MethodPost, "/rooms/"+room+"/retirement", nil); res.Status != http.StatusForbidden {
			t.Fatalf("got status %d, want 403\n%s", res.Status, res.Body)
		}
		wantLine(t, log, map[string]any{
			logging.UseCaseKey: "RetireRoom", logging.ActorKindKey: logging.ActorPerson, logging.ActorIDKey: "guest-1",
			logging.AggregateIDKey: room, logging.OutcomeKey: logging.OutcomeRefused, "level": "INFO",
		})
	})
	t.Run("retirement failed", func(t *testing.T) {
		t.Parallel()
		client, log := newAPI(t, unreachable(t))
		room := "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a"
		if res := client.As(staffID, "staff").Do(http.MethodPost, "/rooms/"+room+"/retirement", nil); res.Status != http.StatusInternalServerError {
			t.Fatalf("got status %d, want 500\n%s", res.Status, res.Body)
		}
		wantLine(t, log, map[string]any{
			logging.UseCaseKey: "RetireRoom", logging.ActorKindKey: logging.ActorPerson, logging.ActorIDKey: staffID,
			logging.AggregateIDKey: room, logging.OutcomeKey: logging.OutcomeFailed, "level": "INFO",
		})
	})
	t.Run("reading", func(t *testing.T) {
		t.Parallel()
		client, log := newAPI(t, unreachable(t))
		client.As(staffID, "staff").Do(http.MethodGet, "/rooms/0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a", nil)
		client.As(staffID, "staff").Do(http.MethodGet, "/rooms", nil)
		if lines := useCaseLines(t, log); len(lines) != 0 {
			t.Errorf("the use cases that read wrote %v", lines)
		}
	})
}
