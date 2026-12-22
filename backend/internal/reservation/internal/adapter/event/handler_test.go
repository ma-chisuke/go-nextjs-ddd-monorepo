package event

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	platformevent "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event/eventtest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

const typeRoomRetired = "facility.RoomRetired.v1"

// retiredData is the data of a retirement of sampleRoom at 00:00 UTC on 20
// November 2026.
const retiredData = `{"roomId": "0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f", "retiredAt": "2026-11-20T00:00:00Z"}`

func received(t *testing.T, eventType, data string) platformevent.Envelope {
	t.Helper()
	e, err := platformevent.New(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), platformevent.Source("facility"), eventType,
		sampleRoom.String(), platformevent.Sequence(2), sampleTime, json.RawMessage(data))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// retirements records the calls of RetireRoom, and answers each with done
// and err.
type retirements struct {
	mu    sync.Mutex
	calls []app.RetireRoomInput
	done  app.RoomRetirement
	err   error
}

func (r *retirements) RetireRoom(_ context.Context, in app.RetireRoomInput) (app.RoomRetirement, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, in)
	return r.done, r.err
}

// handleWith hands e to the handler over r, and returns what the handler
// logged and returned.
func handleWith(t *testing.T, r *retirements, e platformevent.Envelope) (string, error) {
	t.Helper()
	var log bytes.Buffer
	handler, err := NewHandler(UseCases{RetireRoom: r.RetireRoom}, slog.New(slog.NewJSONHandler(&log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	err = handler(t.Context(), e)
	return log.String(), err
}

// A handler without its use case, or without a logger, does not start.
func TestTheHandlerNeedsItsUseCaseAndALogger(t *testing.T) {
	t.Parallel()
	if _, err := NewHandler(UseCases{}, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("the handler started without RetireRoom")
	}
	r := &retirements{}
	if _, err := NewHandler(UseCases{RetireRoom: r.RetireRoom}, nil); err == nil {
		t.Error("the handler started without a logger")
	}
}

// The retirement of a room becomes RetireRoom of that room at that instant,
// with the fact of the event, as the process of Reservation. The handler
// logs each reservation that the use case cancelled.
func TestARetirementRetiresTheRoom(t *testing.T) {
	t.Parallel()
	cancelled := []domain.ReservationID{sampleReservation, domain.ReservationID(uuid.MustParse("0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6b"))}
	r := &retirements{done: app.RoomRetirement{Handled: true, Cancelled: cancelled}}
	e := received(t, typeRoomRetired, retiredData)
	log, err := handleWith(t, r, e)
	if err != nil || len(r.calls) != 1 {
		t.Fatalf("the handler = %v after %d calls, want nil after one call", err, len(r.calls))
	}
	in := r.calls[0]
	if in.Room != sampleRoom || !in.RetiredAt.Equal(time.Date(2026, time.November, 20, 0, 0, 0, 0, time.UTC)) ||
		in.Fact != e.Fact() || !in.Actor.IsProcess() || in.Actor.ID() != "reservation" {
		t.Errorf("the handler passed %+v, want the room, its retirement, and the fact of the event, as the process of reservation", in)
	}
	for _, id := range cancelled {
		if !strings.Contains(log, `"msg":"a reservation of a retired room was cancelled","reservation_id":"`+id.String()+`"`) {
			t.Errorf("the log names no cancellation of %s:\n%s", id, log)
		}
	}
}

// A fact that was handled before changes nothing: the handler succeeds, and
// says so.
func TestARetirementHandledBefore(t *testing.T) {
	t.Parallel()
	r := &retirements{}
	log, err := handleWith(t, r, received(t, typeRoomRetired, retiredData))
	if err != nil || len(r.calls) != 1 {
		t.Fatalf("the handler = %v after %d calls, want nil after one call", err, len(r.calls))
	}
	if !strings.Contains(log, "handled before") || strings.Contains(log, "was cancelled") {
		t.Errorf("the log says\n%s\nwant that the fact was handled before, and no cancellation", log)
	}
}

// Each example of the contract of the event is one that Facility may publish,
// and reaches the use case.
func TestEachExampleOfARetirementReachesTheUseCase(t *testing.T) {
	t.Parallel()
	path, err := eventtest.SchemaPath(typeRoomRetired)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := fs.ReadFile(os.DirFS(filepath.Dir(path)), filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Examples []json.RawMessage `json:"examples"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil || len(schema.Examples) == 0 {
		t.Fatalf("%s has no examples: %v", path, err)
	}
	for i, example := range schema.Examples {
		e := received(t, typeRoomRetired, string(example))
		eventtest.AssertMatchesContract(t, e)
		var want struct {
			RoomID    uuid.UUID `json:"roomId"`
			RetiredAt time.Time `json:"retiredAt"`
		}
		if err := json.Unmarshal(example, &want); err != nil {
			t.Fatal(err)
		}
		r := &retirements{done: app.RoomRetirement{Handled: true}}
		if _, err := handleWith(t, r, e); err != nil || len(r.calls) != 1 ||
			r.calls[0].Room != domain.RoomID(want.RoomID) || !r.calls[0].RetiredAt.Equal(want.RetiredAt) {
			t.Errorf("example %d: the handler = %v after the calls %+v, want the room and the retirement of the example", i, err, r.calls)
		}
	}
}

// Facility may add properties to its event; Reservation reads the ones that
// it knows.
func TestTheDataOfARetirementMayCarryMore(t *testing.T) {
	t.Parallel()
	r := &retirements{done: app.RoomRetirement{Handled: true}}
	data := `{"roomId": "0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f", "retiredAt": "2026-11-20T00:00:00Z", "name": "Aoba", "by": {"id": "staff"}}`
	if _, err := handleWith(t, r, received(t, typeRoomRetired, data)); err != nil || len(r.calls) != 1 {
		t.Errorf("the handler = %v after %d calls, want nil after one call", err, len(r.calls))
	}
}

// An event of a type that Reservation does not receive is an error, so that
// it ends in the dead-letter queue: the subscription and the code disagree.
// So is an event of its own, which no queue of Reservation receives.
func TestAnEventOfATypeThatReservationDoesNotReceive(t *testing.T) {
	t.Parallel()
	for _, eventType := range []string{"facility.RoomRetired.v2", "facility.RoomRegistered.v1", "reservation.ReservationCancelled.v1"} {
		r := &retirements{}
		_, err := handleWith(t, r, received(t, eventType, retiredData))
		if !errors.Is(err, ErrUnknownType) || !strings.Contains(err.Error(), eventType) || len(r.calls) != 0 {
			t.Errorf("%s: the handler = %v after %d calls, want ErrUnknownType, naming the type, and no call", eventType, err, len(r.calls))
		}
	}
}

// The error of the use case is the error of the handler, naming the event,
// so that the event comes again.
func TestTheErrorOfRetireRoomComesBack(t *testing.T) {
	t.Parallel()
	down := errors.New("the database is down")
	r := &retirements{err: down}
	e := received(t, typeRoomRetired, retiredData)
	if _, err := handleWith(t, r, e); !errors.Is(err, down) || !strings.Contains(err.Error(), e.ID.String()) {
		t.Errorf("the handler = %v, want the error of the use case, naming the event", err)
	}
}

// Data that breaks the contract of a retirement is an error, and reaches no
// use case.
func TestARetirementThatBreaksTheContract(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, data, want string
	}{
		{"not an object", `[]`, "cannot be read"},
		{"a room id that is no UUID", `{"roomId": "42", "retiredAt": "2026-11-20T00:00:00Z"}`, "cannot be read"},
		{"no room id", `{"retiredAt": "2026-11-20T00:00:00Z"}`, "roomId is missing"},
		{"no retirement", `{"roomId": "0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f"}`, "retiredAt is missing"},
		{"a retirement that is no date-time", `{"roomId": "0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f", "retiredAt": "today"}`, "cannot be read"},
		{"neither", `{}`, "roomId is missing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := &retirements{}
			_, err := handleWith(t, r, received(t, typeRoomRetired, tt.data))
			if err == nil || !strings.Contains(err.Error(), tt.want) || len(r.calls) != 0 {
				t.Errorf("the handler = %v after %d calls, want an error that says %q, and no call", err, len(r.calls), tt.want)
			}
		})
	}
}
