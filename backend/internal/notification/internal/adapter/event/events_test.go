package event_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/adapter/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/app"
	platformevent "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event/eventtest"
)

const (
	typeConfirmed   = "reservation.ReservationConfirmed.v1"
	typeRescheduled = "reservation.ReservationRescheduled.v1"
	typeCancelled   = "reservation.ReservationCancelled.v1"
	typeReminderDue = "reservation.ReservationReminderDue.v1"
)

var at = time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)

func envelope(t *testing.T, eventType, data string) platformevent.Envelope {
	t.Helper()
	e, err := platformevent.New(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), platformevent.Source("reservation"), eventType,
		"0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a", platformevent.Sequence(1), at, json.RawMessage(data))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// call is one call of a use case.
type call struct {
	useCase string
	actor   app.Actor
	fact    platformevent.Fact
	booking app.Booking
	// attendees is those of a confirmation, a rescheduling, or a reminder.
	attendees int
	// roomRetired is that of a cancellation.
	roomRetired bool
}

// notifier records the calls of the use cases, and answers each with err.
type notifier struct {
	mu    sync.Mutex
	calls []call
	err   error
}

// notifies is what the notifier of the tests and app.Notifier have: the use
// cases that the handler calls.
type notifies interface {
	NotifyConfirmation(ctx context.Context, in app.NotifyConfirmationInput) error
	NotifyRescheduling(ctx context.Context, in app.NotifyReschedulingInput) error
	NotifyCancellation(ctx context.Context, in app.NotifyCancellationInput) error
	NotifyReminder(ctx context.Context, in app.NotifyReminderInput) error
}

var _ notifies = (*notifier)(nil)

// newHandler returns the handler over the use cases of n as they are: these
// tests read what the handler hands the use cases, and the tests of
// module.go the lines of the use cases.
func newHandler(t *testing.T, n notifies) platformevent.Handler {
	t.Helper()
	handler, err := event.NewHandler(event.UseCases{
		NotifyConfirmation: n.NotifyConfirmation,
		NotifyRescheduling: n.NotifyRescheduling,
		NotifyCancellation: n.NotifyCancellation,
		NotifyReminder:     n.NotifyReminder,
	})
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

// A handler without one of its use cases does not start.
func TestTheHandlerNeedsEveryUseCase(t *testing.T) {
	t.Parallel()
	n := &notifier{}
	_, err := event.NewHandler(event.UseCases{NotifyConfirmation: n.NotifyConfirmation, NotifyCancellation: n.NotifyCancellation})
	if err == nil || !strings.Contains(err.Error(), "NotifyRescheduling") {
		t.Errorf("NewHandler returned %v, want an error that names NotifyRescheduling", err)
	}
}

func (n *notifier) NotifyConfirmation(_ context.Context, in app.NotifyConfirmationInput) error {
	return n.record(call{useCase: "NotifyConfirmation", actor: in.Actor, fact: in.Fact, booking: in.Confirmation.Booking, attendees: in.Confirmation.Attendees})
}

func (n *notifier) NotifyRescheduling(_ context.Context, in app.NotifyReschedulingInput) error {
	return n.record(call{useCase: "NotifyRescheduling", actor: in.Actor, fact: in.Fact, booking: in.Rescheduling.Booking, attendees: in.Rescheduling.Attendees})
}

func (n *notifier) NotifyCancellation(_ context.Context, in app.NotifyCancellationInput) error {
	return n.record(call{
		useCase: "NotifyCancellation", actor: in.Actor, fact: in.Fact, booking: in.Cancellation.Booking,
		roomRetired: in.Cancellation.RoomRetired,
	})
}

func (n *notifier) NotifyReminder(_ context.Context, in app.NotifyReminderInput) error {
	return n.record(call{useCase: "NotifyReminder", actor: in.Actor, fact: in.Fact, booking: in.Reminder.Booking, attendees: in.Reminder.Attendees})
}

func (n *notifier) record(c call) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.calls = append(n.calls, c)
	return n.err
}

