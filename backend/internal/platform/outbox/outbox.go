// Package outbox relays the integration events of a bounded context from its
// outbox table to the broker (TPL-0013).
//
// A context writes each event to its outbox in the transaction that changes
// its state, so an event is stored if and only if the change commits. The
// Relay then reads the outbox and hands each event to a Publisher. When the
// relay stops between the publishing and the mark, the event is published
// again: delivery is at least once, and consumers are idempotent. The relay
// publishes no event while an earlier event of its subject waits, so the
// events of one aggregate leave in the order of their sequence (TPL-0031);
// the bus may still deliver them in another order.
//
// The package knows neither the table nor the broker. The context implements
// Source over its own table, and an adapter of the platform implements
// Publisher over the broker.
//
// Each publication has a span of its own, a child of the span that recorded
// the event, so the trace of the request that caused the event shows when the
// event left (TPL-0035).
package outbox

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/codes"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry"
)

// Source is the outbox of one context.
type Source interface {
	// Drain takes up to limit events that are not published yet, the oldest
	// first, and leaves out those that another relay holds at the moment. It
	// calls publish for each one, marks the events for which publish returned
	// nil as published, and returns their number. An event for which publish
	// returned an error stays in the outbox and comes again with a later
	// call. All of it is one transaction: when Drain returns an error, no
	// event is marked.
	//
	// Drain keeps the order of the events of one subject (TPL-0031): it
	// leaves out an event while an earlier event of the same Subject waits in
	// the outbox, one with a lower Sequence, or with the same Sequence and
	// stored before it. An earlier event waits when publish refused it, when
	// its row cannot be read, or when another relay holds it now, so one call
	// takes at most one event of a subject, and the next one comes with a
	// later call once the earlier one is published. Events of other subjects
	// go on. The order of the events of different subjects is not kept.
	Drain(ctx context.Context, limit int, publish func(context.Context, event.Envelope) error) (int, error)
	// Prune deletes the events that were published before the instant, and
	// returns their number.
	Prune(ctx context.Context, before time.Time) (int64, error)
	// Oldest returns when the oldest event that waits in the outbox was
	// stored, and false when no event waits. The relay reports its age as a
	// metric at each collection (TPL-0035), so it is one cheap query.
	Oldest(ctx context.Context) (time.Time, bool, error)
}

// Publisher hands one event to the broker. It returns nil only when the
// broker has taken the event.
type Publisher interface {
	Publish(ctx context.Context, e event.Envelope) error
}

// Config sets the pace of a Relay. A zero field takes its default.
type Config struct {
	// Interval is the pause between two looks at the outbox when it is
	// empty: the longest delay that the relay adds between a commit and the
	// publishing. Default: one second.
	Interval time.Duration
	// Batch is the largest number of events that one transaction publishes.
	// Default: 20.
	Batch int
	// Retention is how long a published event stays in the outbox, for
	// someone who needs to see what was sent. Default: seven days.
	Retention time.Duration
	// PruneInterval is the pause between two removals of old events.
	// Default: one hour.
	PruneInterval time.Duration
}

// The defaults of Config.
const (
	DefaultInterval      = time.Second
	DefaultBatch         = 20
	DefaultRetention     = 7 * 24 * time.Hour
	DefaultPruneInterval = time.Hour
)

func (c Config) withDefaults() Config {
	if c.Interval <= 0 {
		c.Interval = DefaultInterval
	}
	if c.Batch <= 0 {
		c.Batch = DefaultBatch
	}
	if c.Retention <= 0 {
		c.Retention = DefaultRetention
	}
	if c.PruneInterval <= 0 {
		c.PruneInterval = DefaultPruneInterval
	}
	return c
}

// Relay publishes the events of one outbox. Several relays can run on the
// same outbox: each event goes to the one that takes it first.
type Relay struct {
	source    Source
	publisher Publisher
	logger    *slog.Logger
	now       func() time.Time
	config    Config
}

// NewRelay returns the relay from source to publisher. now gives the current
// time.
func NewRelay(source Source, publisher Publisher, logger *slog.Logger, now func() time.Time, config Config) *Relay {
	return &Relay{source: source, publisher: publisher, logger: logger, now: now, config: config.withDefaults()}
}

