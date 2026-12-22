package job_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
)

// template is the input of every schedule of a job of the way Queue, which
// the module job-schedules writes into each schedule.
const template = "../../../../infra/modules/job-schedules/message.json.tftpl"

// scheduled is a time for which a schedule invokes a job, as Scheduler
// writes it.
const scheduled = "2026-12-23T01:05:00Z"

// message returns the body that Scheduler sends for the job of the context:
// the template of the module, as Terraform fills it for the schedule, with
// the time of the invocation, as Scheduler fills it.
func message(t *testing.T, contextName, name, at string) []byte {
	t.Helper()
	raw, err := os.ReadFile(template)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.NewReplacer(
		"${context}", contextName,
		"${job}", name,
		"<aws.scheduler.scheduled-time>", at,
	).Replace(string(raw))
	if strings.ContainsAny(body, "$<") {
		t.Fatalf("the template holds a placeholder that neither Terraform nor Scheduler fills:\n%s", body)
	}
	return []byte(body)
}

func TestTheMessageOfAScheduleIsTheEnvelopeOfItsInvocation(t *testing.T) {
	e, err := job.Parse(message(t, "reservation", "remind-organizers", scheduled))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 23, 1, 5, 0, 0, time.UTC)
	switch {
	case e.Type != "reservation.job.remind-organizers" || e.Type != job.Type("reservation", "remind-organizers"):
		t.Errorf("type = %q, want reservation.job.remind-organizers", e.Type)
	case e.Source != event.Source("reservation"):
		t.Errorf("source = %q, want the context", e.Source)
	case e.Subject != "remind-organizers":
		t.Errorf("subject = %q, want the name of the job", e.Subject)
	case !e.Time.Equal(at) || e.Time.Location() != time.UTC:
		t.Errorf("time = %v, want the scheduled time %v in UTC", e.Time, at)
	case e.Sequence != event.Sequence(at.Unix()):
		t.Errorf("sequence = %q, want the scheduled time in seconds, %q", e.Sequence, event.Sequence(at.Unix()))
	case string(e.Data) != "{}":
		t.Errorf("data = %s, want {}: a job takes no data", e.Data)
	case e.TraceParent != "":
		t.Errorf("traceparent = %q, want none", e.TraceParent)
	}
	if err := e.Validate(); err != nil {
		t.Errorf("the envelope is not valid: %v", err)
	}
	inv, ok := job.InvocationOf(e)
	if !ok {
		t.Fatal("InvocationOf does not take the envelope of a job")
	}
	want := job.Invocation{Context: "reservation", Job: "remind-organizers", ScheduledTime: at, Fact: e.Fact()}
	if inv != want {
		t.Errorf("InvocationOf = %+v, want %+v", inv, want)
	}
}

// The ids of an invocation are a function of the job and the time alone, and
// they never change: a change would give an invocation that is delivered
// again a new fact, which the inbox would not find. So the test names them.
func TestTheIdsOfAnInvocationAreFixed(t *testing.T) {
	e, err := job.Parse(message(t, "reservation", "remind-organizers", scheduled))
	if err != nil {
		t.Fatal(err)
	}
	if want := uuid.MustParse("a15e4edc-4f02-5fa0-8858-f97676aedd39"); e.FactID != want {
		t.Errorf("factid = %s, want %s", e.FactID, want)
	}
	if want := uuid.MustParse("33062cb8-0e49-581a-9e8c-3ddf213add93"); e.ID != want {
		t.Errorf("id = %s, want %s", e.ID, want)
	}
	if e.FactID.Version() != 5 || e.ID.Version() != 5 || e.ID == e.FactID {
		t.Errorf("id %s and factid %s are not two UUIDs version 5", e.ID, e.FactID)
	}
}

// Every delivery of one invocation carries one fact, and so does a retry of
// Scheduler, which sends the same input for the same time; another time, or
// another job, is another fact.
func TestEveryDeliveryOfAnInvocationCarriesItsFact(t *testing.T) {
	parse := func(contextName, name, at string) event.Envelope {
		t.Helper()
		e, err := job.Parse(message(t, contextName, name, at))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	first := parse("reservation", "remind-organizers", scheduled)
	again := parse("reservation", "remind-organizers", scheduled)
	if again.FactID != first.FactID || again.ID != first.ID {
		t.Errorf("a second delivery has the id %s and the fact %s, want %s and %s", again.ID, again.FactID, first.ID, first.FactID)
	}
	// The same instant in another form of RFC 3339 is the same invocation.
	if other := parse("reservation", "remind-organizers", "2026-12-23T10:05:00+09:00"); other.FactID != first.FactID {
		t.Errorf("the same instant with an offset has the fact %s, want %s", other.FactID, first.FactID)
	}
	for _, other := range []event.Envelope{
		parse("reservation", "remind-organizers", "2026-12-23T01:10:00Z"),
		parse("reservation", "expire-holds", scheduled),
		parse("facility", "remind-organizers", scheduled),
	} {
		if other.FactID == first.FactID || other.ID == first.ID {
			t.Errorf("%s for %s has the fact of %s for %s", other.Type, other.Time, first.Type, first.Time)
		}
	}
}

func TestAnEventPassesThroughAsItIs(t *testing.T) {
	want, err := event.New(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), event.Source("facility"),
		event.Type("facility", "RoomRetired", 1), uuid.NewString(), event.Sequence(2), time.Now(), map[string]string{"roomId": "x"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := job.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != want.ID || got.FactID != want.FactID || got.Sequence != want.Sequence || got.Type != want.Type {
		t.Errorf("Parse = %+v, want the event %+v", got, want)
	}
	if _, ok := job.InvocationOf(got); ok {
		t.Error("InvocationOf takes an event for the invocation of a job")
	}
	if _, err := job.Parse([]byte(`{"type": "facility.RoomRetired.v1"}`)); err == nil {
		t.Error("Parse took an event without its envelope")
	}
}

func TestAMessageThatIsNotTheMessageOfAScheduleIsRefused(t *testing.T) {
	valid := func() map[string]any {
		var m map[string]any
		if err := json.Unmarshal(message(t, "reservation", "remind-organizers", scheduled), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	for name, tc := range map[string]struct {
		change func(map[string]any)
		want   string
	}{
		"an id of its own":       {func(m map[string]any) { m["id"] = uuid.NewString() }, "which the consumer derives"},
		"a factid of its own":    {func(m map[string]any) { m["factid"] = uuid.NewString() }, "which the consumer derives"},
		"a sequence of its own":  {func(m map[string]any) { m["sequence"] = event.Sequence(1) }, "which the consumer derives"},
		"another source":         {func(m map[string]any) { m["source"] = "/contexts/facility" }, `want "/contexts/reservation"`},
		"another subject":        {func(m map[string]any) { m["subject"] = "expire-holds" }, `want the name of the job, "remind-organizers"`},
		"no time":                {func(m map[string]any) { delete(m, "time") }, "time is missing"},
		"a time that is no time": {func(m map[string]any) { m["time"] = "<aws.scheduler.scheduled-time>" }, "not the message of a job"},
		"another specversion":    {func(m map[string]any) { m["specversion"] = "0.3" }, "specversion"},
		"no data":                {func(m map[string]any) { delete(m, "data") }, "data is not JSON"},
	} {
		t.Run(name, func(t *testing.T) {
			m := valid()
			tc.change(m)
			raw, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := job.Parse(raw); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Parse = %v, want an error that says %q", err, tc.want)
			}
		})
	}
	if _, err := job.Parse([]byte("not JSON")); err == nil {
		t.Error("Parse took a body that is no JSON")
	}
}
