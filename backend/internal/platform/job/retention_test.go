package job_test

import (
	"bytes"
	"context"
	"io/fs"
	"log/slog"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
)

// modules holds the modules that declare how long an invocation can still
// be delivered.
var modules = os.DirFS("../../../../infra/modules")

// The modules, by their directories.
const (
	schedulesModule    = "job-schedules/"
	subscriptionModule = "event-subscription/"
)

// declared returns the number that the first match of pattern in the file of
// a module captures.
func declared(t *testing.T, file, pattern string) int {
	t.Helper()
	data, err := fs.ReadFile(modules, file)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(pattern).FindSubmatch(data)
	if m == nil {
		t.Fatalf("%s does not declare %s: InvocationRetention reads it from there", file, pattern)
	}
	n, err := strconv.Atoi(string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTheFactOfAnInvocationStaysAsLongAsADeliveryCanCome(t *testing.T) {
	retry := declared(t, schedulesModule+"variables.tf", `var\.retry_maximum_event_age_seconds <= ([0-9]+)`)
	if time.Duration(retry)*time.Second != job.LargestRetryAge {
		t.Errorf("job-schedules accepts a retry policy of %d seconds at most, and InvocationRetention counts %v", retry, job.LargestRetryAge)
	}
	queues := declared(t, subscriptionModule+"main.tf", `retention_seconds = min\(var\.retention_days, ([0-9]+)\) \* 24 \* 60 \* 60`)
	if time.Duration(queues)*24*time.Hour != job.LargestQueueRetention {
		t.Errorf("event-subscription keeps a message for %d days at most, and InvocationRetention counts %v", queues, job.LargestQueueRetention)
	}
	schedules := declared(t, schedulesModule+"main.tf", `(?s)resource "aws_sqs_queue" "undelivered" \{.*?message_retention_seconds = ([0-9]+) \* 24 \* 60 \* 60`)
	if time.Duration(schedules)*24*time.Hour > job.LargestQueueRetention {
		t.Errorf("the dead-letter queue of the schedules keeps a message for %d days, longer than InvocationRetention counts, %v", schedules, job.LargestQueueRetention)
	}
	// The retry policy, the queue and its dead-letter queue, and one move
	// back from a dead-letter queue.
	if want := job.LargestRetryAge + 2*job.LargestQueueRetention; job.InvocationRetention != want {
		t.Errorf("InvocationRetention = %v, want %v", job.InvocationRetention, want)
	}
	if days := job.InvocationRetention / (24 * time.Hour); days != 29 {
		t.Errorf("InvocationRetention is %d days, want 29", days)
	}
}

// process is the actor of the deletions in the tests.
type process struct{}

func (process) ID() string      { return "reservation" }
func (process) IsProcess() bool { return true }

func TestThePrunerForgetsTheFactsOfTheInvocationsOfTheJobsOfItsContext(t *testing.T) {
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	ctx, cancel := context.WithCancel(t.Context())
	var prefixes []string
	var instants []time.Time
	forget := func(_ context.Context, prefix string, before time.Time) (int64, error) {
		prefixes = append(prefixes, prefix)
		instants = append(instants, before)
		cancel()
		return 288, nil
	}
	var log bytes.Buffer
	pruner := job.NewInvocationPruner("reservation", process{}, forget, slog.New(slog.NewTextHandler(&log, nil)),
		func() time.Time { return now })
	if err := pruner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if len(prefixes) != 1 || prefixes[0] != "reservation.job." || !instants[0].Equal(now.Add(-job.InvocationRetention)) {
		t.Errorf("the pruner forgot %v before %v, want the facts of reservation.job. before %v", prefixes, instants, now.Add(-job.InvocationRetention))
	}
	line := log.String()
	for _, field := range []string{
		`msg="use case" use_case=DeleteInvocations actor_kind=process actor_id=reservation outcome=succeeded`,
		"what is older than the retention was deleted", "rows=288",
	} {
		if !strings.Contains(line, field) {
			t.Errorf("the log does not say %q:\n%s", field, line)
		}
	}
}
