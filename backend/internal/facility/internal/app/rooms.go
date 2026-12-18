// Package app holds the use cases of the Facility context.
//
// Facility is a supporting subdomain: its rules are few and simple. So each
// use case is a transaction script that checks its input and calls the
// generated queries directly, and the context has no domain layer (TPL-0003).
// It calls them in a function that it hands to Transactions, which runs the
// function in one transaction (TPL-0032).
package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/adapter/postgres"
)

// Room is a room that can be booked.
type Room struct {
	ID   uuid.UUID
	Name string
	// Capacity has the type that the API document and the database give it,
	// so that it needs no conversion on its way.
	Capacity int32
	// OpenFrom and OpenUntil are the times of day between which the room can
	// be used, read in TimeZone.
	OpenFrom  TimeOfDay
	OpenUntil TimeOfDay
	// TimeZone is the name of an IANA time zone.
	TimeZone  string
	CreatedAt time.Time
}

// Rooms holds the use cases about rooms.
type Rooms struct {
	tx    Transactions
	now   func() time.Time
	newID func() (uuid.UUID, error)
}

// NewRooms returns the use cases, which run their database work through tx.
// now gives the current time.
func NewRooms(tx Transactions, now func() time.Time) *Rooms {
	return &Rooms{tx: tx, now: now, newID: uuid.NewV7}
}

// RegisterRoomInput is what RegisterRoom needs.
type RegisterRoomInput struct {
	// Actor is who registers the room: a person of the staff.
	Actor     Actor
	Name      string
	Capacity  int32
	OpenFrom  TimeOfDay
	OpenUntil TimeOfDay
	TimeZone  string
}

// RegisterRoom registers a room. Only staff registers a room. The room must
// open before it closes, its time zone must exist, and its name must not be
// taken.
func (r *Rooms) RegisterRoom(ctx context.Context, in RegisterRoomInput) (Room, error) {
	if err := mayRegisterRoom(in.Actor); err != nil {
		return Room{}, err
	}
	if !in.OpenFrom.Before(in.OpenUntil) {
		return Room{}, newError(KindInvalidOpeningHours, fmt.Sprintf("openFrom %s is not before openUntil %s", in.OpenFrom, in.OpenUntil))
	}
	if _, err := time.LoadLocation(in.TimeZone); err != nil || in.TimeZone == "Local" {
		return Room{}, newError(KindUnknownTimeZone, fmt.Sprintf("%q is not the name of an IANA time zone", in.TimeZone))
	}
	id, err := r.newID()
	if err != nil {
		return Room{}, fmt.Errorf("register room: new id: %w", err)
	}
	params := postgres.InsertRoomParams{
		ID:        id,
		Name:      in.Name,
		Capacity:  in.Capacity,
		OpenFrom:  in.OpenFrom.pg(),
		OpenUntil: in.OpenUntil.pg(),
		TimeZone:  in.TimeZone,
		CreatedAt: r.now(),
	}
	var row postgres.Room
	err = r.tx.Run(ctx, func(q postgres.Querier) error {
		var err error
		row, err = q.InsertRoom(ctx, params)
		return err
	})
	if postgres.IsUniqueViolation(err, "rooms_name_key") {
		return Room{}, newError(KindRoomNameTaken, fmt.Sprintf("a room named %q exists", in.Name))
	}
	if err != nil {
		return Room{}, fmt.Errorf("register room: %w", conflicts(err))
	}
	return roomFrom(row), nil
}

// GetRoomInput is what GetRoom needs.
type GetRoomInput struct {
	// Actor is who reads the room: any person, or the process of another
	// context.
	Actor Actor
	// Room is the id of the room.
	Room uuid.UUID
}

