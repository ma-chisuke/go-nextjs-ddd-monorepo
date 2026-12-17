// Package retention deletes what a context stored, once it is older than the
// context may keep it, such as the personal data of the events that a context
// consumes (TPL-0031).
package retention

import (
	"context"
	"log/slog"
	"time"
)

// Interval is the pause between two looks at what is too old.
const Interval = time.Hour

// Delete deletes what was stored before the instant, and returns the number
// of the rows.
type Delete func(ctx context.Context, before time.Time) (int64, error)

// Pruner deletes what is older than a context keeps it, while a process of
// the context runs. Several processes can do so at once: each deletes what
// the others left.
type Pruner struct {
	remove Delete
	keep   time.Duration
	logger *slog.Logger
	now    func() time.Time
}

// NewPruner returns the job that calls remove for everything older than keep.
// now gives the current time.
func NewPruner(remove Delete, keep time.Duration, logger *slog.Logger, now func() time.Time) *Pruner {
	return &Pruner{remove: remove, keep: keep, logger: logger, now: now}
}

// Run deletes what is too old, at once and then after each Interval, until
// ctx is canceled, and then returns nil. A failure is logged, and what it
// left goes with the next look.
func (p *Pruner) Run(ctx context.Context) error {
	tick := time.NewTicker(Interval)
	defer tick.Stop()
	for {
		p.prune(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

func (p *Pruner) prune(ctx context.Context) {
	n, err := p.remove(ctx, p.now().Add(-p.keep))
	switch {
	case err != nil && ctx.Err() == nil:
		p.logger.ErrorContext(ctx, "what is older than the retention could not be deleted",
			slog.Duration("retention", p.keep), slog.Any("error", err))
	case err == nil && n > 0:
		p.logger.InfoContext(ctx, "what is older than the retention was deleted",
			slog.Duration("retention", p.keep), slog.Int64("rows", n))
	}
}
