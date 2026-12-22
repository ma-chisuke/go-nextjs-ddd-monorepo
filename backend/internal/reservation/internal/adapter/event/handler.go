package event

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	platformevent "github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/usecase"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// ErrUnknownType is what the handler returns for an event of a type that
// Reservation does not receive. Such an event means that the subscription of
// Reservation and its code disagree, so it is not dropped: it comes again,
// and ends in the dead-letter queue of Reservation, where a person finds it
// (TPL-0031).
var ErrUnknownType = errors.New("the type is not one that Reservation receives")

// UseCases are the use cases that the handler calls, as module.go hands them
// over: through usecase.Change, each writes the line of who did what, with
// the envelope of its event (TPL-0035).
type UseCases struct {
	RetireRoom func(context.Context, app.RetireRoomInput) (app.RoomRetirement, error)
}

// process is the actor of every use case that the handler calls: the
// process of Reservation, which handles the events of other contexts
// (TPL-0030).
var process = domain.ProcessActor("reservation")

// NewHandler returns the handler of the events that Reservation receives
// from other contexts: the anticorruption layer between their events and
// Reservation. It reads the data of each event of a type that it receives,
// translates it into the words of Reservation, and hands it, with its fact,
// to a use case, which handles the fact once. A property that it does not
// read is ignored, so the publisher can add properties without breaking it.
//
// It returns an error for an event of another type (ErrUnknownType), for
// data that breaks the contract of its type, and for an error of the use
// case: the event then comes again, and after the last attempt waits in the
// dead-letter queue. It logs each reservation that the use case cancelled,
// and a fact that was handled before, on logger. It fails when uc lacks a
// use case.
func NewHandler(uc UseCases, logger *slog.Logger) (platformevent.Handler, error) {
	if err := usecase.Complete(uc); err != nil {
		return nil, err
	}
	if logger == nil {
		return nil, errors.New("reservation events: the handler needs a logger")
	}
	return func(ctx context.Context, e platformevent.Envelope) error {
		if err := handle(ctx, uc, logger, e); err != nil {
			return fmt.Errorf("reservation: event %s of type %s: %w", e.ID, e.Type, err)
		}
		return nil
	}, nil
}

// handle has a case for each type of event that the AsyncAPI document of
// Reservation receives (subscription.gen.go). The JSON Schema of the data of
// each is in the directory of its publisher, such as
// contracts/events/facility/.
func handle(ctx context.Context, uc UseCases, logger *slog.Logger, e platformevent.Envelope) error {
	switch receivedType(e.Type) {
	case facilityRoomRetiredV1:
		var r roomRetired
		if err := read(e.Data, &r); err != nil {
			return err
		}
		room := domain.RoomID(r.RoomID)
		done, err := uc.RetireRoom(ctx, app.RetireRoomInput{Actor: process, Fact: e.Fact(), Room: room, RetiredAt: r.RetiredAt})
		if err != nil {
			return err
		}
		if !done.Handled {
			logger.InfoContext(ctx, "the retirement of the room was handled before, so nothing changed",
				slog.String("room_id", room.String()), slog.String("fact_id", e.FactID.String()))
			return nil
		}
		for _, id := range done.Cancelled {
			logger.InfoContext(ctx, "a reservation of a retired room was cancelled",
				slog.String("reservation_id", id.String()), slog.String("room_id", room.String()))
		}
		return nil
	default:
		return ErrUnknownType
	}
}

// roomRetired is the data of facility.RoomRetired.v1: a room was retired,
// and is out of use for good.
type roomRetired struct {
	RoomID uuid.UUID `json:"roomId"`
	// RetiredAt is when Facility retired the room.
	RetiredAt time.Time `json:"retiredAt"`
}

// checker is the data of an event, which reports the properties that the
// contract requires and that the data lacks.
type checker interface {
	check() []error
}

// read reads data into v, and checks it. An error says that the data is not
// what the contract of its type promises.
func read(data json.RawMessage, v checker) error {
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("the data cannot be read: %w", err)
	}
	if problems := v.check(); len(problems) > 0 {
		return fmt.Errorf("the data is not valid: %w", errors.Join(problems...))
	}
	return nil
}

func (r *roomRetired) check() []error {
	var problems []error
	if r.RoomID == uuid.Nil {
		problems = append(problems, errors.New("roomId is missing"))
	}
	if r.RetiredAt.IsZero() {
		problems = append(problems, errors.New("retiredAt is missing"))
	}
	return problems
}
