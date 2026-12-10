package eventtest_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event/eventtest"
)

// recorder is a testing.TB that keeps the failures instead of failing.
type recorder struct {
	testing.TB
	failures []string
}

func (r *recorder) Helper() {}

func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

// The tests run in testdata/repository, which holds a contract of its own
// under contracts/events/, as the root of a repository does. They depend on
// no contract of a context, so they hold whatever contexts the repository
// has.
func inRepository(t *testing.T) {
	t.Helper()
	t.Chdir("testdata/repository")
}

func happened(t *testing.T, data map[string]any) event.Envelope {
	t.Helper()
	e, err := event.New(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), event.Source("sample"),
		event.Type("sample", "ThingHappened", 1), "thing-1", event.Sequence(1), time.Now(), data)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func validData() map[string]any {
	return map[string]any{
		"thingId":       "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a",
		"happenedAt":    "2026-11-20T01:00:00Z",
		"count":         4,
		"reporterEmail": "reporter@example.com",
	}
}

func TestAssertMatchesContractAcceptsDataOfTheSchema(t *testing.T) {
	inRepository(t)
	r := &recorder{TB: t}
	eventtest.AssertMatchesContract(r, happened(t, validData()))
	if len(r.failures) > 0 {
		t.Errorf("valid data failed: %v", r.failures)
	}
}

func TestAssertMatchesContractFails(t *testing.T) {
	inRepository(t)
	tests := []struct {
		name   string
		change func(data map[string]any)
		want   string
	}{
		{"a required property is missing", func(d map[string]any) { delete(d, "reporterEmail") }, "reporterEmail"},
		{"a property has another type", func(d map[string]any) { d["count"] = "four" }, "count"},
		{"a format does not hold", func(d map[string]any) { d["happenedAt"] = "tomorrow" }, "happenedAt"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := validData()
			tt.change(data)
			r := &recorder{TB: t}
			eventtest.AssertMatchesContract(r, happened(t, data))
			if len(r.failures) != 1 || !strings.Contains(r.failures[0], tt.want) {
				t.Errorf("failures = %v, want one that names %q", r.failures, tt.want)
			}
		})
	}
}

func TestAssertMatchesContractFailsWithoutASchema(t *testing.T) {
	inRepository(t)
	for _, eventType := range []string{"sample.Unknown.v1", "nocontext", "../sample.ThingHappened.v1"} {
		e := happened(t, validData())
		e.Type = eventType
		r := &recorder{TB: t}
		eventtest.AssertMatchesContract(r, e)
		if len(r.failures) != 1 {
			t.Errorf("type %q: failures = %v, want one", eventType, r.failures)
		}
	}
}
