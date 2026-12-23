// Package apptest provides in-memory stand-ins for the ports of the
// Reservation context, for tests that run without a database or the
// Facility API. The fake of the transactions runs each function as the
// adapter does, and its stores keep the rules of the database that the use
// cases rely on: versions, the exclusion of overlapping confirmed
// reservations, unique idempotency keys, the order of a listing, the first
// record of a retired room, the facts of the inbox, and the usage of the
// rooms, which it computes by the rule of the domain. The tests against a
// real database (build tag integration) check the database itself, and the
// holds and the locks of rooms, which the fake needs no more than its one
// transaction at a time. The fake also keeps the envelopes of each change
// that it committed, which its mapping made, so that a test can see which
// domain events a use case stored, and with which sequence.
package apptest

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/job"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/reservation/internal/domain"
)

// Tries is how often Run runs a function at most, as the adapter does.
const Tries = 3

// errConflict is what a write returns when another transaction committed
// since the run of the function began.
var errConflict = errors.New("apptest: another transaction committed since this one began")

// Store implements app.Transactions in memory. The zero value holds nothing.
//
// Run runs a function on a copy of what the store holds, and keeps the copy
// only when the function returns nil, as a transaction commits or rolls
// back. One function runs at a time.
//
// A write of a function meets a conflict when another transaction committed
// since its run began; Meanwhile makes one commit. Run then runs the function
// again, three times at most, and then returns app.ErrTooManyConflicts. The
// fake is stricter than the database, which, under read committed, answers
// with a conflict only a write to a row that changed. A test that needs a
// conflict asks for one.
type Store struct {
	mu        sync.Mutex
	committed state
	// commits counts the transactions that committed.
	commits int
	// meanwhile holds the changes that other transactions commit, one in
	// each of the next runs that write.
	meanwhile []func(app.Stores) error
	runs      int
	// locks holds the jobs whose lock another run holds (TakeLock).
	locks map[string]bool

	mappingOnce sync.Once
	mapping     *Mapping
}

var _ app.Transactions = (*Store)(nil)

// state is what the store holds.
type state struct {
	rows   []row
	keys   map[string]app.IdempotencyKey
	events []event.Envelope
	// retired holds when each retired room was retired.
	retired map[domain.RoomID]time.Time
	// facts are the facts of the inbox.
	facts map[uuid.UUID]bool
	// usage holds the usage of the rooms, by its day and its room.
	usage map[usageKey]Usage
}

// usageKey is the key of the usage of a room on a day.
type usageKey struct {
	day  time.Time
	room domain.RoomID
}

// Usage is the usage of a room on a day as the store keeps it: with the time
// of the run that wrote its numbers.
type Usage struct {
	domain.RoomUsage
	SummarizedAt time.Time
}

type row struct {
	reservation domain.Reservation
	version     app.Version
}

func (s state) clone() state {
	return state{
		rows: slices.Clone(s.rows), keys: maps.Clone(s.keys), events: slices.Clone(s.events),
		retired: maps.Clone(s.retired), facts: maps.Clone(s.facts), usage: maps.Clone(s.usage),
	}
}

// Run runs fn on a copy of what the store holds, and keeps the copy when fn
// returns nil. When fn returns a conflict of a write, Run runs it again on a
// new copy, three times at most.
func (s *Store) Run(_ context.Context, fn func(app.Stores) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.run(func(t *tx) error { return fn(t.stores()) })
}

// HandleFact runs fn as Run does, after each run recorded the fact in its
// copy, and skips fn when the store holds the fact already. It reports
// whether fn ran in the run that was kept.
func (s *Store) HandleFact(_ context.Context, fact event.Fact, fn func(app.Stores) error) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var handled bool
	err := s.run(func(t *tx) error {
		handled = false
		if t.state.facts[fact.ID] {
			return nil
		}
		if t.state.facts == nil {
			t.state.facts = map[uuid.UUID]bool{}
		}
		t.state.facts[fact.ID] = true
		handled = true
		return fn(t.stores())
	})
	if err != nil {
		return false, err
	}
	return handled, nil
}

// RunJob runs fn as HandleFact does, for the fact of the invocation of a job,
// and skips fn while another run holds the lock of the job (TakeLock): the
// fact is recorded all the same, as the adapter does. It reports how the run
// that was kept ended.
func (s *Store) RunJob(_ context.Context, inv job.Invocation, fn func(app.Stores) error) (job.Outcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var outcome job.Outcome
	err := s.run(func(t *tx) error {
		if t.state.facts[inv.Fact.ID] {
			outcome = job.HandledBefore
			return nil
		}
		if t.state.facts == nil {
			t.state.facts = map[uuid.UUID]bool{}
		}
		t.state.facts[inv.Fact.ID] = true
		if s.locks[inv.Job] {
			outcome = job.LockTaken
			return nil
		}
		outcome = job.Ran
		return fn(t.stores())
	})
	if err != nil {
		return 0, err
	}
	return outcome, nil
}

