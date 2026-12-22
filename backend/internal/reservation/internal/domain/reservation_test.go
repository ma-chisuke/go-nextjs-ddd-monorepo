package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// The room of most tests is in Tokyo (UTC+9, no daylight saving time), so
// every test also proves that the rules read the clock of the room, not UTC.
var (
	tokyo         = time.FixedZone("Asia/Tokyo", 9*60*60)
	roomID        = domain.RoomID{0x01, 0x93, 0xa6, 0xf0, 0x7b, 0x5c, 0x7e, 0x2a, 0x9c, 0x3d, 0x1f, 0x2e, 0x3d, 0x4c, 0x5b, 0x6a}
	reservationID = domain.ReservationID{0x01, 0x93, 0xa6, 0xf1, 0, 0, 0x70, 0, 0x80, 0, 0, 0, 0, 0, 0, 0x01}
	room          = domain.Room{
		ID:       roomID,
		Capacity: 8,
		Hours:    domain.OpeningHours{Opens: domain.NewTimeOfDay(9, 0), Closes: domain.NewTimeOfDay(18, 0)},
		TimeZone: tokyo,
	}
	// now is 10:00 in Tokyo on 18 November 2026.
	now = at(18, 10, 0)
	// ann books the reservations of the tests.
	ann = domain.RestoreOrganizer("ann", "organizer@example.com")
)

// at returns hour:minute in Tokyo on the given day of November 2026.
func at(day, hour, minute int) time.Time {
	return time.Date(2026, time.November, day, hour, minute, 0, 0, tokyo)
}

// on returns the period from h1:m1 to h2:m2 in Tokyo on the given day.
func on(day, h1, m1, h2, m2 int) domain.Period {
	return domain.Period{Start: at(day, h1, m1), End: at(day, h2, m2)}
}

func wantKind(t *testing.T, err error, kind domain.Kind) {
	t.Helper()
	var business *domain.Error
	if !errors.As(err, &business) || business.Kind != kind {
		t.Errorf("got the error %v, want a business error of kind %d", err, kind)
	}
}