// Run relays events until ctx is canceled, and then returns nil. A failure of
// the outbox or of the broker is logged, and the relay tries again after the
// interval: the events wait in the outbox meanwhile. While it runs, the
// metric telemetry.OutboxAgeMetric reports how long the oldest event has
// waited (TPL-0035), which grows while the broker or the relay fails.
func (r *Relay) Run(ctx context.Context) error {
	stopGauge, err := telemetry.ObserveOutboxAge(r.oldestAge)
	if err != nil {
		return err
	}
	defer func() {
		if err := stopGauge(); err != nil {
			r.logger.WarnContext(context.WithoutCancel(ctx), "the gauge of the outbox could not stop", slog.Any("error", err))
		}
	}()
	r.logger.InfoContext(ctx, "the relay of the outbox runs",
		slog.Duration("interval", r.config.Interval), slog.Int("batch", r.config.Batch))
	tick := time.NewTicker(r.config.Interval)
	defer tick.Stop()
	var pruned time.Time
	for {
		if _, err := r.Flush(ctx); err != nil && ctx.Err() == nil {
			r.logger.ErrorContext(ctx, "the relay could not publish the outbox", slog.Any("error", err))
		}
		if now := r.now(); now.Sub(pruned) >= r.config.PruneInterval && ctx.Err() == nil {
			pruned = now
			r.prune(ctx, now)
		}
		select {
		case <-ctx.Done():
			r.logger.InfoContext(context.WithoutCancel(ctx), "the relay of the outbox stops")
			return nil
		case <-tick.C:
		}
	}
}

// oldestAge returns how long the oldest event of the outbox has waited, 0
// when none waits, and false when the outbox cannot tell, which it logs.
func (r *Relay) oldestAge(ctx context.Context) (time.Duration, bool) {
	at, waiting, err := r.source.Oldest(ctx)
	if err != nil {
		r.logger.WarnContext(ctx, "the relay could not read the age of the oldest event", slog.Any("error", err))
		return 0, false
	}
	if !waiting {
		return 0, true
	}
	return max(r.now().Sub(at), 0), true
}

// Flush publishes the events that wait in the outbox now, batch after batch,
// and returns how many it published. A batch takes one event of a subject at
// most (Source), so Flush goes on while a batch publishes events, and stops
// at a batch that publishes none. It also stops at the first batch in which
// the broker refused an event, and returns the errors of that batch; those
// events, and the later events of their subjects, come again with the next
// call.
func (r *Relay) Flush(ctx context.Context) (int, error) {
	total := 0
	for {
		var failures []error
		published, err := r.source.Drain(ctx, r.config.Batch, func(ctx context.Context, e event.Envelope) error {
			if err := r.publish(ctx, e); err != nil {
				failures = append(failures, err)
				return err
			}
			return nil
		})
		if err != nil {
			// Nothing of this batch is marked, so its events are published
			// again: at least once.
			return total, err
		}
		total += published
		if len(failures) > 0 {
			return total, errors.Join(failures...)
		}
		if published == 0 {
			return total, nil
		}
	}
}

// publish hands one event to the publisher, in the span of its publication,
// and logs the outcome in that span.
func (r *Relay) publish(ctx context.Context, e event.Envelope) error {
	ctx, span := telemetry.StartPublishing(ctx, e)
	defer span.End()
	if err := r.publisher.Publish(ctx, e); err != nil {
		span.SetStatus(codes.Error, err.Error())
		r.logger.WarnContext(ctx, "an event was not published and stays in the outbox",
			append(envelopeAttrs(e), slog.Any("error", err))...)
		return err
	}
	r.logger.InfoContext(ctx, "an event was published", envelopeAttrs(e)...)
	return nil
}

// envelopeAttrs are the fields of a line that name the envelope e: its id,
// its type, and the id of its fact (TPL-0035).
func envelopeAttrs(e event.Envelope) []any {
	return []any{
		slog.String(logging.EventIDKey, e.ID.String()),
		slog.String(logging.EventTypeKey, e.Type),
		slog.String(logging.FactIDKey, e.FactID.String()),
	}
}

func (r *Relay) prune(ctx context.Context, now time.Time) {
	n, err := r.source.Prune(ctx, now.Add(-r.config.Retention))
	if err != nil {
		if ctx.Err() == nil {
			r.logger.ErrorContext(ctx, "the relay could not remove old events from the outbox", slog.Any("error", err))
		}
		return
	}
	if n > 0 {
		r.logger.InfoContext(ctx, "old events were removed from the outbox", slog.Int64("events", n))
	}
}