// TakeLock takes the lock of the job, as a run that holds it does: every run
// of the job finds the lock taken until ReleaseLock.
func (s *Store) TakeLock(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locks == nil {
		s.locks = map[string]bool{}
	}
	s.locks[name] = true
}

// ReleaseLock gives the lock of the job back.
func (s *Store) ReleaseLock(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.locks, name)
}

// Facts returns how many facts the inbox holds.
func (s *Store) Facts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.committed.facts)
}

// Retired returns when the store recorded that the room was retired, or the
// zero time.
func (s *Store) Retired(room domain.RoomID) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.committed.retired[room]
}

// Usage returns the usage of the rooms that the store keeps, in the order of
// the day and then of the room.
func (s *Store) Usage() []Usage {
	s.mu.Lock()
	defer s.mu.Unlock()
	usage := slices.Collect(maps.Values(s.committed.usage))
	slices.SortFunc(usage, func(a, b Usage) int {
		return cmp.Or(a.Day.Compare(b.Day), slices.Compare(a.Room[:], b.Room[:]))
	})
	return usage
}

// run runs try, with the lock of the store held, on a copy of what the store
// holds, and keeps the copy when try returns nil; after a conflict of a
// write, it runs try again on a new copy, three times at most.
func (s *Store) run(try func(*tx) error) error {
	var err error
	for range Tries {
		s.runs++
		t := &tx{store: s, state: s.committed.clone(), begun: s.commits}
		err = try(t)
		if err == nil {
			s.commit(t)
			return nil
		}
		if !errors.Is(err, errConflict) {
			return err
		}
	}
	return fmt.Errorf("%w: %w", app.ErrTooManyConflicts, err)
}

// ReadStale runs fn on a copy of what the store holds, which it never keeps.
func (s *Store) ReadStale(_ context.Context, fn func(app.ReadStores) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := &tx{store: s, state: s.committed.clone(), begun: s.commits}
	return fn(app.ReadStores{Reservations: reservations{t}})
}

// Meanwhile lets other transactions make the changes and commit, each in one
// of the next runs of a function that write: after the function has read,
// at its first write. That write meets a conflict, as in the database when
// the change touched a row that the function read, and Run runs the
// function again, which sees the change. A change that does nothing still
// commits, and makes the conflict alone.
func (s *Store) Meanwhile(changes ...func(app.Stores) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.meanwhile = append(s.meanwhile, changes...)
}

// Runs returns how often the store has run a function in Run.
func (s *Store) Runs() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runs
}

// Mapping returns the mapping of the use cases over the store: each call
// returns the same one. Events reads the domain events back from what it
// made.
func (s *Store) Mapping() *Mapping {
	s.mappingOnce.Do(func() { s.mapping = &Mapping{} })
	return s.mapping
}

// Envelopes returns the envelopes that the store keeps, in the order in
// which the changes that they report were committed.
func (s *Store) Envelopes() []event.Envelope {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.committed.events)
}

// Events returns the domain events of the envelopes that the store keeps,
// in the order in which the changes that they report were committed. The
// mapping of the store (Mapping) made the envelopes; an envelope that it did
// not make becomes nil.
func (s *Store) Events() []domain.Event {
	m := s.Mapping()
	envelopes := s.Envelopes()
	out := make([]domain.Event, 0, len(envelopes))
	for _, e := range envelopes {
		out = append(out, m.eventOf(e))
	}
	return out
}

func (s *Store) commit(t *tx) {
	s.committed = t.state
	s.commits++
}

// tx is one transaction: a copy of what the store held when it began.
type tx struct {
	store *Store
	state state
	// begun is the number of commits when the transaction began.
	begun int
	// other marks the transaction of a change of Meanwhile.
	other bool
}

func (t *tx) stores() app.Stores {
	return app.Stores{Reservations: reservations{t}, Keys: keys{t}, Events: events{t}, Rooms: rooms{t}, Usage: usage{t}}
}

