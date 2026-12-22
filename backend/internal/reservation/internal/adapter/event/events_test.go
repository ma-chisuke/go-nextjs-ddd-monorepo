package event

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	platformevent "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event/eventtest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

var (
	sampleZone        = time.FixedZone("Asia/Tokyo", 9*60*60)
	sampleReservation = domain.ReservationID(uuid.MustParse("0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a"))
	sampleRoom        = domain.RoomID(uuid.MustParse("0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f"))
	// The period from 10:00 to 11:00 in Tokyo, which is 01:00 to 02:00 UTC.
	samplePeriod = domain.Period{
		Start: time.Date(2026, time.November, 20, 10, 0, 0, 0, sampleZone),
		End:   time.Date(2026, time.November, 20, 11, 0, 0, 0, sampleZone),
	}
	sampleTime = time.Date(2026, time.November, 18, 10, 0, 0, 0, sampleZone)
)

// integration is the type and the data of an integration event.
type integration struct {
	eventType, data string
}

// eventSamples holds one domain event of each type that the domain makes,
// by the name of its type, and the integration events that publish it, in
// order: none for a domain event that stays inside the context.
var eventSamples = map[string]struct {
	event     domain.Event
	published []integration
}{
	"ReservationConfirmed": {
		event: domain.ReservationConfirmed{
			Reservation: sampleReservation, Room: sampleRoom, Period: samplePeriod, Attendees: 4,
			Organizer: "organizer@example.com", OccurredAt: sampleTime,
		},
		published: []integration{{
			"reservation.ReservationConfirmed.v1",
			`{"reservationId":"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a","roomId":"0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f",` +
				`"startsAt":"2026-11-20T01:00:00Z","endsAt":"2026-11-20T02:00:00Z","attendees":4,"organizerEmail":"organizer@example.com"}`,
		}},
	},
	"ReservationRescheduled": {
		event: domain.ReservationRescheduled{
			Reservation: sampleReservation, Room: sampleRoom, Period: samplePeriod, Attendees: 6,
			Organizer: "organizer@example.com", OccurredAt: sampleTime,
		},
		published: []integration{{
			"reservation.ReservationRescheduled.v1",
			`{"reservationId":"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a","roomId":"0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f",` +
				`"startsAt":"2026-11-20T01:00:00Z","endsAt":"2026-11-20T02:00:00Z","attendees":6,"organizerEmail":"organizer@example.com"}`,
		}},
	},
	"ReservationReminderDue": {
		event: domain.ReservationReminderDue{
			Reservation: sampleReservation, Room: sampleRoom, Period: samplePeriod, Attendees: 4,
			Organizer: "organizer@example.com", OccurredAt: sampleTime,
		},
		published: []integration{{
			"reservation.ReservationReminderDue.v1",
			`{"reservationId":"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a","roomId":"0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f",` +
				`"startsAt":"2026-11-20T01:00:00Z","endsAt":"2026-11-20T02:00:00Z","attendees":4,"organizerEmail":"organizer@example.com"}`,
		}},
	},
	"ReservationCancelled": {
		event: domain.ReservationCancelled{
			Reservation: sampleReservation, Room: sampleRoom, Period: samplePeriod,
			Organizer: "organizer@example.com", Reason: domain.ReasonRequested, OccurredAt: sampleTime,
		},
		published: []integration{{
			"reservation.ReservationCancelled.v1",
			`{"reservationId":"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a","roomId":"0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f",` +
				`"startsAt":"2026-11-20T01:00:00Z","endsAt":"2026-11-20T02:00:00Z","organizerEmail":"organizer@example.com",` +
				`"reason":"requested"}`,
		}},
	},
}

// Every type of domain event has a sample above, so the test below passes
// each one through the mapping. A new type of domain event fails here until
// it has a sample, and then fails the test below until it has a case in
// publish and a contract for each integration event of that case, or a case
// that publishes nothing.
func TestEverySampleOfADomainEvent(t *testing.T) {
	t.Parallel()
	got := domainEventTypes(t)
	want := slices.Sorted(maps.Keys(eventSamples))
	if !slices.Equal(got, want) {
		t.Errorf("the domain makes the events %v, and the samples of this test are %v: "+
			"add a sample, a case in publish, and a contract for each new one", got, want)
	}
}

