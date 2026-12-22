//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/adapter/postgres"
)

// The instants of the facts of this test: long before the facts of the other
// tests, which the inbox records at the time of the test, so that the
// deletion leaves those alone.
var (
	oldFact   = time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)
	forgetAt  = time.Date(2000, time.June, 1, 0, 0, 0, 0, time.UTC)
	youngFact = time.Date(2000, time.December, 1, 0, 0, 0, 0, time.UTC)
)

// handled records a fact of the type in the inbox as handled at the instant,
// and returns its id. The row goes when the test ends.
func handled(t *testing.T, pool *pgxpool.Pool, eventType string, at time.Time) string {
	t.Helper()
	id := newUUID(t)
	if _, err := pool.Exec(t.Context(), "INSERT INTO inbox (fact_id, event_id, event_type, handled_at) VALUES ($1, $2, $3, $4)",
		id, newUUID(t), eventType, at); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM inbox WHERE fact_id = $1", id); err != nil {
			t.Errorf("cannot delete the fact of the test: %v", err)
		}
	})
	return id.String()
}

// inInbox reports whether the inbox holds the fact.
func inInbox(t *testing.T, pool *pgxpool.Pool, id string) bool {
	t.Helper()
	var n int
	err := pool.QueryRow(t.Context(), "SELECT 1 FROM inbox WHERE fact_id = $1", id).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return true
}

// The timer of the consumer deletes the fact of an invocation of a job once
// it is older than job.InvocationRetention, and keeps a younger one, and the
// fact of an event however old it is (TPL-0036).
func TestThePrunerForgetsTheOldInvocationsOfTheJobs(t *testing.T) {
	t.Parallel()
	_, _, pool := newStore(t)
	old := handled(t, pool, job.Type("reservation", newJob(t)), oldFact)
	young := handled(t, pool, job.Type("reservation", newJob(t)), youngFact)
	retired := handled(t, pool, "facility.RoomRetired.v1", oldFact)
	other := handled(t, pool, job.Type("facility", newJob(t)), oldFact)

	ctx, cancel := context.WithCancel(t.Context())
	forget := postgres.ForgetInvocations(platformpostgres.NewDB(pool))
	var deleted int64
	var log bytes.Buffer
	pruner := job.NewInvocationPruner("reservation", process, func(ctx context.Context, prefix string, before time.Time) (int64, error) {
		defer cancel()
		n, err := forget(ctx, prefix, before)
		deleted = n
		return n, err
	}, slog.New(slog.NewTextHandler(&log, nil)), func() time.Time { return forgetAt.Add(job.InvocationRetention) })
	if err := pruner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if deleted != 1 || inInbox(t, pool, old) {
		t.Errorf("the pruner deleted %d facts, and the old invocation is still there: %v; want it alone deleted", deleted, inInbox(t, pool, old))
	}
	for name, id := range map[string]string{"the young invocation": young, "the event": retired, "the job of another context": other} {
		if !inInbox(t, pool, id) {
			t.Errorf("the pruner deleted the fact of %s", name)
		}
	}
	if line := log.String(); !strings.Contains(line, "use_case=DeleteInvocations actor_kind=process actor_id=reservation outcome=succeeded") {
		t.Errorf("the deletion wrote no line of its use case:\n%s", line)
	}
}