// GetRoom returns the room with the given id. It reads on the writer: the
// room may have been registered a moment ago, and Reservation asks for it to
// book it.
func (r *Rooms) GetRoom(ctx context.Context, in GetRoomInput) (Room, error) {
	var row postgres.Room
	err := r.tx.Run(ctx, func(q postgres.Querier) error {
		var err error
		row, err = q.GetRoom(ctx, in.Room)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Room{}, newError(KindRoomNotFound, fmt.Sprintf("no room has the id %s", in.Room))
	}
	if err != nil {
		return Room{}, fmt.Errorf("get room: %w", conflicts(err))
	}
	return roomFrom(row), nil
}

// cursor is the position after the last room of a page: rooms are listed in
// the order of (name, id).
type cursor struct {
	Name string    `json:"n"`
	ID   uuid.UUID `json:"i"`
}

// ListRoomsInput is what ListRooms needs.
type ListRoomsInput struct {
	// Actor is who lists the rooms: any person, or the process of another
	// context.
	Actor Actor
	// Limit is the largest number of rooms in the page.
	Limit int32
	// Cursor is the cursor of the page before, or empty for the first page.
	Cursor string
}

// ListRooms returns at most Limit rooms after Cursor, in the order of their
// names, and the cursor of the next page. The next cursor is empty on the
// last page. An empty cursor asks for the first page.
//
// It reads through ReadStale, on a reader when the service has one: the list
// may lack a room that was registered a moment ago (TPL-0032).
func (r *Rooms) ListRooms(ctx context.Context, in ListRoomsInput) (rooms []Room, next string, err error) {
	limit := in.Limit
	var c cursor
	if in.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(in.Cursor)
		if err != nil || json.Unmarshal(raw, &c) != nil {
			return nil, "", newError(KindInvalidCursor, "the cursor is not one that this API returned")
		}
	}
	// One row more than the page, to learn whether another page follows.
	params := postgres.ListRoomsParams{
		AfterName: c.Name,
		AfterID:   c.ID,
		PageSize:  limit + 1,
	}
	var rows []postgres.Room
	err = r.tx.ReadStale(ctx, func(q postgres.Reads) error {
		var err error
		rows, err = q.ListRooms(ctx, params)
		return err
	})
	if err != nil {
		return nil, "", fmt.Errorf("list rooms: %w", conflicts(err))
	}
	if len(rows) > int(limit) {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		raw, err := json.Marshal(cursor{Name: last.Name, ID: last.ID})
		if err != nil {
			return nil, "", fmt.Errorf("list rooms: cursor: %w", err)
		}
		next = base64.RawURLEncoding.EncodeToString(raw)
	}
	rooms = make([]Room, 0, len(rows))
	for _, row := range rows {
		rooms = append(rooms, roomFrom(row))
	}
	return rooms, next, nil
}

func roomFrom(row postgres.Room) Room {
	return Room{
		ID:        row.ID,
		Name:      row.Name,
		Capacity:  row.Capacity,
		OpenFrom:  timeOfDayFrom(row.OpenFrom),
		OpenUntil: timeOfDayFrom(row.OpenUntil),
		TimeZone:  row.TimeZone,
		CreatedAt: row.CreatedAt.UTC(),
	}
}

// TimeOfDay is a time of day in minutes after midnight.
type TimeOfDay int

// ParseTimeOfDay reads a time of day written as "HH:MM" on a 24-hour clock.
func ParseTimeOfDay(s string) (TimeOfDay, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a time of day in the form HH:MM", s)
	}
	return TimeOfDay(t.Hour()*60 + t.Minute()), nil
}

// String writes the time of day as "HH:MM".
func (t TimeOfDay) String() string {
	return fmt.Sprintf("%02d:%02d", int(t)/60, int(t)%60)
}

// Before reports whether t is earlier in the day than u.
func (t TimeOfDay) Before(u TimeOfDay) bool {
	return t < u
}

func (t TimeOfDay) pg() pgtype.Time {
	return pgtype.Time{Microseconds: int64(t) * int64(time.Minute/time.Microsecond), Valid: true}
}

func timeOfDayFrom(t pgtype.Time) TimeOfDay {
	return TimeOfDay(t.Microseconds / int64(time.Minute/time.Microsecond))
}