// write lets a change of Meanwhile commit first, and returns errConflict when
// another transaction committed since this one began.
func (t *tx) write() error {
	s := t.store
	if !t.other && len(s.meanwhile) > 0 {
		change := s.meanwhile[0]
		s.meanwhile = s.meanwhile[1:]
		other := &tx{store: s, state: s.committed.clone(), begun: s.commits, other: true}
		if err := change(other.stores()); err != nil {
			return fmt.Errorf("apptest: the change of another transaction: %w", err)
		}
		s.commit(other)
	}
	if s.commits != t.begun {
		return errConflict
	}
	return nil
}

func (t *tx) overlaps(room domain.RoomID, period domain.Period, except domain.ReservationID) bool {
	for _, stored := range t.state.rows {
		r := stored.reservation
		if r.ID() != except && r.Room() == room && r.Status() == domain.StatusConfirmed && r.Period().Overlaps(period) {
			return true
		}
	}
	return false
}

// reservations implements app.ReservationStore over a transaction.
type reservations struct{ tx *tx }

// Get returns the reservation with the id, or app.ErrNotFound.
func (s reservations) Get(_ context.Context, id domain.ReservationID) (app.Versioned, error) {
	for _, stored := range s.tx.state.rows {
		if stored.reservation.ID() == id {
			return app.Versioned{Reservation: stored.reservation, Version: stored.version}, nil
		}
	}
	return app.Versioned{}, app.ErrNotFound
}

// Overlaps reports whether a confirmed reservation of the room, other than
// except, overlaps the period.
func (s reservations) Overlaps(_ context.Context, room domain.RoomID, period domain.Period, except domain.ReservationID) (bool, error) {
	return s.tx.overlaps(room, period, except), nil
}

// List returns the reservations that q selects, in the order of (start, id).
func (s reservations) List(_ context.Context, q app.ListQuery) ([]domain.Reservation, error) {
	sorted := make([]domain.Reservation, 0, len(s.tx.state.rows))
	for _, stored := range s.tx.state.rows {
		sorted = append(sorted, stored.reservation)
	}
	slices.SortFunc(sorted, compare)
	after := domain.Restore(q.AfterID, domain.RoomID{}, domain.Period{Start: q.AfterStart}, 0, domain.Organizer{}, 0)
	page := []domain.Reservation{}
	for _, r := range sorted {
		selected := compare(r, after) > 0 &&
			(q.Room == nil || r.Room() == *q.Room) &&
			(q.From == nil || r.Period().End.After(*q.From)) &&
			(q.To == nil || r.Period().Start.Before(*q.To))
		if selected && len(page) < q.Limit {
			page = append(page, r)
		}
	}
	return page, nil
}

// compare orders reservations by (start, id), as the database does.
func compare(a, b domain.Reservation) int {
	ida, idb := a.ID(), b.ID()
	return cmp.Or(a.Period().Start.Compare(b.Period().Start), slices.Compare(ida[:], idb[:]))
}

// Add stores a new reservation at version 1, and refuses it as the database
// would.
func (s reservations) Add(_ context.Context, r domain.Reservation, _ time.Time) (app.Version, error) {
	if err := s.tx.write(); err != nil {
		return 0, err
	}
	if r.Status() == domain.StatusConfirmed && s.tx.overlaps(r.Room(), r.Period(), r.ID()) {
		return 0, app.ErrOverlap
	}
	s.tx.state.rows = append(s.tx.state.rows, row{reservation: r, version: 1})
	return 1, nil
}

// Update replaces the reservation at version read, and refuses it as the
// database would.
func (s reservations) Update(_ context.Context, r domain.Reservation, read app.Version, _ time.Time) (app.Version, error) {
	if err := s.tx.write(); err != nil {
		return 0, err
	}
	for i, stored := range s.tx.state.rows {
		if stored.reservation.ID() != r.ID() || stored.version != read {
			continue
		}
		if r.Status() == domain.StatusConfirmed && s.tx.overlaps(r.Room(), r.Period(), r.ID()) {
			return 0, app.ErrOverlap
		}
		s.tx.state.rows[i] = row{reservation: r, version: read + 1}
		return read + 1, nil
	}
	return 0, fmt.Errorf("apptest: the reservation %s is not at version %d: %w", r.ID(), read, errConflict)
}

// Holding returns the confirmed reservations of the room that end after the
// instant, in the order of (start, id).
func (s reservations) Holding(_ context.Context, room domain.RoomID, after time.Time) ([]app.Versioned, error) {
	var holding []app.Versioned
	for _, stored := range s.tx.state.rows {
		r := stored.reservation
		if r.Room() == room && r.Status() == domain.StatusConfirmed && r.Period().End.After(after) {
			holding = append(holding, app.Versioned{Reservation: r, Version: stored.version})
		}
	}
	slices.SortFunc(holding, func(a, b app.Versioned) int { return compare(a.Reservation, b.Reservation) })
	return holding, nil
}

