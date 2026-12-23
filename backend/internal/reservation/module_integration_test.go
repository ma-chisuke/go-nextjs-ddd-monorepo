//go:build integration

package reservation

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres/postgrestest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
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

// lockedBuffer is a log that two runs write at the same time.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// take returns what the log holds, and empties it.
func (b *lockedBuffer) take() *bytes.Buffer {
	b.mu.Lock()
	defer b.mu.Unlock()
	taken := bytes.NewBuffer(bytes.Clone(b.buf.Bytes()))
	b.buf.Reset()
	return taken
}

// Two runs of summarize-usage at the same moment, as job.RunTask runs them
// in the mode job of the command, over the database: the second finds the
// lock of the job taken, does nothing, and ends without an error, and the
// first summarizes the usage once, with the line of its use case. A run
// after them works again (TPL-0036).
func TestTwoRunsOfTheSummaryOfTheUsageWorkOnce(t *testing.T) {
	t.Parallel()
	pool := postgrestest.Open(t, "reservation")
	db := platformpostgres.NewDB(pool)
	// The runs summarize the days before now, over what other tests left in
	// the database: delete the rows of those days when the test ends.
	now := time.Now().UTC()
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM room_usage WHERE day BETWEEN $1 AND $2",
			now.AddDate(0, 0, -app.UsageDays-1), now); err != nil {
			t.Errorf("delete the usage that the runs wrote: %v", err)
		}
	})
	var log lockedBuffer
	logger := slog.New(slog.NewJSONHandler(&log, nil))
	summarize, err := NewUsageSummary(ConsumerDeps{DB: db, Logger: logger, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	// A name of its own for the lock: every checkout of the machine runs
	// its tests on the same database.
	name := "summarize-usage-" + uuid.NewString()[:8]
	started, release := make(chan struct{}), make(chan struct{})
	first := true
	handlers := map[string]job.Handler{name: func(ctx context.Context, inv job.Invocation) (job.Outcome, error) {
		if first {
			first = false
			close(started)
			<-release
		}
		return summarize(ctx, inv)
	}}
	lock := platformpostgres.JobLock(db)

	firstRun := make(chan error, 1)
	go func() { firstRun <- job.RunTask(context.Background(), "reservation", name, handlers, lock, logger) }()
	select {
	case <-started:
	case err := <-firstRun:
		t.Fatalf("the first run ended before its work: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the first run did not reach its work within 10 seconds")
	}
	if err := job.RunTask(t.Context(), "reservation", name, handlers, lock, logger); err != nil {
		t.Errorf("a run while the first holds the lock = %v, want nil", err)
	}
	second := log.take()
	if !strings.Contains(second.String(), "another run of the job held its lock") || len(useCaseLines(t, second)) != 0 {
		t.Errorf("the run while the lock is taken logged\n%s\nwant the line about the lock, and no line of a use case", second)
	}
	close(release)
	if err := <-firstRun; err != nil {
		t.Fatalf("the first run = %v, want nil", err)
	}
	ran := log.take()
	wantLine(t, ran, map[string]any{
		logging.UseCaseKey: "SummarizeUsage", logging.ActorKindKey: logging.ActorProcess, logging.ActorIDKey: "reservation",
		logging.OutcomeKey: logging.OutcomeSucceeded,
	})
	for _, line := range []string{"the usage of the rooms was summarized", `"msg":"the job ran"`} {
		if !strings.Contains(ran.String(), line) {
			t.Errorf("the first run did not log %q:\n%s", line, ran)
		}
	}

	if err := job.RunTask(t.Context(), "reservation", name, handlers, lock, logger); err != nil {
		t.Errorf("a run after the others = %v, want nil", err)
	}
	wantLine(t, log.take(), map[string]any{logging.UseCaseKey: "SummarizeUsage", logging.OutcomeKey: logging.OutcomeSucceeded})
}