// handle hands e to a new handler, and returns the calls of the use cases
// and the error of the handler.
func handle(t *testing.T, e platformevent.Envelope) ([]call, error) {
	t.Helper()
	n := &notifier{}
	err := newHandler(t, n)(t.Context(), e)
	return n.calls, err
}

// Each event that Notification reads reaches its use case, in the words of
// Notification, with its fact, as the process of Notification.
func TestTheHandlerCallsTheUseCaseOfTheType(t *testing.T) {
	t.Parallel()
	// Times with an offset, which the handler passes on as instants.
	const period = `"reservationId": "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a",
		"roomId": "0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f",
		"startsAt": "2026-11-20T10:00:00+09:00",
		"endsAt": "2026-11-20T11:00:00+09:00",
		"organizerEmail": "organizer@example.com"`
	booking := app.Booking{
		Reservation: uuid.MustParse("0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a"),
		Room:        uuid.MustParse("0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f"),
		Start:       time.Date(2026, 11, 20, 1, 0, 0, 0, time.UTC),
		End:         time.Date(2026, 11, 20, 2, 0, 0, 0, time.UTC),
		Organizer:   "organizer@example.com",
	}
	tests := []struct {
		eventType string
		data      string
		want      call
	}{
		{typeConfirmed, `{` + period + `, "attendees": 4}`, call{useCase: "NotifyConfirmation", booking: booking, attendees: 4}},
		{typeRescheduled, `{` + period + `, "attendees": 6}`, call{useCase: "NotifyRescheduling", booking: booking, attendees: 6}},
		{typeCancelled, `{` + period + `}`, call{useCase: "NotifyCancellation", booking: booking}},
		{typeReminderDue, `{` + period + `, "attendees": 5}`, call{useCase: "NotifyReminder", booking: booking, attendees: 5}},
	}
	for _, tt := range tests {
		t.Run(tt.eventType, func(t *testing.T) {
			t.Parallel()
			e := envelope(t, tt.eventType, tt.data)
			calls, err := handle(t, e)
			if err != nil || len(calls) != 1 {
				t.Fatalf("the handler = %v after %d calls, want nil after one call", err, len(calls))
			}
			got, want := calls[0], tt.want
			want.fact = platformevent.Fact{ID: e.FactID, EventID: e.ID, EventType: tt.eventType}
			if !got.actor.IsProcess() || got.actor.ID() != "notification" {
				t.Errorf("the use case runs as %+v, want the process of notification", got.actor)
			}
			if got.useCase != want.useCase || got.fact != want.fact || got.attendees != want.attendees ||
				got.booking.Reservation != want.booking.Reservation || got.booking.Room != want.booking.Room ||
				!got.booking.Start.Equal(want.booking.Start) || !got.booking.End.Equal(want.booking.End) ||
				got.booking.Organizer != want.booking.Organizer {
				t.Errorf("the handler called\n%+v\nwant\n%+v", got, want)
			}
		})
	}
}

