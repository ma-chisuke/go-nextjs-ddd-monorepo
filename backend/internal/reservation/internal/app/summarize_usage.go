package app

import (
	"context"
	"fmt"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// UsageDays is how many days each run of SummarizeUsage summarizes: the days
// that are over, back from the day on which the run started. The usage of a
// day can change after the day is over: when Facility retires a room,
// Reservation cancels each reservation of the room that ends after the
// retirement, also one that started the day before, once it handles the
// event, which waits in the queue while the consumer does not run, such as
// over a weekend outside the working hours of an environment (TPL-0034).
// And a night can be lost, to a run that failed or never started, which a
// later run makes good. A week holds a weekend with its holidays, and the
// time that a person needs to see a job that failed and to fix it. An older
// day keeps the usage that the last run of it wrote.
const UsageDays = 7

// UsageSummaries holds the use case of the job summarize-usage, which the
// schedule of the job starts every night as a task of its own, under the
// lock of the job (TPL-0036). It needs the transactions alone, and no clock:
// the run gives the time.
type UsageSummaries struct {
	tx Transactions
}

// NewUsageSummaries returns the use case over the transactions.
func NewUsageSummaries(tx Transactions) *UsageSummaries {
	return &UsageSummaries{tx: tx}
}

// SummarizeUsageInput is what SummarizeUsage needs.
type SummarizeUsageInput struct {
	// Actor is who summarizes: the process of Reservation, which runs its
	// jobs (TPL-0030).
	Actor domain.Actor
	// StartedAt is when the run of the job started. The run summarizes the
	// days that were over by then.
	StartedAt time.Time
}

// UsageSummary is what one run of SummarizeUsage did.
type UsageSummary struct {
	// From and Until are the days that the run summarized: from the midnight
	// From up to the midnight Until, both in UTC, which ends the last day.
	From, Until time.Time
	// Written counts the rows of the usage that the run added or changed.
	Written int
	// Removed counts the rows that the run deleted: of days on which no
	// confirmed reservation of the room starts any more.
	Removed int
}

// SummarizeUsage computes the usage of each room on each of the UsageDays
// days of UTC before the day on which the run started (domain.UsageOf), and
// stores it, in one transaction of Transactions.Run: the day on which the run
// started is not over, and the next run summarizes it.
//
// It is safe to run twice: each run computes the usage of its days anew
// from the reservations, so a second run writes the same rows, and changes
// none of them. The lock of the job, which the mode job of the command holds
// for the whole run (job.RunTask), keeps two runs from working at the same
// time. A run after one that was lost summarizes the day of the lost run
// too, while it is one of its UsageDays days.
func (s *UsageSummaries) SummarizeUsage(ctx context.Context, in SummarizeUsageInput) (UsageSummary, error) {
	until := domain.UsageDay(in.StartedAt)
	from := until.AddDate(0, 0, -UsageDays)
	var done UsageSummary
	err := s.tx.Run(ctx, func(st Stores) error {
		writes, err := st.Usage.Summarize(ctx, from, until, in.StartedAt)
		if err != nil {
			return err
		}
		// Each run sets the result anew, so a run that met a conflict and
		// ran again leaves nothing of its own in it.
		done = UsageSummary{From: from, Until: until, Written: writes.Written, Removed: writes.Removed}
		return nil
	})
	if err != nil {
		return UsageSummary{}, fmt.Errorf("summarize the usage of the rooms from %s up to %s: %w",
			from.Format(time.DateOnly), until.Format(time.DateOnly), err)
	}
	return done, nil
}