func book(t *testing.T, period domain.Period) domain.Reservation {
	t.Helper()
	r, _, err := domain.Book(reservationID, room, period, 4, ann, now)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestBook(t *testing.T) {
	t.Parallel()
	// A room that is open almost all day, for the periods around midnight.
	lateRoom := room
	lateRoom.Hours = domain.OpeningHours{Opens: domain.NewTimeOfDay(0, 0), Closes: domain.NewTimeOfDay(23, 45)}
	// A room without a time zone reads its opening hours in UTC.
	utcRoom := room
	utcRoom.TimeZone = nil
	// A room that was retired a day ago takes no booking, whatever the
	// terms, and so does a room retired one nanosecond after the zero time.
	retiredRoom := room
	retiredRoom.RetiredAt = at(17, 10, 0)
	barelyRetired := room
	barelyRetired.RetiredAt = time.Time{}.Add(time.Nanosecond)

	tests := []struct {
		name      string
		room      domain.Room
		period    domain.Period
		attendees int32
		kind      domain.Kind // 0: the booking succeeds
	}{
		{"one hour inside the opening hours", room, on(20, 10, 0, 11, 0), 4, 0},
		{"exactly the longest period", room, on(20, 10, 0, 14, 0), 4, 0},
		{"one step longer than the longest period", room, on(20, 10, 0, 14, 15), 4, domain.KindPeriodTooLong},
		{"ends when it starts", room, on(20, 10, 0, 10, 0), 4, domain.KindPeriodOutOfOrder},
		{"ends before it starts", room, on(20, 11, 0, 10, 0), 4, domain.KindPeriodOutOfOrder},
		{"starts off the grid", room, on(20, 10, 5, 11, 0), 4, domain.KindPeriodMisaligned},
		{"ends off the grid", room, on(20, 10, 0, 10, 50), 4, domain.KindPeriodMisaligned},
		{"starts one second off the grid", room, domain.Period{Start: at(20, 10, 0).Add(time.Second), End: at(20, 11, 0)}, 4, domain.KindPeriodMisaligned},
		{"starts now", room, on(18, 10, 0, 11, 0), 4, 0},
		{"started one step ago", room, on(18, 9, 45, 11, 0), 4, domain.KindPeriodInPast},
		{"started yesterday", room, on(17, 10, 0, 11, 0), 4, domain.KindPeriodInPast},
		{"nobody attends", room, on(20, 10, 0, 11, 0), 0, domain.KindNoAttendees},
		{"the organizer alone attends", room, on(20, 10, 0, 11, 0), 1, 0},
		{"the attendees fill the room", room, on(20, 10, 0, 11, 0), 8, 0},
		{"one attendee too many", room, on(20, 10, 0, 11, 0), 9, domain.KindOverCapacity},
		{"starts when the room opens", room, on(20, 9, 0, 10, 0), 4, 0},
		{"ends when the room closes", room, on(20, 17, 0, 18, 0), 4, 0},
		{"starts before the room opens", room, on(20, 8, 45, 10, 0), 4, domain.KindOutsideOpeningHours},
		{"ends after the room closes", room, on(20, 17, 0, 18, 15), 4, domain.KindOutsideOpeningHours},
		{
			"inside the opening hours in UTC, after them in Tokyo", room,
			domain.Period{Start: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC)},
			4, domain.KindOutsideOpeningHours,
		},
		{"ends when a late room closes", lateRoom, on(20, 23, 0, 23, 45), 4, 0},
		{"runs into the next day", lateRoom, domain.Period{Start: at(20, 23, 30), End: at(21, 0, 15)}, 4, domain.KindOutsideOpeningHours},
		{
			"inside the opening hours of a room without a time zone", utcRoom,
			domain.Period{Start: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC)},
			4, 0,
		},
		{"inside the opening hours in Tokyo, before them in UTC", utcRoom, on(20, 10, 0, 11, 0), 4, domain.KindOutsideOpeningHours},
		{"a retired room", retiredRoom, on(20, 10, 0, 11, 0), 4, domain.KindRoomRetired},
		{"a room retired just after the zero time", barelyRetired, on(20, 10, 0, 11, 0), 4, domain.KindRoomRetired},
		// The retirement comes before every rule of the terms: no other
		// period or number of attendees books a retired room.
		{"a retired room for terms that break a rule", retiredRoom, on(18, 9, 45, 11, 0), 9, domain.KindRoomRetired},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, events, err := domain.Book(reservationID, tt.room, tt.period, tt.attendees, ann, now)
			if tt.kind != 0 {
				wantKind(t, err, tt.kind)
				if len(events) != 0 {
					t.Errorf("a rejected booking has the events %v", events)
				}
				return
			}
			if err != nil {
				t.Fatalf("got the error %v, want a booking", err)
			}
			if r.ID() != reservationID || r.Room() != roomID || r.Period() != tt.period ||
				r.Attendees() != tt.attendees || r.Organizer() != ann || r.Status() != domain.StatusConfirmed {
				t.Errorf("the reservation is not the one that was booked: %+v", r)
			}
			want := domain.ReservationConfirmed{
				Reservation: reservationID, Room: roomID, Period: tt.period,
				Attendees: tt.attendees, Organizer: "organizer@example.com", OccurredAt: now,
			}
			if len(events) != 1 || events[0] != want {
				t.Errorf("got the events %+v, want one %+v", events, want)
			}
		})
	}
}

