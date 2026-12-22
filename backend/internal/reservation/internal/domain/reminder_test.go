package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// The reservation of the tests of reminders starts at 10:00 in Tokyo on 20
// November, and its organizer is due for a reminder from 09:30, 30 minutes
// before.
var (
	reminded = on(20, 10, 0, 11, 0)
	due      = on(20, 9, 30, 10, 0).Start
)

func TestRemind(t *testing.T) {
	t.Parallel()
	for name, now := range map[string]time.Time{
		"just due":          due,
		"due a minute ago":  due.Add(time.Minute),
		"a moment to start": reminded.Start.Add(-time.Nanosecond),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := domain.Restore(reservationID, roomID, reminded, 4, ann, domain.StatusConfirmed)
			got, events, err := r.Remind(now)
			if err != nil {
				t.Fatalf("Remind at %s = %v, want the reminder", now, err)
			}
			if !got.RemindedFor().Equal(reminded.Start) || !r.RemindedFor().IsZero() {
				t.Errorf("the reminded reservation was reminded of %v, and the original of %v; want the start and nothing",
					got.RemindedFor(), r.RemindedFor())
			}
			if got.ID() != r.ID() || got.Period() != r.Period() || got.Status() != domain.StatusConfirmed || got.Attendees() != 4 {
				t.Errorf("Remind changed more than the reminder: %+v", got)
			}
			want := domain.ReservationReminderDue{
				Reservation: reservationID, Room: roomID, Period: reminded, Attendees: 4,
				Organizer: "organizer@example.com", OccurredAt: now,
			}
			if len(events) != 1 || events[0] != want {
				t.Errorf("the events are %+v, want one %+v", events, want)
			}
		})
	}
}

// A reservation is reminded once for a start, and again after a rescheduling
// to another start.
func TestRemindOncePerStart(t *testing.T) {
	t.Parallel()
	r := domain.Restore(reservationID, roomID, reminded, 4, ann, domain.StatusConfirmed)
	once, _, err := r.Remind(due)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := once.Remind(due.Add(time.Minute)); err == nil {
		t.Error("the organizer was reminded twice of one start")
	}
	// The store gives the reminder back as it holds it.
	stored := domain.Restore(reservationID, roomID, reminded, 4, ann, domain.StatusConfirmed).RestoreReminder(once.RemindedFor())
	if !stored.RemindedFor().Equal(reminded.Start) {
		t.Fatalf("the restored reservation was reminded of %v, want %v", stored.RemindedFor(), reminded.Start)
	}
	if _, _, err := stored.Remind(due.Add(time.Minute)); err == nil {
		t.Error("the organizer of a restored reservation was reminded twice of one start")
	}

	// Rescheduled after the reminder, to 10:30: the rescheduling keeps the
	// reminder of the old start, which is not the new one.
	moved, _, err := once.Reschedule(room, on(20, 10, 30, 11, 30), 4, at(20, 9, 31))
	if err != nil {
		t.Fatal(err)
	}
	if !moved.RemindedFor().Equal(reminded.Start) {
		t.Errorf("the rescheduled reservation was reminded of %v, want the old start %v", moved.RemindedFor(), reminded.Start)
	}
	again, events, err := moved.Remind(at(20, 10, 0))
	if err != nil {
		t.Fatalf("Remind after the rescheduling = %v, want a reminder of the new start", err)
	}
	if !again.RemindedFor().Equal(at(20, 10, 30)) || len(events) != 1 {
		t.Errorf("the reminder after the rescheduling is of %v with %d events, want of 10:30 with one", again.RemindedFor(), len(events))
	}
}

func TestRemindRefusesWhatIsNotDue(t *testing.T) {
	t.Parallel()
	confirmed := domain.Restore(reservationID, roomID, reminded, 4, ann, domain.StatusConfirmed)
	cancelled := domain.Restore(reservationID, roomID, reminded, 4, ann, domain.StatusCancelled)
	for name, tc := range map[string]struct {
		r   domain.Reservation
		now time.Time
	}{
		"a moment before it is due":       {confirmed, due.Add(-time.Nanosecond)},
		"a day before":                    {confirmed, due.Add(-24 * time.Hour)},
		"at its start":                    {confirmed, reminded.Start},
		"after its start":                 {confirmed, reminded.Start.Add(time.Minute)},
		"cancelled":                       {cancelled, due},
		"reminded of this start":          {confirmed.RestoreReminder(reminded.Start), due},
		"reminded of this start, in UTC":  {confirmed.RestoreReminder(reminded.Start.UTC()), due},
		"cancelled after it was reminded": {cancelled.RestoreReminder(reminded.Start.Add(-time.Hour)), due},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, events, err := tc.r.Remind(tc.now)
			var business *domain.Error
			if err == nil || errors.As(err, &business) || len(events) != 0 {
				t.Errorf("Remind at %s = %v with the events %v, want an error that is not a business error, and no event",
					tc.now, err, events)
			}
		})
	}
	// A reminder of another start is no reminder of this one.
	if _, _, err := confirmed.RestoreReminder(reminded.Start.Add(-time.Hour)).Remind(due); err != nil {
		t.Errorf("a reservation reminded of another start: Remind = %v, want the reminder", err)
	}
}
