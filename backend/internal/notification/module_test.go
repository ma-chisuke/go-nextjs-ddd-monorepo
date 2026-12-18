package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	eventadapter "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/notification/internal/adapter/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	platformpostgres "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/postgres"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/usecase"
)

// smtpDeps are the settings of the local environment: an SMTP server.
func smtpDeps() Deps {
	return Deps{
		Logger:   slog.New(slog.DiscardHandler),
		Now:      time.Now,
		SMTPAddr: "mailpit:1025",
		MailFrom: "Room booking <rooms@example.com>",
	}
}

// sesDeps are the settings in AWS: no SMTP server, and the configuration of
// the AWS SDK. Nothing in these tests calls SES.
func sesDeps() Deps {
	return Deps{
		Logger: slog.New(slog.DiscardHandler),
		Now:    time.Now,
		AWS: aws.Config{
			Region:      "ap-northeast-1",
			Credentials: credentials.NewStaticCredentialsProvider("test", "test", ""),
		},
		MailFrom: "Room booking <rooms@example.com>",
	}
}

func TestNewHandlerRefusesIncompleteMailSettings(t *testing.T) {
	t.Parallel()
	smtpNoSender, sesNoSender, noRegion := smtpDeps(), sesDeps(), sesDeps()
	smtpNoSender.MailFrom = ""
	sesNoSender.MailFrom = ""
	noRegion.AWS.Region = ""
	tests := map[string]Deps{
		"SMTP without a sender":                  smtpNoSender,
		"SES without a sender":                   sesNoSender,
		"neither an SMTP server nor a region":    noRegion,
		"an SMTP server that is not a host:port": func() Deps { d := smtpDeps(); d.SMTPAddr = "mailpit"; return d }(),
	}
	for name, d := range tests {
		if _, err := NewHandler(d); err == nil {
			t.Errorf("%s: NewHandler = nil error, want one", name)
		}
	}
}

// The worker sends over SMTP when it is given an SMTP server, and through
// SES when it is not, and says which in one line of its log.
func TestNewHandlerChoosesTheMailer(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		deps Deps
		want map[string]string
	}{
		{"an SMTP server", smtpDeps(), map[string]string{"mailer": "smtp", "smtp_addr": "mailpit:1025"}},
		{"no SMTP server", sesDeps(), map[string]string{"mailer": "ses", "region": "ap-northeast-1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var log bytes.Buffer
			tt.deps.Logger = slog.New(slog.NewJSONHandler(&log, nil))
			if _, err := NewHandler(tt.deps); err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(log.String()), "\n")
			if len(lines) != 1 {
				t.Fatalf("the log has %d lines, want one:\n%s", len(lines), log.String())
			}
			var record map[string]any
			if err := json.Unmarshal([]byte(lines[0]), &record); err != nil {
				t.Fatal(err)
			}
			for key, value := range tt.want {
				if record[key] != value {
					t.Errorf("the log says %s=%v, want %s:\n%s", key, record[key], value, lines[0])
				}
			}
		})
	}
}