func TestReschedule(t *testing.T) {
	t.Parallel()
	original := book(t, on(20, 10, 0, 11, 0))

	moved, events, err := original.Reschedule(room, on(20, 14, 0, 16, 0), 6, now)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Period() != on(20, 14, 0, 16, 0) || moved.Attendees() != 6 || moved.ID() != reservationID || moved.Status() != domain.StatusConfirmed {
		t.Errorf("the reservation did not move: %+v", moved)
	}
	if original.Period() != on(20, 10, 0, 11, 0) || original.Attendees() != 4 {
		t.Errorf("rescheduling changed the reservation it was called on: %+v", original)
	}
	// A reschedule is an event of its own, not another confirmation, and it
	// carries the whole reservation after the change.
	want := domain.ReservationRescheduled{
		Reservation: reservationID, Room: roomID, Period: on(20, 14, 0, 16, 0),
		Attendees: 6, Organizer: "organizer@example.com", OccurredAt: now,
	}
	if len(events) != 1 || events[0] != want {
		t.Errorf("got the events %+v, want one %+v", events, want)
	}

	// Rescheduling follows the rules of booking.
	_, _, err = original.Reschedule(room, on(20, 10, 0, 14, 15), 4, now)
	wantKind(t, err, domain.KindPeriodTooLong)
	_, _, err = original.Reschedule(room, on(20, 10, 0, 11, 0), 9, now)
	wantKind(t, err, domain.KindOverCapacity)
	_, _, err = original.Reschedule(room, on(18, 9, 45, 11, 0), 4, now)
	wantKind(t, err, domain.KindPeriodInPast)

	// No reservation of a retired room is rescheduled, whatever the terms,
	// and a cancelled one says first that it is cancelled.
	retired := room
	retired.RetiredAt = at(18, 9, 0)
	_, _, err = original.Reschedule(retired, on(20, 14, 0, 16, 0), 6, now)
	wantKind(t, err, domain.KindRoomRetired)
	_, _, err = original.Reschedule(retired, on(18, 9, 45, 11, 0), 9, now)
	wantKind(t, err, domain.KindRoomRetired)
	cancelled, _, err := original.Cancel(now)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = cancelled.Reschedule(retired, on(20, 14, 0, 16, 0), 6, now)
	wantKind(t, err, domain.KindReservationCancelled)

	// The room cannot change.
	other := room
	other.ID = domain.RoomID{0xff}
	_, _, err = original.Reschedule(other, on(20, 14, 0, 16, 0), 4, now)
	var business *domain.Error
	if err == nil || errors.As(err, &business) {
		t.Errorf("got %v, want an error that is not a business error: the caller passed the wrong room", err)
	}
}

func TestCancel(t *testing.T) {
	t.Parallel()
	r := book(t, on(20, 10, 0, 11, 0))
	deadline := at(20, 9, 30)

	cancelled, events, err := r.Cancel(deadline)
	if err != nil {
		t.Fatalf("got the error %v, want a cancellation exactly 30 minutes before the start", err)
	}
	if cancelled.Status() != domain.StatusCancelled || r.Status() != domain.StatusConfirmed {
		t.Errorf("got the statuses %s and %s, want cancelled for the result and confirmed for the original", cancelled.Status(), r.Status())
	}
	// A person asked for the cancellation.
	want := domain.ReservationCancelled{
		Reservation: reservationID, Room: roomID, Period: r.Period(),
		Organizer: "organizer@example.com", Reason: domain.ReasonRequested, OccurredAt: deadline,
	}
	if len(events) != 1 || events[0] != want {
		t.Errorf("got the events %+v, want one %+v", events, want)
	}

	_, _, err = r.Cancel(deadline.Add(time.Nanosecond))
	wantKind(t, err, domain.KindCancellationTooLate)
	_, _, err = r.Cancel(at(20, 10, 30))
	wantKind(t, err, domain.KindCancellationTooLate)

	// A cancelled reservation stays as it is.
	_, _, err = cancelled.Cancel(now)
	wantKind(t, err, domain.KindReservationCancelled)
	_, _, err = cancelled.Reschedule(room, on(20, 14, 0, 15, 0), 4, now)
	wantKind(t, err, domain.KindReservationCancelled)
}

