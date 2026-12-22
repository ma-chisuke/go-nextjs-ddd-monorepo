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

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/app"
	platformevent "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event/eventtest"
)

var (
	sampleZone = time.FixedZone("Asia/Tokyo", 9*60*60)
	sampleRoom = uuid.MustParse("0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f")
	// 09:00 in Tokyo, which is 00:00 UTC.
	sampleTime = time.Date(2026, time.November, 20, 9, 0, 0, 0, sampleZone)
)

// integration is the type and the data of an integration event.
type integration struct {
	eventType, data string
}

// eventSamples holds one fact of each type that the use cases name, by the
// name of its type, and the integration events that publish it, in order:
// none for a fact that stays inside the context.
var eventSamples = map[string]struct {
	event     app.Event
	published []integration
}{
	"RoomRetired": {
		event: app.RoomRetired{Room: sampleRoom, RetiredAt: sampleTime},
		published: []integration{{
			"facility.RoomRetired.v1",
			`{"roomId":"0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f","retiredAt":"2026-11-20T00:00:00Z"}`,
		}},
	},
}

// Every type of fact has a sample above, so the test below passes each one
// through the mapping. A new type of fact fails here until it has a sample,
// and then fails the test below until it has a case in publish and a contract
// for each integration event of that case, or a case that publishes nothing.
func TestEverySampleOfAFact(t *testing.T) {
	t.Parallel()
	got := factTypes(t)
	want := slices.Sorted(maps.Keys(eventSamples))
	if !slices.Equal(got, want) {
		t.Errorf("the use cases name the facts %v, and the samples of this test are %v: "+
			"add a sample, a case in publish, and a contract for each new one", got, want)
	}
}

