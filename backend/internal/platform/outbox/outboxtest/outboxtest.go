// Package outboxtest holds fakes of the ports of package outbox, for tests of
// the relay and of the code that runs one.
package outboxtest

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/outbox"
)

// Source is an outbox in memory. It keeps the contract of outbox.Source,
// the order of the events of a subject included, except that it has no
// second relay to leave events to. The order in which Add stored the events
// stands for the order of their ids.
type Source struct {
	mu     sync.Mutex
	events []stored
	// Err, when set, is what Drain, Prune, and Oldest return, as an outbox
	// whose database is away.
	Err error
	// Now gives the instant that Drain marks events with. Default: time.Now.
	Now func() time.Time
}

type stored struct {
	event       event.Envelope
	publishedAt time.Time
}

var _ outbox.Source = (*Source)(nil)

// Add puts events into the outbox, as a transaction of the context would.
func (s *Source) Add(events ...event.Envelope) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range events {
		s.events = append(s.events, stored{event: e})
	}
}

// Pending returns the ids of the events that are not published, the oldest
// first.
func (s *Source) Pending() []uuid.UUID {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []uuid.UUID
	for _, e := range s.events {
		if e.publishedAt.IsZero() {
			ids = append(ids, e.event.ID)
		}
	}
	return ids
}

// Len returns the number of events in the outbox, published or not.
func (s *Source) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.events)
}

// Drain implements outbox.Source.
func (s *Source) Drain(ctx context.Context, limit int, publish func(context.Context, event.Envelope) error) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return 0, s.Err
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	// The events that wait, and that no earlier event of their subject holds
	// up, are chosen before any is published, as the query of an outbox in a
	// database chooses them from the rows that are committed.
	var taken []int
	for i := range s.events {
		if len(taken) == limit {
			break
		}
		if s.waits(i) && !s.heldUp(i) {
			taken = append(taken, i)
		}
	}
	published := 0
	for _, i := range taken {
		if err := publish(ctx, s.events[i].event); err != nil {
			continue
		}
		s.events[i].publishedAt = now()
		published++
	}
	return published, nil
}

// waits reports whether the event at i is not published.
func (s *Source) waits(i int) bool {
	return s.events[i].publishedAt.IsZero()
}

// heldUp reports whether an earlier event of the subject of the event at i
// waits: one with a lower sequence, or with the same sequence and stored
// before it. A sequence has a fixed number of digits, so the order of two
// sequences as strings is the order of their versions.
func (s *Source) heldUp(i int) bool {
	e := s.events[i].event
	for j, other := range s.events {
		if j == i || !s.waits(j) || other.event.Subject != e.Subject {
			continue
		}
		if other.event.Sequence < e.Sequence || (other.event.Sequence == e.Sequence && j < i) {
			return true
		}
	}
	return false
}

// Oldest implements outbox.Source: the time of the first event that waits,
// which stands for the time at which its change was stored.
func (s *Source) Oldest(context.Context) (time.Time, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return time.Time{}, false, s.Err
	}
	for _, e := range s.events {
		if e.publishedAt.IsZero() {
			return e.event.Time, true, nil
		}
	}
	return time.Time{}, false, nil
}

// Prune implements outbox.Source.
func (s *Source) Prune(_ context.Context, before time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return 0, s.Err
	}
	kept := s.events[:0]
	var n int64
	for _, e := range s.events {
		if !e.publishedAt.IsZero() && e.publishedAt.Before(before) {
			n++
			continue
		}
		kept = append(kept, e)
	}
	s.events = kept
	return n, nil
}

// Publisher is a broker in memory: it keeps what it was handed.
type Publisher struct {
	mu        sync.Mutex
	published []event.Envelope
	// Refuse, when set, decides which events the broker refuses.
	Refuse func(e event.Envelope) bool
}

var _ outbox.Publisher = (*Publisher)(nil)

// ErrRefused is what Publish returns for an event that Refuse selects.
var ErrRefused = errors.New("the broker refused the event")

// Publish implements outbox.Publisher.
func (p *Publisher) Publish(_ context.Context, e event.Envelope) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Refuse != nil && p.Refuse(e) {
		return ErrRefused
	}
	p.published = append(p.published, e)
	return nil
}

// Published returns the events that the broker took, in the order of their
// arrival.
func (p *Publisher) Published() []event.Envelope {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]event.Envelope(nil), p.published...)
}