func TestCancelForRetiredRoom(t *testing.T) {
	t.Parallel()
	// Facility retired the room at 10:00 on 20 November; the reservations
	// are restored, as the use case reads them from the store.
	retiredAt := at(20, 10, 0)
	restore := func(period domain.Period, status domain.Status) domain.Reservation {
		return domain.Restore(reservationID, roomID, period, 4, ann, status)
	}
	tests := []struct {
		name   string
		period domain.Period
		// now is when Reservation learns of the retirement.
		now time.Time
	}{
		{"a reservation of a later day", on(21, 10, 0, 11, 0), at(20, 10, 5)},
		{"a reservation that starts within the notice", on(20, 10, 15, 11, 0), at(20, 10, 5)},
		{"a reservation that has started", on(20, 9, 0, 11, 0), at(20, 10, 5)},
		{"a reservation that ends just after the retirement", domain.Period{Start: at(20, 9, 0), End: retiredAt.Add(time.Nanosecond)}, at(20, 10, 5)},
		{"a reservation that ended after the retirement, before Reservation learned of it", on(20, 9, 0, 10, 15), at(20, 10, 30)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := restore(tt.period, domain.StatusConfirmed)
			cancelled, events, err := r.CancelForRetiredRoom(retiredAt, tt.now)
			if err != nil {
				t.Fatalf("got the error %v, want the cancellation: no notice applies to a retired room", err)
			}
			if cancelled.Status() != domain.StatusCancelled || r.Status() != domain.StatusConfirmed ||
				cancelled.Period() != tt.period || cancelled.ID() != reservationID {
				t.Errorf("got %+v from %+v, want the reservation cancelled and the original as it was", cancelled, r)
			}
			// Nobody asked for the cancellation: the room was retired.
			want := domain.ReservationCancelled{
				Reservation: reservationID, Room: roomID, Period: tt.period,
				Organizer: "organizer@example.com", Reason: domain.ReasonRoomRetired, OccurredAt: tt.now,
			}
			if len(events) != 1 || events[0] != want {
				t.Errorf("got the events %+v, want one %+v", events, want)
			}
		})
	}

	// A cancelled reservation stays as it is, also when its room is retired.
	_, events, err := restore(on(21, 10, 0, 11, 0), domain.StatusCancelled).CancelForRetiredRoom(retiredAt, now)
	wantKind(t, err, domain.KindReservationCancelled)
	if len(events) != 0 {
		t.Errorf("a refused cancellation has the events %v", events)
	}

	// A reservation that ended by the retirement held the room while it was
	// in use: the caller handed over the wrong one.
	for _, period := range []domain.Period{on(20, 9, 0, 10, 0), on(19, 9, 0, 10, 0)} {
		_, events, err := restore(period, domain.StatusConfirmed).CancelForRetiredRoom(retiredAt, at(20, 10, 5))
		var business *domain.Error
		if err == nil || errors.As(err, &business) || len(events) != 0 {
			t.Errorf("the reservation of %v: got %v and the events %v, want an error that is not a business error, and no event",
				period, err, events)
		}
	}
}

func TestRestore(t *testing.T) {
	t.Parallel()
	// The store may hold a reservation that the rules would reject today,
	// such as one in the past.
	period := on(1, 10, 0, 11, 0)
	r := domain.Restore(reservationID, roomID, period, 3, ann, domain.StatusConfirmed)
	if r.ID() != reservationID || r.Room() != roomID || r.Period() != period || r.Attendees() != 3 ||
		r.Organizer() != ann || r.Status() != domain.StatusConfirmed {
		t.Errorf("the restored reservation is not the stored one: %+v", r)
	}
	_, _, err := r.Cancel(now)
	wantKind(t, err, domain.KindCancellationTooLate)
}

// The detail of a business error tells people what in their request breaks
// which rule, with the numbers of the rule.
func TestErrorDetails(t *testing.T) {
	t.Parallel()
	refused := func(room domain.Room, period domain.Period, attendees int32) error {
		_, _, err := domain.Book(reservationID, room, period, attendees, ann, now)
		return err
	}
	utcRoom := room
	utcRoom.TimeZone = nil
	booked := book(t, on(20, 10, 0, 11, 0))
	_, _, tooLate := booked.Cancel(at(20, 9, 45))
	cancelled, _, err := booked.Cancel(now)
	if err != nil {
		t.Fatal(err)
	}
	_, _, cancelledAgain := cancelled.Cancel(now)
	_, _, rescheduledCancelled := cancelled.Reschedule(room, on(20, 14, 0, 15, 0), 4, now)
	// Retired at 09:00 in Tokyo, which is midnight in UTC.
	retired := room
	retired.RetiredAt = at(18, 9, 0)
	_, _, rescheduledRetired := booked.Reschedule(retired, on(20, 14, 0, 15, 0), 4, now)

	tests := []struct {
		name string
		err  error
		want string
	}{
		{"out of order", refused(room, on(20, 11, 0, 10, 0), 4), "The period must end after it starts."},
		{"off the grid", refused(room, on(20, 10, 5, 11, 0), 4), "The period must start and end on a multiple of 15 minutes, such as 10:00, 10:15, or 10:30."},
		{"too long", refused(room, on(20, 10, 0, 14, 15), 4), "The period lasts 255 minutes, and a reservation lasts at most 4 hours."},
		{"in the past", refused(room, on(18, 9, 45, 11, 0), 4), "The period starts in the past."},
		{"nobody attends", refused(room, on(20, 10, 0, 11, 0), 0), "A reservation has at least 1 attendee."},
		{"over capacity", refused(room, on(20, 10, 0, 11, 0), 9), "The room holds 8 people, and 9 attend."},
		{
			"outside the opening hours", refused(room, on(20, 8, 45, 10, 0), 4),
			"The room is open from 09:00 to 18:00 in Asia/Tokyo, and the period must lie inside these hours on one day.",
		},
		{
			"outside the opening hours of a room without a time zone", refused(utcRoom, on(20, 10, 0, 11, 0), 4),
			"The room is open from 09:00 to 18:00 in UTC, and the period must lie inside these hours on one day.",
		},
		{
			"cancelled too late", tooLate,
			"A reservation can be cancelled until 30 minutes before it starts, and that was at 2026-11-20T00:30:00Z.",
		},
		{"cancelled again", cancelledAgain, "The reservation is cancelled already."},
		{"rescheduled after its cancellation", rescheduledCancelled, "The reservation is cancelled, so it cannot be rescheduled."},
		{"a retired room", refused(retired, on(20, 10, 0, 11, 0), 4), "The room was retired at 2026-11-18T00:00:00Z, so it can no longer be booked."},
		{
			"rescheduled in a retired room", rescheduledRetired,
			"The room was retired at 2026-11-18T00:00:00Z, so its reservations can no longer be rescheduled.",
		},
	}
	for _, tt := range tests {
		var business *domain.Error
		if !errors.As(tt.err, &business) || business.Error() != tt.want {
			t.Errorf("%s: got the error %v, want a business error that says %q", tt.name, tt.err, tt.want)
		}
	}
}

