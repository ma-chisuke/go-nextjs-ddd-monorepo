//go:build integration

package event_test

// The acceptance test of the task time-zone-in-mail (evals/) on the side of
// Notification. The grader copies this file into
// backend/internal/notification/internal/adapter/event/ and runs it against a
// database of its own. It hands events to the handler of Notification, over
// its use cases, as the worker does, and reads the mail that the in-memory
// mailer of the tests caught. It
// looks for the times and the name of the time zone in the body, not for a
// whole sentence, so that it does not depend on how the mail is worded. Its
// names start with eval, so that it meets nothing of the tests next to it.

import (
	"encoding/json"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/adapter/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/app/apptest"
	platformevent "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres/postgrestest"
)

// evalUseCases fills the struct of use cases that an adapter takes: each
// field receives the method of from that has its name, or else the one method
// of from that has its type. The test thus names no use case, and holds for a
// use case that the task adds, whatever its field is called. It gives the
// adapter the use cases themselves, without the line of who did what that
// module.go adds.
func evalUseCases[T any](t *testing.T, from any) T {
	t.Helper()
	var useCases T
	fields, methods := reflect.ValueOf(&useCases).Elem(), reflect.ValueOf(from)
	for i := range fields.NumField() {
		field := fields.Type().Field(i)
		found := []reflect.Value{methods.MethodByName(field.Name)}
		if !found[0].IsValid() || found[0].Type() != field.Type {
			found = nil
			for m := range methods.NumMethod() {
				if methods.Method(m).Type() == field.Type {
					found = append(found, methods.Method(m))
				}
			}
		}
		if len(found) != 1 {
			t.Fatalf("the field %s of %T: %d methods of %T have its type and none its name, want one", field.Name, useCases, len(found), from)
		}
		fields.Field(i).Set(found[0])
	}
	return useCases
}

// evalMail hands an event of the type with the data to the handler, and
// returns the body of the one mail that it sent.
func evalMail(t *testing.T, eventType, data string) string {
	t.Helper()
	pool := postgrestest.Open(t, "notification")
	mailer := &apptest.Mailer{}
	now := time.Date(2026, time.November, 18, 9, 0, 0, 0, time.UTC)
	notifier := app.NewNotifier(platformpostgres.NewDB(pool), mailer, func() time.Time { return now }, slog.New(slog.DiscardHandler))
	handler, err := event.NewHandler(evalUseCases[event.UseCases](t, notifier))
	if err != nil {
		t.Fatal(err)
	}
	e, err := platformevent.New(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), platformevent.Source("reservation"), eventType,
		"0193a6f0-7b5c-7e2a-9c3d-00000000e001", platformevent.Sequence(1), now, json.RawMessage(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := handler(t.Context(), e); err != nil {
		t.Fatalf("the handler refused the event: %v\n%s", err, data)
	}
	sent := mailer.Sent()
	if len(sent) != 1 {
		t.Fatalf("the event sent %d mails, want 1", len(sent))
	}
	return sent[0].Body
}

// From 01:00 to 02:30 UTC on 20 November 2026, which is from 10:00 to 11:30
// in Tokyo.
const evalPeriod = `"reservationId": "0193a6f0-7b5c-7e2a-9c3d-00000000e001",
	"roomId": "0193a6f0-1a2b-7c3d-8e4f-00000000e002",
	"startsAt": "2026-11-20T01:00:00Z",
	"endsAt": "2026-11-20T02:30:00Z",
	"attendees": 4,
	"organizerEmail": "organizer@example.com"`

func evalWantIn(t *testing.T, what, body string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(body, part) {
			t.Errorf("%s: the mail does not say %q:\n%s", what, part, body)
		}
	}
}

// evalTypes are the events whose mails show the period: the confirmation of
// a booking and the rescheduling of a reservation.
var evalTypes = []string{"reservation.ReservationConfirmed.v1", "reservation.ReservationRescheduled.v1"}

func TestEvalMailInTheTimeZoneOfTheRoom(t *testing.T) {
	t.Parallel()
	for _, eventType := range evalTypes {
		t.Run(eventType, func(t *testing.T) {
			t.Parallel()
			body := evalMail(t, eventType, `{`+evalPeriod+`, "timeZone": "Asia/Tokyo"}`)
			evalWantIn(t, eventType+" with the time zone of the room", body, "10:00", "11:30", "Asia/Tokyo")
		})
	}
}

func TestEvalMailOfAnOlderEventInUTC(t *testing.T) {
	t.Parallel()
	for _, eventType := range evalTypes {
		t.Run(eventType, func(t *testing.T) {
			t.Parallel()
			body := evalMail(t, eventType, `{`+evalPeriod+`}`)
			evalWantIn(t, eventType+" without a time zone", body, "01:00", "02:30", "UTC")
			if strings.Contains(body, "Asia/Tokyo") {
				t.Errorf("%s without a time zone: the mail names a time zone that the event does not:\n%s", eventType, body)
			}
		})
	}
}
