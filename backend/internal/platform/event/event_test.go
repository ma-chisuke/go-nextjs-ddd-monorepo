package event_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
)

var (
	id     = uuid.MustParse("0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a")
	factID = uuid.MustParse("0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6c")
	at     = time.Date(2026, 11, 20, 10, 0, 0, 0, time.FixedZone("JST", 9*60*60))
)

func TestNewMakesACloudEvent(t *testing.T) {
	e, err := event.New(id, factID, event.Source("reservation"), event.Type("reservation", "ReservationConfirmed", 1),
		"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6b", event.Sequence(3), at, map[string]int{"attendees": 4})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"specversion":"1.0","id":"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a","source":"/contexts/reservation",` +
		`"type":"reservation.ReservationConfirmed.v1","time":"2026-11-20T01:00:00Z",` +
		`"subject":"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6b","datacontenttype":"application/json",` +
		`"sequence":"0000000000000000003","factid":"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6c","data":{"attendees":4}}`
	if string(raw) != want {
		t.Errorf("the envelope is\n%s\nwant\n%s", raw, want)
	}
}

// The fact of an envelope is its fact id, with the id and the type of the
// envelope.
func TestTheFactOfAnEnvelope(t *testing.T) {
	e, err := event.New(id, factID, event.Source("reservation"), event.Type("reservation", "ReservationConfirmed", 2),
		"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6b", event.Sequence(1), at, map[string]int{})
	if err != nil {
		t.Fatal(err)
	}
	want := event.Fact{ID: factID, EventID: id, EventType: "reservation.ReservationConfirmed.v2"}
	if got := e.Fact(); got != want {
		t.Errorf("the fact is %+v, want %+v", got, want)
	}
}

// The order of two sequences as strings is the order of their versions, as
// the sequence extension of CloudEvents asks.
func TestSequencesCompareAsTheirVersions(t *testing.T) {
	versions := []int64{1, 2, 9, 10, 99, 100, 1 << 31, math.MaxInt64}
	for i := 1; i < len(versions); i++ {
		lower, higher := event.Sequence(versions[i-1]), event.Sequence(versions[i])
		if lower >= higher {
			t.Errorf("the sequence %q of version %d is not lower than %q of version %d", lower, versions[i-1], higher, versions[i])
		}
	}
	if got := event.Sequence(math.MaxInt64); got != "9223372036854775807" {
		t.Errorf("Sequence(MaxInt64) = %q", got)
	}
}

func TestParseReturnsWhatNewMade(t *testing.T) {
	made, err := event.New(id, factID, "/contexts/reservation", "reservation.ReservationCancelled.v1", "reservation-1", event.Sequence(1), at, struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	made.TraceParent = "00-4bf92f3577b34da6a3ce929d0e0e4736-1d2e3f4051627384-01"
	raw, err := json.Marshal(made)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := event.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.ID != made.ID || parsed.Source != made.Source || parsed.Type != made.Type ||
		!parsed.Time.Equal(made.Time) || parsed.Sequence != made.Sequence || parsed.FactID != made.FactID ||
		parsed.TraceParent != made.TraceParent || string(parsed.Data) != string(made.Data) {
		t.Errorf("Parse = %+v, want %+v", parsed, made)
	}
}

// A consumer handles an event whose traceparent is no W3C trace context, in
// a new trace: the trace is no part of the fact (TPL-0035). A publisher
// still never writes one, since Validate refuses it.
func TestParseDropsATraceParentOfAnotherForm(t *testing.T) {
	made, err := event.New(id, factID, "/contexts/reservation", "reservation.ReservationCancelled.v1", "reservation-1", event.Sequence(1), at, struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	for _, traceParent := range []string{
		"trace-1",
		"00-4BF92F3577B34DA6A3CE929D0E0E4736-1D2E3F4051627384-01",
	} {
		made.TraceParent = traceParent
		if err := made.Validate(); err == nil || !strings.Contains(err.Error(), "traceparent") {
			t.Errorf("Validate of an envelope with the traceparent %q = %v, want an error about it", traceParent, err)
		}
		raw, err := json.Marshal(made)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := event.Parse(raw)
		if err != nil {
			t.Errorf("Parse refused the envelope with the traceparent %q: %v", traceParent, err)
			continue
		}
		if parsed.TraceParent != "" || parsed.ID != made.ID {
			t.Errorf("Parse = %+v, want the envelope without its traceparent %q", parsed, traceParent)
		}
	}
}

func TestNewRefusesDataThatIsNotJSON(t *testing.T) {
	if _, err := event.New(id, factID, "/contexts/reservation", "reservation.X.v1", "reservation-1", event.Sequence(1), at, func() {}); err == nil {
		t.Error("New took data that cannot be marshaled")
	}
}

func TestNewRefusesAnEnvelopeWithoutItsFactOrItsSequence(t *testing.T) {
	tests := []struct {
		name     string
		factID   uuid.UUID
		sequence string
		want     string
	}{
		{"no fact id", uuid.Nil, event.Sequence(1), "factid is missing"},
		{"no sequence", factID, "", "sequence is missing"},
		{"version 0", factID, event.Sequence(0), "sequence is"},
		{"a negative version", factID, event.Sequence(-1), "sequence is"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := event.New(id, tt.factID, "/contexts/reservation", "reservation.X.v1", "reservation-1", tt.sequence, at, struct{}{})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("New = %v, want an error that contains %q", err, tt.want)
			}
		})
	}
}

func TestParseRefusesWhatIsNotAnEnvelope(t *testing.T) {
	const valid = `{"specversion":"1.0","id":"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a","source":"/contexts/reservation",` +
		`"type":"reservation.ReservationConfirmed.v1","time":"2026-11-20T01:00:00Z","subject":"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6b",` +
		`"datacontenttype":"application/json","sequence":"0000000000000000001","factid":"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6c","data":{}}`
	if _, err := event.Parse([]byte(valid)); err != nil {
		t.Fatalf("the valid envelope was refused: %v", err)
	}
	const traced = `"traceparent":"00-4bf92f3577b34da6a3ce929d0e0e4736-1d2e3f4051627384-01",`
	for _, traceParent := range []string{
		traced,
		// A later version of the form may append fields.
		`"traceparent":"01-4bf92f3577b34da6a3ce929d0e0e4736-1d2e3f4051627384-01-later",`,
	} {
		if _, err := event.Parse([]byte(strings.Replace(valid, `"data"`, traceParent+`"data"`, 1))); err != nil {
			t.Errorf("the envelope with %s was refused: %v", traceParent, err)
		}
	}
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"not JSON", `{`, "not an envelope"},
		{"another specversion", strings.Replace(valid, `"1.0"`, `"0.3"`, 1), "specversion"},
		{"no id", strings.Replace(valid, `"id":"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a",`, "", 1), "id is missing"},
		{"an id that is no UUID", strings.Replace(valid, "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a", "42", 1), "not an envelope"},
		{"no source", strings.Replace(valid, `"source":"/contexts/reservation",`, "", 1), "source is missing"},
		{"no type", strings.Replace(valid, `"type":"reservation.ReservationConfirmed.v1",`, "", 1), "type is missing"},
		{"no time", strings.Replace(valid, `"time":"2026-11-20T01:00:00Z",`, "", 1), "time is missing"},
		{"no subject", strings.Replace(valid, `"subject":"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6b",`, "", 1), "subject is missing"},
		{"another content type", strings.Replace(valid, "application/json", "text/plain", 1), "datacontenttype"},
		{"no sequence", strings.Replace(valid, `"sequence":"0000000000000000001",`, "", 1), "sequence is missing"},
		{"a sequence without its zeros", strings.Replace(valid, `"0000000000000000001"`, `"1"`, 1), "sequence is \"1\""},
		{"a sequence of version 0", strings.Replace(valid, `"0000000000000000001"`, `"0000000000000000000"`, 1), "sequence is"},
		{"a sequence that is a number", strings.Replace(valid, `"0000000000000000001"`, `1`, 1), "not an envelope"},
		{"no fact id", strings.Replace(valid, `"factid":"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6c",`, "", 1), "factid is missing"},
		{"a fact id that is no UUID", strings.Replace(valid, "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6c", "42", 1), "not an envelope"},
		{"no data", strings.Replace(valid, `,"data":{}`, "", 1), "data is not JSON"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := event.Parse([]byte(tt.raw))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Parse = %v, want an error that contains %q", err, tt.want)
			}
		})
	}
}