func TestPeriodOverlaps(t *testing.T) {
	t.Parallel()
	base := on(20, 10, 0, 11, 0)
	tests := []struct {
		name  string
		other domain.Period
		want  bool
	}{
		{"ends when the other starts", on(20, 9, 0, 10, 0), false},
		{"starts when the other ends", on(20, 11, 0, 12, 0), false},
		{"shares one step at the start", on(20, 9, 0, 10, 15), true},
		{"shares one step at the end", on(20, 10, 45, 12, 0), true},
		{"lies inside the other", on(20, 10, 15, 10, 45), true},
		{"holds the other", on(20, 9, 0, 12, 0), true},
		{"is the same", base, true},
		{"is on another day", on(21, 10, 0, 11, 0), false},
	}
	for _, tt := range tests {
		if got := base.Overlaps(tt.other); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
		if got := tt.other.Overlaps(base); got != tt.want {
			t.Errorf("%s, the other way round: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestTimeOfDay(t *testing.T) {
	t.Parallel()
	tod := domain.NewTimeOfDay(9, 5)
	if tod.Hour() != 9 || tod.Minute() != 5 || tod.String() != "09:05" {
		t.Errorf("got %d:%d (%s), want 9:5 (09:05)", tod.Hour(), tod.Minute(), tod)
	}
}

func TestIDText(t *testing.T) {
	t.Parallel()
	if got, want := roomID.String(), "0193a6f0-7b5c-7e2a-9c3d-1f2e3d4c5b6a"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got, want := reservationID.String(), "0193a6f1-0000-7000-8000-000000000001"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestStatusText(t *testing.T) {
	t.Parallel()
	// The zero value is no status, and neither is the number after the last
	// status.
	for status, want := range map[domain.Status]string{
		domain.StatusConfirmed:     "confirmed",
		domain.StatusCancelled:     "cancelled",
		domain.Status(0):           "Status(0)",
		domain.StatusCancelled + 1: "Status(3)",
	} {
		if got := status.String(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// Every kind is listed once, so that the tests that walk Kinds see each.
func TestKinds(t *testing.T) {
	t.Parallel()
	kinds := domain.Kinds()
	seen := map[domain.Kind]bool{}
	for i, kind := range kinds {
		if kind != domain.Kind(i+1) || seen[kind] {
			t.Errorf("Kinds()[%d] is %d: list every kind once, in the order of their values", i, kind)
		}
		seen[kind] = true
	}
	// The list ends with the last kind. A new kind goes after it, and takes
	// its place here.
	if last := domain.KindRoomRetired; len(kinds) != int(last) {
		t.Errorf("Kinds() lists %d kinds, want every kind up to %d", len(kinds), last)
	}
}