// The pruner that NewPruner wires keeps the mails for as long as the document
// of Notification declares, and runs its use case as the process of
// Notification. Its first look needs the database, which is not there: the
// line of the use case says that it failed, and the line of the pruner says
// so, with the retention.
func TestThePrunerKeepsTheMailsForTheDeclaredTime(t *testing.T) {
	t.Parallel()
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var log bytes.Buffer
	deps := smtpDeps()
	deps.DB = platformpostgres.NewDB(pool)
	// The pruner writes the line of its first look, and then the test ends
	// it.
	deps.Logger = slog.New(slog.NewJSONHandler(writerFunc(func(p []byte) (int, error) {
		if bytes.Contains(p, []byte(`"retention"`)) {
			cancel()
		}
		return log.Write(p)
	}), nil))
	if err := NewPruner(deps).Run(ctx); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("the pruner wrote %d lines, want the line of the use case and its own:\n%s", len(lines), log.String())
	}
	var useCase map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &useCase); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"msg": usecase.Message, logging.UseCaseKey: "DeleteMails", logging.ActorKindKey: logging.ActorProcess,
		logging.ActorIDKey: "notification", logging.OutcomeKey: logging.OutcomeFailed,
	}
	for key, value := range want {
		if useCase[key] != value {
			t.Errorf("the line of the use case has %s = %v, want %v:\n%s", key, useCase[key], value, lines[0])
		}
	}
	var record struct {
		Retention time.Duration `json:"retention"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &record); err != nil {
		t.Fatalf("%v in the log:\n%s", err, log.String())
	}
	if want := 14 * 24 * time.Hour; record.Retention != want {
		t.Errorf("the pruner keeps the mails for %v, want %v", record.Retention, want)
	}
}

// writerFunc is a function that takes what a logger writes.
type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// The handler that NewHandler wires is the handler of adapter/event: it
// answers an event of a type that Notification does not read with its error,
// before the database or the mail server is needed.
func TestTheHandlerHandlesEvents(t *testing.T) {
	t.Parallel()
	for name, deps := range map[string]Deps{"SMTP": smtpDeps(), "SES": sesDeps()} {
		handler, err := NewHandler(deps)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		e, err := event.New(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), event.Source("facility"), "facility.RoomRegistered.v1", "room-1",
			event.Sequence(1), time.Now(), json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		if err := handler(t.Context(), e); !errors.Is(err, eventadapter.ErrUnknownType) {
			t.Errorf("%s: the handler = %v, want eventadapter.ErrUnknownType", name, err)
		}
	}
}

// Each use case of the handler that NewHandler wires writes its line as the
// process of Notification, with the envelope of its event and the reservation
// that the mail is about. The database is not there, so each one fails.
func TestTheUseCasesOfTheHandlerWriteTheirLines(t *testing.T) {
	t.Parallel()
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	const reservation = "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a"
	period := `"reservationId": "` + reservation + `", "roomId": "0193a6f0-1a2b-7c3d-8e4f-5a6b7c8d9e0f",
		"startsAt": "2026-11-20T01:00:00Z", "endsAt": "2026-11-20T02:00:00Z", "organizerEmail": "organizer@example.com"`
	tests := []struct {
		eventType, data, useCase string
	}{
		{"reservation.ReservationConfirmed.v1", `{` + period + `, "attendees": 4}`, "NotifyConfirmation"},
		{"reservation.ReservationRescheduled.v1", `{` + period + `, "attendees": 6}`, "NotifyRescheduling"},
		{"reservation.ReservationCancelled.v1", `{` + period + `}`, "NotifyCancellation"},
	}
	for _, tt := range tests {
		t.Run(tt.useCase, func(t *testing.T) {
			t.Parallel()
			var log bytes.Buffer
			deps := smtpDeps()
			deps.DB = platformpostgres.NewDB(pool)
			deps.Logger = slog.New(slog.NewJSONHandler(&log, nil))
			handler, err := NewHandler(deps)
			if err != nil {
				t.Fatal(err)
			}
			// What the wiring wrote, which names the mailer, is not the line
			// of a use case.
			log.Reset()
			e, err := event.New(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), event.Source("reservation"), tt.eventType, reservation,
				event.Sequence(1), time.Now(), json.RawMessage(tt.data))
			if err != nil {
				t.Fatal(err)
			}
			if err := handler(t.Context(), e); err == nil {
				t.Fatal("the handler sent a mail without a database")
			}
			var line map[string]any
			if err := json.Unmarshal(log.Bytes(), &line); err != nil {
				t.Fatalf("%v in the log:\n%s", err, log.String())
			}
			want := map[string]any{
				"msg": usecase.Message, logging.UseCaseKey: tt.useCase,
				logging.ActorKindKey: logging.ActorProcess, logging.ActorIDKey: "notification",
				logging.EventIDKey: e.ID.String(), logging.EventTypeKey: tt.eventType, logging.FactIDKey: e.FactID.String(),
				logging.AggregateIDKey: reservation, logging.OutcomeKey: logging.OutcomeFailed,
			}
			for key, value := range want {
				if line[key] != value {
					t.Errorf("the line has %s = %v, want %v:\n%s", key, line[key], value, log.String())
				}
			}
		})
	}
}