func TestIntegrationEventsMatchTheirContracts(t *testing.T) {
	t.Parallel()
	for name, sample := range eventSamples {
		envelopes, err := NewMapping().Envelopes([]domain.Event{sample.event}, 3)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(envelopes) != len(sample.published) {
			t.Errorf("%s: got %d integration events, want %d", name, len(envelopes), len(sample.published))
			continue
		}
		for i, e := range envelopes {
			want := sample.published[i]
			eventtest.AssertMatchesContract(t, e)
			if e.Type != want.eventType {
				t.Errorf("%s: the type is %q, want %q", name, e.Type, want.eventType)
			}
			if e.ID.Version() != 7 || e.FactID.Version() != 7 || e.FactID != envelopes[0].FactID || e.FactID == e.ID ||
				e.Source != "/contexts/reservation" || e.Subject != sampleReservation.String() ||
				e.Sequence != "0000000000000000003" || !e.Time.Equal(sampleTime) || e.Time.Location() != time.UTC {
				t.Errorf("%s: got the envelope %+v, want an id and a fact id of version 7, one fact for the domain event, "+
					"the source /contexts/reservation, the reservation as subject, its version 3 as sequence, "+
					"and the time of the change in UTC", name, e)
			}
			if string(e.Data) != want.data {
				t.Errorf("%s: got the data\n%s\nwant\n%s", name, e.Data, want.data)
			}
			// What the outbox stores and the relay reads back is the same event.
			raw, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := platformevent.Parse(raw)
			if err != nil {
				t.Errorf("%s: the stored envelope does not parse: %v", name, err)
			}
			if parsed.ID != e.ID || parsed.FactID != e.FactID || parsed.Type != e.Type || parsed.Sequence != e.Sequence ||
				!parsed.Time.Equal(e.Time) || string(parsed.Data) != string(e.Data) {
				t.Errorf("%s: got %+v back from the outbox, want %+v", name, parsed, e)
			}
		}
	}
}

// The event of a cancellation says why: requested when a person asked for
// it, and room-retired when the room was retired. Both match the contract. A
// reason that the contract has no value for fails the change, as a domain
// event without a case does: the event would say no reason.
func TestTheReasonOfACancellation(t *testing.T) {
	t.Parallel()
	cancelled, ok := eventSamples["ReservationCancelled"].event.(domain.ReservationCancelled)
	if !ok {
		t.Fatal("the sample of ReservationCancelled is of another type")
	}
	for reason, want := range map[domain.CancellationReason]string{
		domain.ReasonRequested:   "requested",
		domain.ReasonRoomRetired: "room-retired",
	} {
		cancelled.Reason = reason
		envelopes, err := NewMapping().Envelopes([]domain.Event{cancelled}, 2)
		if err != nil || len(envelopes) != 1 {
			t.Fatalf("got %v and %v, want one envelope", envelopes, err)
		}
		eventtest.AssertMatchesContract(t, envelopes[0])
		var data struct {
			Reason *string `json:"reason"`
		}
		if err := json.Unmarshal(envelopes[0].Data, &data); err != nil {
			t.Fatal(err)
		}
		if data.Reason == nil || *data.Reason != want {
			t.Errorf("the reason %d became %v, want %q", reason, data.Reason, want)
		}
	}
	for _, reason := range []domain.CancellationReason{0, domain.ReasonRoomRetired + 1} {
		cancelled.Reason = reason
		if envelopes, err := NewMapping().Envelopes([]domain.Event{cancelled}, 2); err == nil {
			t.Errorf("the reason %d became %+v, want an error", reason, envelopes)
		}
	}
}

