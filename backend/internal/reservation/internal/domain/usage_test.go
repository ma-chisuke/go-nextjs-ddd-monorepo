package domain_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// utc returns hour:minute in UTC on the given day of November 2026.
func utc(day, hour, minute int) time.Time {
	return time.Date(2026, time.November, day, hour, minute, 0, 0, time.UTC)
}

// A reservation counts in the day of UTC in which it starts: 08:00 in Tokyo
// on 19 November is 23:00 UTC on 18 November.
func TestUsageDay(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		instant, want time.Time
	}{
		"midnight":                 {utc(18, 0, 0), utc(18, 0, 0)},
		"the last moment of a day": {utc(19, 0, 0).Add(-time.Nanosecond), utc(18, 0, 0)},
		"noon":                     {utc(18, 12, 30), utc(18, 0, 0)},
		"a morning in Tokyo":       {at(19, 8, 0), utc(18, 0, 0)},
		"the next day in Tokyo":    {at(19, 9, 0), utc(19, 0, 0)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := domain.UsageDay(tc.instant)
			if !got.Equal(tc.want) || got.Location() != time.UTC {
				t.Errorf("UsageDay(%v) = %v, want %v in UTC", tc.instant, got, tc.want)
			}
		})
	}
}

// usageReservation returns a reservation of the room for the period, in the
// status, with an id of its own.
func usageReservation(n byte, room domain.RoomID, period domain.Period, status domain.Status) domain.Reservation {
	return domain.Restore(domain.ReservationID{0x01, n}, room, period, 4, ann, status)
}

// The usage of the days from 17 to 19 November: each confirmed reservation
// counts whole in the room and the day of UTC of its start, also one that
// ends on the next day; a cancelled one, and one that starts before or at the
// end of the time, count nowhere. Two rooms of one day come in the order of
// their ids, after the rooms of the day before.
func TestUsageOf(t *testing.T) {
	t.Parallel()
	a, b := domain.RoomID{0x0a}, domain.RoomID{0x0b}
	from, until := utc(17, 0, 0), utc(20, 0, 0)
	reservations := []domain.Reservation{
		usageReservation(1, b, domain.Period{Start: utc(18, 9, 0), End: utc(18, 10, 0)}, domain.StatusConfirmed),
		usageReservation(2, a, domain.Period{Start: utc(18, 13, 0), End: utc(18, 15, 30)}, domain.StatusConfirmed),
		// From 23:00 to 01:00 UTC: 08:00 to 10:00 in Tokyo on the 19th.
		usageReservation(3, a, on(19, 8, 0, 10, 0), domain.StatusConfirmed),
		usageReservation(4, a, domain.Period{Start: utc(18, 9, 0), End: utc(18, 10, 0)}, domain.StatusConfirmed),
		usageReservation(5, b, domain.Period{Start: utc(19, 9, 0), End: utc(19, 9, 15)}, domain.StatusCancelled),
		usageReservation(6, b, domain.Period{Start: from, End: utc(17, 0, 45)}, domain.StatusConfirmed),
		usageReservation(7, a, domain.Period{Start: from.Add(-15 * time.Minute), End: from}, domain.StatusConfirmed),
		usageReservation(8, a, domain.Period{Start: until, End: utc(20, 1, 0)}, domain.StatusConfirmed),
		usageReservation(9, b, domain.Period{Start: until.Add(-15 * time.Minute), End: until.Add(3*time.Hour + 45*time.Minute)}, domain.StatusConfirmed),
	}
	want := []domain.RoomUsage{
		{Room: b, Day: utc(17, 0, 0), Reservations: 1, Minutes: 45},
		{Room: a, Day: utc(18, 0, 0), Reservations: 3, Minutes: 60 + 150 + 120},
		{Room: b, Day: utc(18, 0, 0), Reservations: 1, Minutes: 60},
		{Room: b, Day: utc(19, 0, 0), Reservations: 1, Minutes: 240},
	}
	got := domain.UsageOf(reservations, from, until)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("UsageOf =\n%v\nwant\n%v", got, want)
	}
	for _, u := range got {
		if u.Day.Location() != time.UTC {
			t.Errorf("the day %v is not in UTC", u.Day)
		}
	}
	slices.Reverse(reservations)
	if again := domain.UsageOf(reservations, from, until); fmt.Sprint(again) != fmt.Sprint(want) {
		t.Errorf("UsageOf of the reservations in the reverse order =\n%v\nwant\n%v", again, want)
	}
}

// Without a confirmed reservation that starts in the time, there is no usage.
func TestUsageOfNothing(t *testing.T) {
	t.Parallel()
	cancelled := usageReservation(1, roomID, domain.Period{Start: utc(18, 9, 0), End: utc(18, 10, 0)}, domain.StatusCancelled)
	for name, reservations := range map[string][]domain.Reservation{
		"no reservation":      nil,
		"a cancelled one":     {cancelled},
		"one after the time":  {usageReservation(2, roomID, domain.Period{Start: utc(20, 9, 0), End: utc(20, 10, 0)}, domain.StatusConfirmed)},
		"one before the time": {usageReservation(3, roomID, domain.Period{Start: utc(16, 23, 0), End: utc(17, 1, 0)}, domain.StatusConfirmed)},
	} {
		if got := domain.UsageOf(reservations, utc(17, 0, 0), utc(20, 0, 0)); len(got) != 0 {
			t.Errorf("%s: UsageOf = %v, want no usage", name, got)
		}
	}
}
