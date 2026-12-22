package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry"
)

// Events is the store of the integration events of Facility over the queries
// of one transaction: it writes the events of a change into the outbox, from
// which the relay publishes them (outbox.go). Facility has no domain layer,
// so a use case takes it over the queries that its function receives
// (TPL-0003, TPL-0031). The envelopes come from the mapping of adapter/event,
// so this store knows the envelope of an event, and nothing of its data.
type Events struct{ q Querier }

// NewEvents returns the store of events over the queries of a transaction.
func NewEvents(q Querier) Events {
	return Events{q: q}
}

// Add writes the envelopes into the outbox, in the transaction of the change.
// Each envelope carries the trace of ctx, the request that made the change,
// in its traceparent, so that the relay and each consumer continue it
// (TPL-0035). The row repeats the subject and the sequence of the envelope in
// columns of their own, by which the relay keeps the order of the events of
// one room (TPL-0031); the sequence is the version that the statement of the
// change returned. An envelope that is not valid fails the whole change.
func (s Events) Add(ctx context.Context, envelopes []event.Envelope, at time.Time) error {
	traceParent := telemetry.TraceParent(ctx)
	for _, e := range envelopes {
		e.TraceParent = traceParent
		if err := e.Validate(); err != nil {
			return fmt.Errorf("store room: %w", err)
		}
		sequence, err := strconv.ParseInt(e.Sequence, 10, 64)
		if err != nil {
			return fmt.Errorf("store room: event %s: the sequence: %w", e.Type, err)
		}
		payload, err := json.Marshal(e)
		if err != nil {
			return fmt.Errorf("store room: event %s: %w", e.Type, err)
		}
		row := InsertOutboxEventParams{
			ID:        e.ID,
			EventType: e.Type,
			Subject:   e.Subject,
			Sequence:  sequence,
			Payload:   payload,
			CreatedAt: at,
		}
		if err := s.q.InsertOutboxEvent(ctx, row); err != nil {
			return fmt.Errorf("store room: event %s: %w", e.Type, err)
		}
	}
	return nil
}