// DueForReminder returns the confirmed reservations that start after now and
// no later than until, whose organizer was not reminded of that start, in the
// order of (start, id), limit of them at most.
func (s reservations) DueForReminder(_ context.Context, now, until time.Time, limit int) ([]app.Versioned, error) {
	var due []app.Versioned
	for _, stored := range s.tx.state.rows {
		r := stored.reservation
		start := r.Period().Start
		if r.Status() == domain.StatusConfirmed && start.After(now) && !start.After(until) && !r.RemindedFor().Equal(start) {
			due = append(due, app.Versioned{Reservation: r, Version: stored.version})
		}
	}
	slices.SortFunc(due, func(a, b app.Versioned) int { return compare(a.Reservation, b.Reservation) })
	if len(due) > limit {
		due = due[:limit]
	}
	return due, nil
}

// rooms implements app.RoomStore over a transaction. One transaction runs at
// a time, so a hold and a lock wait for nothing.
type rooms struct{ tx *tx }

// Hold returns when the room was retired, or the zero time.
func (s rooms) Hold(_ context.Context, room domain.RoomID) (time.Time, error) {
	return s.tx.state.retired[room], nil
}

// Retire records the retirement of the room, unless it is recorded already.
func (s rooms) Retire(_ context.Context, room domain.RoomID, retiredAt, _ time.Time) error {
	if err := s.tx.write(); err != nil {
		return err
	}
	if _, ok := s.tx.state.retired[room]; ok {
		return nil
	}
	if s.tx.state.retired == nil {
		s.tx.state.retired = map[domain.RoomID]time.Time{}
	}
	s.tx.state.retired[room] = retiredAt
	return nil
}

// usage implements app.UsageStore over a transaction, by the rule of the
// domain (domain.UsageOf), which the store of the service computes in the
// database.
type usage struct{ tx *tx }

// Summarize writes the usage of the days from from up to until, of the
// reservations of the transaction, as the database would.
func (s usage) Summarize(_ context.Context, from, until, at time.Time) (app.UsageWrites, error) {
	if err := s.tx.write(); err != nil {
		return app.UsageWrites{}, err
	}
	all := make([]domain.Reservation, 0, len(s.tx.state.rows))
	for _, stored := range s.tx.state.rows {
		all = append(all, stored.reservation)
	}
	if s.tx.state.usage == nil {
		s.tx.state.usage = map[usageKey]Usage{}
	}
	var writes app.UsageWrites
	fresh := map[usageKey]bool{}
	for _, u := range domain.UsageOf(all, from, until) {
		k := usageKey{day: u.Day, room: u.Room}
		fresh[k] = true
		if old, ok := s.tx.state.usage[k]; ok && old.Reservations == u.Reservations && old.Minutes == u.Minutes {
			continue
		}
		s.tx.state.usage[k] = Usage{RoomUsage: u, SummarizedAt: at}
		writes.Written++
	}
	for k := range s.tx.state.usage {
		if !k.day.Before(from) && k.day.Before(until) && !fresh[k] {
			delete(s.tx.state.usage, k)
			writes.Removed++
		}
	}
	return writes, nil
}

// keys implements app.KeyStore over a transaction.
type keys struct{ tx *tx }

// Find returns the idempotency key, or app.ErrNotFound.
func (s keys) Find(_ context.Context, key string) (app.IdempotencyKey, error) {
	stored, ok := s.tx.state.keys[key]
	if !ok {
		return app.IdempotencyKey{}, app.ErrNotFound
	}
	return stored, nil
}

// Add stores the idempotency key, and refuses one that the store holds.
func (s keys) Add(_ context.Context, key app.IdempotencyKey, _ time.Time) error {
	if err := s.tx.write(); err != nil {
		return err
	}
	if _, taken := s.tx.state.keys[key.Key]; taken {
		return app.ErrKeyTaken
	}
	if s.tx.state.keys == nil {
		s.tx.state.keys = map[string]app.IdempotencyKey{}
	}
	s.tx.state.keys[key.Key] = key
	return nil
}

// events implements app.EventStore over a transaction.
type events struct{ tx *tx }