// Each domain event of a change reports a fact of its own: its envelope and
// its fact get new ids, which follow the order of the events.
func TestEachEventOfAChangeIsAFactOfItsOwn(t *testing.T) {
	t.Parallel()
	confirmed := eventSamples["ReservationConfirmed"].event
	cancelled := eventSamples["ReservationCancelled"].event
	envelopes, err := NewMapping().Envelopes([]domain.Event{confirmed, cancelled}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(envelopes) != 2 {
		t.Fatalf("got %d events, want 2", len(envelopes))
	}
	ids := []uuid.UUID{envelopes[0].ID, envelopes[0].FactID, envelopes[1].ID, envelopes[1].FactID}
	for i, id := range ids {
		if id.Version() != 7 || slices.Contains(ids[:i], id) {
			t.Errorf("the ids %v are not four new UUIDs version 7", ids)
			break
		}
	}
	if envelopes[0].Type != "reservation.ReservationConfirmed.v1" || envelopes[1].Type != "reservation.ReservationCancelled.v1" ||
		strings.Compare(envelopes[0].ID.String(), envelopes[1].ID.String()) >= 0 {
		t.Errorf("got the events %+v, want the confirmation, then the cancellation, in the order of their ids", envelopes)
	}
	if envelopes[0].Sequence != "0000000000000000002" || envelopes[1].Sequence != envelopes[0].Sequence {
		t.Errorf("got the sequences %q and %q, want the version 2 of the change in both", envelopes[0].Sequence, envelopes[1].Sequence)
	}
}

// casesOfTheTest are cases of a mapping of this test, which the domain events
// of the sample do not have: a confirmation is published in two versions, as
// while its consumers move from the first to the second, and a cancellation
// stays inside the context.
func casesOfTheTest(e domain.Event) ([]published, error) {
	switch e := e.(type) {
	case domain.ReservationConfirmed:
		return []published{
			{eventType: "reservation.ReservationConfirmed.v1", reservation: e.Reservation, at: e.OccurredAt, data: map[string]int{"v": 1}},
			{eventType: "reservation.ReservationConfirmed.v2", reservation: e.Reservation, at: e.OccurredAt, data: map[string]int{"v": 2}},
		}, nil
	case domain.ReservationCancelled:
		// It stays inside the context.
		return nil, nil
	}
	return publish(e)
}

// The envelopes of one domain event, such as two versions of an event, report
// one fact: they carry the same fact id and the same sequence, and an id each
// (TPL-0031). A case that publishes nothing gives no envelope, and no error.
func TestTheEnvelopesOfOneDomainEventShareTheFactAndTheSequence(t *testing.T) {
	t.Parallel()
	m := &Mapping{publish: casesOfTheTest, newID: uuid.NewV7}
	confirmed := eventSamples["ReservationConfirmed"].event
	cancelled := eventSamples["ReservationCancelled"].event

	envelopes, err := m.Envelopes([]domain.Event{confirmed, cancelled, confirmed}, 5)
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, e := range envelopes {
		types = append(types, e.Type)
	}
	if want := []string{
		"reservation.ReservationConfirmed.v1", "reservation.ReservationConfirmed.v2",
		"reservation.ReservationConfirmed.v1", "reservation.ReservationConfirmed.v2",
	}; !slices.Equal(types, want) {
		t.Fatalf("got the events %v, want %v: two of each confirmation, and none of the cancellation", types, want)
	}
	for i := 0; i < len(envelopes); i += 2 {
		v1, v2 := envelopes[i], envelopes[i+1]
		if v1.FactID != v2.FactID || v1.Sequence != "0000000000000000005" || v2.Sequence != v1.Sequence || v1.ID == v2.ID {
			t.Errorf("got %+v and %+v, want two envelopes of one fact, with ids of their own and the sequence of version 5", v1, v2)
		}
		if string(v1.Data) != `{"v":1}` || string(v2.Data) != `{"v":2}` {
			t.Errorf("got the data %s and %s, want those of each version", v1.Data, v2.Data)
		}
	}
	if envelopes[0].FactID == envelopes[2].FactID {
		t.Errorf("two domain events share the fact id %s, want a fact of each", envelopes[0].FactID)
	}

	envelopes, err = m.Envelopes([]domain.Event{cancelled}, 6)
	if err != nil || len(envelopes) != 0 {
		t.Errorf("got %+v and %v for a domain event that stays inside the context, want no envelope and no error", envelopes, err)
	}
	// The mapping of the test keeps the cases of the service for the other
	// types, and fails for a domain event without a case.
	if got, err := m.Envelopes([]domain.Event{confirmed, nil}, 7); err == nil {
		t.Errorf("the domain events with nil became %+v, want an error", got)
	}
}

// A domain event without a case is an error, never dropped, and so is a
// change without a version: no envelope of the change is made.
func TestADomainEventWithoutAMappingFails(t *testing.T) {
	t.Parallel()
	confirmed := eventSamples["ReservationConfirmed"].event
	for _, e := range []domain.Event{nil, &domain.ReservationConfirmed{Reservation: sampleReservation}} {
		if got, err := NewMapping().Envelopes([]domain.Event{e}, 1); err == nil || got != nil {
			t.Errorf("the domain event %#v became %+v, want an error", e, got)
		}
		if got, err := NewMapping().Envelopes([]domain.Event{confirmed, e}, 1); err == nil || got != nil {
			t.Errorf("the domain events with %#v became %+v, want an error", e, got)
		}
	}
	if got, err := NewMapping().Envelopes([]domain.Event{confirmed}, 0); err == nil || got != nil {
		t.Errorf("the domain event became %+v at version 0, want an error: a change gives a version from 1", got)
	}
}

// Without ids, the mapping makes no envelope.
func TestTheMappingNeedsIDs(t *testing.T) {
	t.Parallel()
	confirmed := eventSamples["ReservationConfirmed"].event
	noRandomness := errors.New("no randomness")
	for _, failAt := range []int{1, 2} {
		calls := 0
		m := &Mapping{publish: publish, newID: func() (uuid.UUID, error) {
			calls++
			if calls == failAt {
				return uuid.Nil, noRandomness
			}
			return uuid.NewV7()
		}}
		if got, err := m.Envelopes([]domain.Event{confirmed}, 1); !errors.Is(err, noRandomness) || got != nil {
			t.Errorf("id %d fails: got %+v and %v, want the failure of the generator", failAt, got, err)
		}
	}
}

// domainEventTypes returns the names of the types that implement domain.Event,
// in order: those with the method event, which only the package domain can
// declare.
func domainEventTypes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "domain", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	fset := token.NewFileSet()
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Name.Name != "event" || len(fn.Recv.List) != 1 {
				continue
			}
			receiver := fn.Recv.List[0].Type
			if star, ok := receiver.(*ast.StarExpr); ok {
				receiver = star.X
			}
			if ident, ok := receiver.(*ast.Ident); ok {
				names = append(names, ident.Name)
			}
		}
	}
	if len(names) == 0 {
		t.Fatalf("no type in %v has the method event of domain.Event", files)
	}
	slices.Sort(names)
	return names
}