// A cancellation whose reason says that the room was retired reaches the use
// case as such. Any other reason is none that the mail states: requested, a
// value that Notification does not know, as a later version of Reservation
// may write, and none at all, as an older one wrote.
func TestTheReasonOfACancellation(t *testing.T) {
	t.Parallel()
	const period = `"reservationId": "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a",
		"roomId": "0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f",
		"startsAt": "2026-11-20T01:00:00Z", "endsAt": "2026-11-20T02:00:00Z",
		"organizerEmail": "organizer@example.com"`
	tests := []struct {
		name, data string
		retired    bool
	}{
		{"the room was retired", `{` + period + `, "reason": "room-retired"}`, true},
		{"a person asked for it", `{` + period + `, "reason": "requested"}`, false},
		{"a reason that Notification does not know", `{` + period + `, "reason": "room-flooded"}`, false},
		{"another spelling", `{` + period + `, "reason": "Room-Retired"}`, false},
		{"no reason", `{` + period + `}`, false},
		{"an empty reason", `{` + period + `, "reason": ""}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			calls, err := handle(t, envelope(t, typeCancelled, tt.data))
			if err != nil || len(calls) != 1 || calls[0].roomRetired != tt.retired {
				t.Errorf("the handler = %v after the calls %+v, want one call with the room retired %v", err, calls, tt.retired)
			}
		})
	}
}

// Every example in the JSON Schema of each event that Notification reads is
// an event that reaches a use case. The test reads the contract, so a change
// to its examples reaches it.
func TestEachExampleOfTheContractReachesAUseCase(t *testing.T) {
	t.Parallel()
	for _, eventType := range []string{typeConfirmed, typeRescheduled, typeCancelled, typeReminderDue} {
		path, err := eventtest.SchemaPath(eventType)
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
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		if len(schema.Examples) == 0 {
			t.Errorf("%s has no examples", path)
		}
		for i, example := range schema.Examples {
			e := envelope(t, eventType, string(example))
			// The example is an event that Reservation may publish.
			eventtest.AssertMatchesContract(t, e)
			var want struct {
				ReservationID  uuid.UUID `json:"reservationId"`
				RoomID         uuid.UUID `json:"roomId"`
				StartsAt       time.Time `json:"startsAt"`
				OrganizerEmail string    `json:"organizerEmail"`
			}
			if err := json.Unmarshal(example, &want); err != nil {
				t.Fatal(err)
			}
			calls, err := handle(t, e)
			if err != nil || len(calls) != 1 {
				t.Errorf("%s, example %d: the handler = %v after %d calls, want nil after one call", eventType, i, err, len(calls))
				continue
			}
			got := calls[0].booking
			if got.Organizer != want.OrganizerEmail || got.Reservation != want.ReservationID || got.Room != want.RoomID ||
				!got.Start.Equal(want.StartsAt) {
				t.Errorf("%s, example %d: the handler passed %+v, want the reservation, the room, the start, and the organizer of the example", eventType, i, got)
			}
		}
	}
}

// Reservation may add properties to its events; Notification reads the ones
// it knows, and takes the bare address out of an address with a name.
func TestTheDataMayCarryMore(t *testing.T) {
	t.Parallel()
	data := `{
		"reservationId": "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a",
		"roomId": "0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f",
		"startsAt": "2026-11-20T01:00:00Z",
		"endsAt": "2026-11-20T02:00:00Z",
		"organizerEmail": "Ann Organizer <ann@example.com>",
		"roomName": "Aoba",
		"organizer": {"name": "Ann"}
	}`
	calls, err := handle(t, envelope(t, typeCancelled, data))
	if err != nil || len(calls) != 1 {
		t.Fatalf("the handler = %v after %d calls, want nil after one call", err, len(calls))
	}
	if to := calls[0].booking.Organizer; to != "ann@example.com" {
		t.Errorf("the mail goes to %q, want ann@example.com", to)
	}
}

// An event of a type that Notification does not read is an error, so that it
// ends in the dead-letter queue: its subscription and its code disagree.
func TestAnEventOfAnotherTypeIsAnError(t *testing.T) {
	t.Parallel()
	for _, eventType := range []string{
		"reservation.ReservationRescheduled.v2",
		"reservation.ReservationConfirmed.v2",
		"facility.RoomRegistered.v1",
	} {
		t.Run(eventType, func(t *testing.T) {
			t.Parallel()
			calls, err := handle(t, envelope(t, eventType, `{"anything": true}`))
			if !errors.Is(err, event.ErrUnknownType) || !strings.Contains(err.Error(), eventType) {
				t.Errorf("the handler = %v, want event.ErrUnknownType, naming the type", err)
			}
			if len(calls) != 0 {
				t.Errorf("the handler called %+v, want no use case", calls)
			}
		})
	}
}

// The error of a use case is the error of the handler, so that the event
// comes again.
func TestTheErrorOfTheUseCaseComesBack(t *testing.T) {
	t.Parallel()
	down := errors.New("the mail server is down")
	n := &notifier{err: down}
	e := envelope(t, typeCancelled, `{
		"reservationId": "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a",
		"roomId": "0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f",
		"startsAt": "2026-11-20T01:00:00Z",
		"endsAt": "2026-11-20T02:00:00Z",
		"organizerEmail": "organizer@example.com"
	}`)
	if err := newHandler(t, n)(t.Context(), e); !errors.Is(err, down) || !strings.Contains(err.Error(), e.ID.String()) {
		t.Errorf("the handler = %v, want the error of the use case, naming the event", err)
	}
}

// An event of a type that Notification reads whose data breaks its contract
// fails, so that it comes again and, after the retries, goes to the
// dead-letter queue.
func TestDataThatBreaksTheContractIsAnError(t *testing.T) {
	t.Parallel()
	valid := map[string]any{
		"reservationId":  "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a",
		"roomId":         "0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f",
		"startsAt":       "2026-11-20T01:00:00Z",
		"endsAt":         "2026-11-20T02:00:00Z",
		"attendees":      4,
		"organizerEmail": "organizer@example.com",
	}
	with := func(key string, value any) string {
		data := map[string]any{}
		for k, v := range valid {
			data[k] = v
		}
		if value == nil {
			delete(data, key)
		} else {
			data[key] = value
		}
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	tests := []struct {
		name      string
		eventType string
		data      string
		want      string
	}{
		{"not an object", typeConfirmed, `[]`, "cannot be read"},
		{"a reservation id that is no UUID", typeConfirmed, with("reservationId", "42"), "cannot be read"},
		{"no reservation id", typeCancelled, with("reservationId", nil), "reservationId is missing"},
		{"no room id", typeConfirmed, with("roomId", nil), "roomId is missing"},
		{"no start", typeCancelled, with("startsAt", nil), "startsAt is missing"},
		{"a start that is no date-time", typeConfirmed, with("startsAt", "tomorrow"), "cannot be read"},
		{"no end", typeConfirmed, with("endsAt", nil), "endsAt is missing"},
		{"no attendees", typeConfirmed, with("attendees", nil), "attendees is missing"},
		{"attendees as text", typeConfirmed, with("attendees", "four"), "cannot be read"},
		{"a rescheduling without attendees", typeRescheduled, with("attendees", nil), "attendees is missing"},
		{"a rescheduling for nobody", typeRescheduled, with("attendees", 0), "attendees is missing or below 1"},
		{"a rescheduling without an end", typeRescheduled, with("endsAt", nil), "endsAt is missing"},
		{"a rescheduling for an organizer that is no address", typeRescheduled, with("organizerEmail", "the organizer"), "organizerEmail"},
		{"no organizer", typeCancelled, with("organizerEmail", nil), "organizerEmail"},
		{"an organizer that is no address", typeConfirmed, with("organizerEmail", "the organizer"), "organizerEmail"},
		{"two addresses", typeConfirmed, with("organizerEmail", "a@example.com, b@example.com"), "organizerEmail"},
		{"a line break in the address", typeCancelled, with("organizerEmail", "a@example.com\r\nBcc: b@example.com"), "organizerEmail"},
		{"a reminder without attendees", typeReminderDue, with("attendees", nil), "attendees is missing"},
		{"a reminder for nobody", typeReminderDue, with("attendees", 0), "attendees is missing or below 1"},
		{"a reminder without a start", typeReminderDue, with("startsAt", nil), "startsAt is missing"},
		{"a reminder for an organizer that is no address", typeReminderDue, with("organizerEmail", "the organizer"), "organizerEmail"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			calls, err := handle(t, envelope(t, tt.eventType, tt.data))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("the handler = %v, want an error that contains %q", err, tt.want)
			}
			// The consumer logs the error.
			if err != nil && (strings.Contains(err.Error(), "example.com") || strings.Contains(err.Error(), "the organizer")) {
				t.Errorf("the handler = %v, which tells the log who the organizer is", err)
			}
			if len(calls) != 0 {
				t.Errorf("the handler called %+v, want no use case", calls)
			}
		})
	}
}
