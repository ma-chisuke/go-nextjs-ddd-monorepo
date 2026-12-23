package domain

import (
	"cmp"
	"slices"
	"time"
)

// RoomUsage is the usage of a room on one day: how many confirmed
// reservations of the room start on that day, and for how many minutes they
// hold the room in all. The job summarize-usage keeps it for each room and
// each day that is over (TPL-0036).
//
// A day is a day of UTC (UsageDay): Reservation does not keep the time zone
// of a room, which Facility owns, and the job, a task of its own, calls no
// API to ask for it. So the day of a reservation in the usage can differ from
// the day on which it falls in the time zone of its room.
type RoomUsage struct {
	// Room is the room.
	Room RoomID
	// Day is the day, as its midnight in UTC.
	Day time.Time
	// Reservations counts the confirmed reservations of the room that start
	// on the day, one at least.
	Reservations int
	// Minutes is how long those reservations hold the room, in minutes, each
	// counted whole.
	Minutes int
}

// UsageDay returns the day of UTC that holds the instant, as its midnight in
// UTC: the day in which a reservation that starts at the instant counts in
// the usage of its room. A reservation counts in the day in which it starts,
// whole, also when it ends after midnight: one from 23:00 to 01:00 UTC, such
// as one from 08:00 to 10:00 in Tokyo, counts its 120 minutes in the day of
// 23:00.
func UsageDay(instant time.Time) time.Time {
	year, month, day := instant.UTC().Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// UsageOf returns the usage of each room on each day from the instant from
// up to the instant until, of the reservations: each confirmed reservation
// that starts in that time counts in the usage of its room on the day in
// which it starts (UsageDay), and a cancelled reservation counts nowhere. A
// room and a day without a confirmed reservation that starts on it have no
// usage. The usage comes in the order of the day, and then of the room.
//
// The store of the usage computes the same in the database (app.UsageStore),
// and its integration test holds the two together.
func UsageOf(reservations []Reservation, from, until time.Time) []RoomUsage {
	type key struct {
		room RoomID
		day  time.Time
	}
	byKey := map[key]RoomUsage{}
	for _, r := range reservations {
		start := r.Period().Start
		if r.Status() != StatusConfirmed || start.Before(from) || !start.Before(until) {
			continue
		}
		k := key{room: r.Room(), day: UsageDay(start)}
		usage := byKey[k]
		usage.Room, usage.Day = k.room, k.day
		usage.Reservations++
		usage.Minutes += int(r.Period().Length() / time.Minute)
		byKey[k] = usage
	}
	usage := make([]RoomUsage, 0, len(byKey))
	for _, u := range byKey {
		usage = append(usage, u)
	}
	slices.SortFunc(usage, func(a, b RoomUsage) int {
		return cmp.Or(a.Day.Compare(b.Day), slices.Compare(a.Room[:], b.Room[:]))
	})
	return usage
}