// Add stores the envelopes of a change, and refuses one that is not valid,
// as the database would.
func (s events) Add(_ context.Context, envelopes []event.Envelope, _ time.Time) error {
	if err := s.tx.write(); err != nil {
		return err
	}
	for _, e := range envelopes {
		if err := e.Validate(); err != nil {
			return fmt.Errorf("apptest: %w", err)
		}
	}
	s.tx.state.events = append(s.tx.state.events, envelopes...)
	return nil
}

// mappingTime is the time of every envelope of Mapping.
var mappingTime = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

// Mapping implements app.EventMapping in memory, for the use cases over a
// Store (Store.Mapping). It knows nothing of the published contract: it makes
// one envelope for each domain event, whose type is "apptest." and the Go
// type of the domain event, whose subject is "apptest", and whose sequence
// is the version that the use case gave it, and it keeps the domain event by
// the fact id of the envelope. Fail makes it fail, as the mapping of the
// service does for a domain event that it has no case for.
type Mapping struct {
	mu     sync.Mutex
	events map[uuid.UUID]domain.Event
	err    error
}

var _ app.EventMapping = (*Mapping)(nil)

// Fail makes every call of Envelopes from now on return err; nil ends the
// failure.
func (m *Mapping) Fail(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
}

// Envelopes returns one envelope for each domain event, with version as its
// sequence.
func (m *Mapping) Envelopes(events []domain.Event, version app.Version) ([]event.Envelope, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	out := make([]event.Envelope, 0, len(events))
	for _, e := range events {
		factID, id := uuid.New(), uuid.New()
		envelope, err := event.New(id, factID, event.Source("apptest"), fmt.Sprintf("apptest.%T", e), "apptest",
			event.Sequence(int64(version)), mappingTime, struct{}{})
		if err != nil {
			return nil, fmt.Errorf("apptest: %w", err)
		}
		if m.events == nil {
			m.events = map[uuid.UUID]domain.Event{}
		}
		m.events[factID] = e
		out = append(out, envelope)
	}
	return out, nil
}

// eventOf returns the domain event of an envelope that the mapping made, or
// nil.
func (m *Mapping) eventOf(e event.Envelope) domain.Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.events[e.FactID]
}

// Rooms implements app.RoomDirectory over a fixed set of rooms. Fail makes
// every lookup fail, as when Facility does not answer, and Asked counts the
// lookups, each of which would be a call of Facility.
type Rooms struct {
	mu    sync.Mutex
	rooms map[domain.RoomID]domain.Room
	err   error
	asked int
}

var _ app.RoomDirectory = (*Rooms)(nil)

// NewRooms returns a directory of the given rooms.
func NewRooms(rooms ...domain.Room) *Rooms {
	d := &Rooms{rooms: map[domain.RoomID]domain.Room{}}
	for _, room := range rooms {
		d.rooms[room.ID] = room
	}
	return d
}

// Retire makes the directory answer for the room from now on as Facility
// answers for a room that was retired at the instant.
func (d *Rooms) Retire(id domain.RoomID, at time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	room := d.rooms[id]
	room.RetiredAt = at
	d.rooms[id] = room
}

// Fail makes every lookup from now on return err; nil ends the failure.
func (d *Rooms) Fail(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.err = err
}

// Asked returns how often the directory was asked for a room, failed
// lookups included.
func (d *Rooms) Asked() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.asked
}

// Room returns the room with the id, or app.ErrUnknownRoom.
func (d *Rooms) Room(_ context.Context, id domain.RoomID) (domain.Room, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked++
	if d.err != nil {
		return domain.Room{}, d.err
	}
	room, ok := d.rooms[id]
	if !ok {
		return domain.Room{}, app.ErrUnknownRoom
	}
	return room, nil
}

// Clock implements app.Clock with a time that only the test moves.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

var _ app.Clock = (*Clock)(nil)

// NewClock returns a clock that shows now.
func NewClock(now time.Time) *Clock {
	return &Clock{now: now}
}

// Now returns the time that the clock shows.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Set moves the clock to now.
func (c *Clock) Set(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

// IDs implements app.IDGenerator with ids that count up from 1, in the
// layout of a UUID version 7, so that a test can tell them apart and knows
// their order.
type IDs struct {
	mu   sync.Mutex
	last uint64
}

var _ app.IDGenerator = (*IDs)(nil)

// NewReservationID returns the next id.
func (g *IDs) NewReservationID() (domain.ReservationID, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.last++
	return ID(g.last), nil
}

// ID returns the n-th id that IDs makes.
func ID(n uint64) domain.ReservationID {
	var id domain.ReservationID
	id[6] = 0x70                                // version 7
	binary.BigEndian.PutUint64(id[8:], n|1<<63) // variant of RFC 9562
	return id
}
