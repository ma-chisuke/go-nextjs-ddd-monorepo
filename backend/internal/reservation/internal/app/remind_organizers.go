package app

import (
	"context"
	"fmt"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// RemindersPerRun is how many reservations one run of RemindOrganizers
// reminds at most. The others wait for the next run, so that a run ends well
// inside the visibility timeout of the queue of Reservation (TPL-0036).
const RemindersPerRun = 100

// Reminders holds the use case of the job remind-organizers, which the
// schedule of the job starts every few minutes, and the consumer of
// Reservation runs (TPL-0036). It needs neither the directory of rooms nor
// new ids.
type Reminders struct {
	changes

	tx    Transactions
	clock Clock
}

// NewReminders returns the use case over the given ports.
func NewReminders(tx Transactions, mapping EventMapping, clock Clock) *Reminders {
	return &Reminders{changes: changes{mapping: mapping}, tx: tx, clock: clock}
}

// RemindOrganizersInput is what RemindOrganizers needs.
type RemindOrganizersInput struct {
	// Actor is who reminds: the process of Reservation, which runs its jobs
	// (TPL-0030).
	Actor domain.Actor
	// Invocation is the invocation of the job, whose fact the inbox of
	// Reservation handles once (TPL-0031).
	Invocation job.Invocation
}

// ReminderRun is what one run of RemindOrganizers did.
type ReminderRun struct {
	// Outcome says whether the run did the work, or did nothing because the
	// invocation was handled before or another run held the lock of the job.
	Outcome job.Outcome
	// Reminded are the reservations whose organizers the run reminded, in
	// the order of their start.
	Reminded []domain.ReservationID
	// AtLimit says that more reservations were due than one run reminds
	// (RemindersPerRun): the others wait for the next run.
	AtLimit bool
}

// RemindOrganizers reminds the organizer of each confirmed reservation that
// starts within domain.ReminderNotice of now, and of whose start the
// organizer was not reminded (Reservation.Remind): each reminder is a change
// of the reservation with the event ReservationReminderDue. It reminds at
// most RemindersPerRun in a run, the earliest first, and leaves the others
// for the next run.
//
// It decides by the clock, not by the time for which the job was scheduled:
// an invocation that waited in the queue, such as during a night outside the
// working hours of an environment (TPL-0034), reminds of what starts soon
// now, and the invocations that waited behind it find nothing left to do.
//
// All of it is one transaction of Transactions.RunJob, which records the fact
// of the invocation first and takes the lock of the job: a second delivery
// of the invocation, and a run while another holds the lock, change nothing.
// The reservations stay locked until the transaction ends, so a
// rescheduling or a cancellation of one of them waits, and then decides on
// the reservation as reminded. When one reminder fails, nothing of the
// transaction is stored, the fact included, and the invocation comes again.
func (r *Reminders) RemindOrganizers(ctx context.Context, in RemindOrganizersInput) (ReminderRun, error) {
	now := r.clock.Now()
	var done ReminderRun
	outcome, err := r.tx.RunJob(ctx, in.Invocation, func(st Stores) error {
		// One more than a run reminds tells whether others wait.
		due, err := st.Reservations.DueForReminder(ctx, now, now.Add(domain.ReminderNotice), RemindersPerRun+1)
		if err != nil {
			return fmt.Errorf("the reservations due for a reminder: %w", err)
		}
		atLimit := len(due) > RemindersPerRun
		if atLimit {
			due = due[:RemindersPerRun]
		}
		ids := make([]domain.ReservationID, 0, len(due))
		for _, v := range due {
			reminded, events, err := v.Reservation.Remind(now)
			if err != nil {
				// The store selected a reservation that is not due: a
				// mistake of the query, which the domain names.
				return err
			}
			if _, err := r.update(ctx, st, reminded, events, v.Version, now); err != nil {
				return err
			}
			ids = append(ids, reminded.ID())
		}
		// Each run sets the result anew, so a run that met a conflict and
		// ran again leaves nothing of its own in it.
		done = ReminderRun{Reminded: ids, AtLimit: atLimit}
		return nil
	})
	if err != nil {
		return ReminderRun{}, fmt.Errorf("remind organizers: %w", err)
	}
	if outcome != job.Ran {
		// The runs of fn that set done, if any, rolled back.
		return ReminderRun{Outcome: outcome}, nil
	}
	done.Outcome = outcome
	return done, nil
}