func TestIntegrationEventsMatchTheirContracts(t *testing.T) {
	t.Parallel()
	for name, sample := range eventSamples {
		envelopes, err := NewMapping().Envelopes([]app.Event{sample.event}, 2)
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
				e.Source != "/contexts/facility" || e.Subject != sampleRoom.String() ||
				e.Sequence != "0000000000000000002" || !e.Time.Equal(sampleTime) || e.Time.Location() != time.UTC {
				t.Errorf("%s: got the envelope %+v, want an id and a fact id of version 7, one fact for the fact, "+
					"the source /contexts/facility, the room as subject, its version 2 as sequence, "+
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
				parsed.Subject != e.Subject || !parsed.Time.Equal(e.Time) || string(parsed.Data) != string(e.Data) {
				t.Errorf("%s: got %+v back from the outbox, want %+v", name, parsed, e)
			}
		}
	}
}

// Each fact of a change is a fact of its own: its envelope and its fact get
// new ids, which follow the order of the facts.
func TestEachFactOfAChangeIsAFactOfItsOwn(t *testing.T) {
	t.Parallel()
	first := eventSamples["RoomRetired"].event
	second := app.RoomRetired{Room: uuid.MustParse("0193a6f0-1a2b-7c3d-8e4f-000000000002"), RetiredAt: sampleTime}
	envelopes, err := NewMapping().Envelopes([]app.Event{first, second}, 2)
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
	if envelopes[0].Subject != sampleRoom.String() || envelopes[1].Subject != second.Room.String() ||
		strings.Compare(envelopes[0].ID.String(), envelopes[1].ID.String()) >= 0 {
		t.Errorf("got the events %+v, want the first fact, then the second, in the order of their ids", envelopes)
	}
	if envelopes[0].Sequence != "0000000000000000002" || envelopes[1].Sequence != envelopes[0].Sequence {
		t.Errorf("got the sequences %q and %q, want the version 2 of the change in both", envelopes[0].Sequence, envelopes[1].Sequence)
	}
}

// quietRoom is a room whose retirement stays inside the context, in the cases
// of this test.
var quietRoom = uuid.MustParse("0193a6f0-1a2b-7c3d-8e4f-00000000000f")

// casesOfTheTest are cases of a mapping of this test, which the facts of the
// service do not have: a retirement is published in two versions, as while
// its consumers move from the first to the second, and the retirement of the
// quiet room stays inside the context.
func casesOfTheTest(e app.Event) ([]published, error) {
	if e, ok := e.(app.RoomRetired); ok {
		if e.Room == quietRoom {
			return nil, nil
		}
		return []published{
			{eventType: "facility.RoomRetired.v1", room: e.Room, at: e.RetiredAt, data: map[string]int{"v": 1}},
			{eventType: "facility.RoomRetired.v2", room: e.Room, at: e.RetiredAt, data: map[string]int{"v": 2}},
		}, nil
	}
	return publish(e)
}

// The envelopes of one fact, such as two versions of an event, report one
// fact: they carry the same fact id and the same sequence, and an id each
// (TPL-0031). A case that publishes nothing gives no envelope, and no error.
func TestTheEnvelopesOfOneFactShareTheFactAndTheSequence(t *testing.T) {
	t.Parallel()
	m := &Mapping{publish: casesOfTheTest, newID: uuid.NewV7}
	retired := eventSamples["RoomRetired"].event
	quiet := app.RoomRetired{Room: quietRoom, RetiredAt: sampleTime}

	envelopes, err := m.Envelopes([]app.Event{retired, quiet, retired}, 5)
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, e := range envelopes {
		types = append(types, e.Type)
	}
	if want := []string{
		"facility.RoomRetired.v1", "facility.RoomRetired.v2",
		"facility.RoomRetired.v1", "facility.RoomRetired.v2",
	}; !slices.Equal(types, want) {
		t.Fatalf("got the events %v, want %v: two of each published retirement, and none of the quiet one", types, want)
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
		t.Errorf("two facts share the fact id %s, want a fact id of each", envelopes[0].FactID)
	}

	envelopes, err = m.Envelopes([]app.Event{quiet}, 6)
	if err != nil || len(envelopes) != 0 {
		t.Errorf("got %+v and %v for a fact that stays inside the context, want no envelope and no error", envelopes, err)
	}
	// The mapping of the test keeps the cases of the service for the other
	// types, and fails for a fact without a case.
	if got, err := m.Envelopes([]app.Event{retired, nil}, 7); err == nil {
		t.Errorf("the facts with nil became %+v, want an error", got)
	}
}

// A fact without a case is an error, never dropped, and so is a change
// without a version: no envelope of the change is made.
func TestAFactWithoutAMappingFails(t *testing.T) {
	t.Parallel()
	retired := eventSamples["RoomRetired"].event
	for _, e := range []app.Event{nil, &app.RoomRetired{Room: sampleRoom}} {
		if got, err := NewMapping().Envelopes([]app.Event{e}, 1); err == nil || got != nil {
			t.Errorf("the fact %#v became %+v, want an error", e, got)
		}
		if got, err := NewMapping().Envelopes([]app.Event{retired, e}, 1); err == nil || got != nil {
			t.Errorf("the facts with %#v became %+v, want an error", e, got)
		}
	}
	if got, err := NewMapping().Envelopes([]app.Event{retired}, 0); err == nil || got != nil {
		t.Errorf("the fact became %+v at version 0, want an error: a change gives a version from 1", got)
	}
}

// Without ids, the mapping makes no envelope.
func TestTheMappingNeedsIDs(t *testing.T) {
	t.Parallel()
	retired := eventSamples["RoomRetired"].event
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
		if got, err := m.Envelopes([]app.Event{retired}, 1); !errors.Is(err, noRandomness) || got != nil {
			t.Errorf("id %d fails: got %+v and %v, want the failure of the generator", failAt, got, err)
		}
	}
}

// An envelope whose data does not encode fails the change with the cause,
// and returns no envelope.
func TestAnEnvelopeThatCannotBeBuiltFails(t *testing.T) {
	t.Parallel()
	retired := app.RoomRetired{Room: sampleRoom, RetiredAt: sampleTime}
	m := &Mapping{newID: uuid.NewV7, publish: func(app.Event) ([]published, error) {
		return one(typeRoomRetired, retired.Room, retired.RetiredAt, make(chan int)), nil
	}}
	got, err := m.Envelopes([]app.Event{retired}, 2)
	var unsupported *json.UnsupportedTypeError
	if !errors.As(err, &unsupported) || got != nil {
		t.Errorf("got %+v and %v, want the error of the encoding", got, err)
	}
}

// factTypes returns the names of the types that implement app.Event, in
// order: those with the method event, which only the package app can
// declare.
func factTypes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "app", "*.go"))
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
		t.Fatalf("no type in %v has the method event of app.Event", files)
	}
	slices.Sort(names)
	return names
}
