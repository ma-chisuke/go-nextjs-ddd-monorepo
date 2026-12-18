package outbox_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/event"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/logging"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/outbox"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/outbox/outboxtest"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/telemetry/telemetrytest"
)

// events returns n events, each about a subject of its own.
func events(t *testing.T, n int) []event.Envelope {
	t.Helper()
	made := make([]event.Envelope, n)
	for i := range made {
		made[i] = newEvent(t, uuid.NewString(), 1)
	}
	return made
}

// history returns an event about the subject for each version, in the order
// of the versions given.
func history(t *testing.T, subject string, versions ...int64) []event.Envelope {
	t.Helper()
	made := make([]event.Envelope, len(versions))
	for i, v := range versions {
		made[i] = newEvent(t, subject, v)
	}
	return made
}

func newEvent(t *testing.T, subject string, version int64) event.Envelope {
	t.Helper()
	e, err := event.New(uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), event.Source("reservation"),
		event.Type("reservation", "ReservationConfirmed", 1), subject, event.Sequence(version), time.Now(), map[string]int64{"version": version})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func ids(events []event.Envelope) []uuid.UUID {
	out := make([]uuid.UUID, len(events))
	for i, e := range events {
		out[i] = e.ID
	}
	return out
}

func relay(source outbox.Source, publisher outbox.Publisher, log *bytes.Buffer, now func() time.Time, config outbox.Config) *outbox.Relay {
	return outbox.NewRelay(source, publisher, slog.New(logging.Traced(slog.NewJSONHandler(log, nil))), now, config)
}

func TestFlushPublishesEveryWaitingEventInOrder(t *testing.T) {
	source, publisher := &outboxtest.Source{}, &outboxtest.Publisher{}
	waiting := events(t, 7)
	source.Add(waiting...)
	var log bytes.Buffer
	// A batch smaller than the outbox, so that Flush needs several.
	n, err := relay(source, publisher, &log, time.Now, outbox.Config{Batch: 3}).Flush(t.Context())
	if err != nil || n != 7 {
		t.Fatalf("Flush = %d, %v, want 7, nil", n, err)
	}
	if got := ids(publisher.Published()); !slices.Equal(got, ids(waiting)) {
		t.Errorf("published %v, want %v", got, ids(waiting))
	}
	if pending := source.Pending(); len(pending) > 0 {
		t.Errorf("%d events still wait", len(pending))
	}
	if n, err := relay(source, publisher, &log, time.Now, outbox.Config{}).Flush(t.Context()); err != nil || n != 0 {
		t.Errorf("a second Flush = %d, %v, want 0, nil: an event must not be published twice", n, err)
	}
}

// Each line of the relay about an event names its envelope by the fields of
// TPL-0035: the id and the type of the envelope, and the id of its fact.
func TestTheLinesOfAnEventNameItsEnvelope(t *testing.T) {
	source, publisher := &outboxtest.Source{}, &outboxtest.Publisher{}
	published, refused := newEvent(t, "a", 1), newEvent(t, "b", 1)
	source.Add(published, refused)
	publisher.Refuse = func(e event.Envelope) bool { return e.ID == refused.ID }
	var log bytes.Buffer
	if _, err := relay(source, publisher, &log, time.Now, outbox.Config{}).Flush(t.Context()); !errors.Is(err, outboxtest.ErrRefused) {
		t.Fatalf("Flush returned %v, want the error of the broker", err)
	}
	want := map[string]event.Envelope{"an event was published": published, "an event was not published and stays in the outbox": refused}
	for line := range strings.Lines(log.String()) {
		var fields map[string]any
		if err := json.Unmarshal([]byte(line), &fields); err != nil {
			t.Fatal(err)
		}
		msg, _ := fields["msg"].(string)
		e, ok := want[msg]
		if !ok {
			continue
		}
		delete(want, msg)
		if fields[logging.EventIDKey] != e.ID.String() || fields[logging.EventTypeKey] != e.Type || fields[logging.FactIDKey] != e.FactID.String() {
			t.Errorf("the line %q names %v, %v, and %v, want the event %s of the type %s and the fact %s", msg,
				fields[logging.EventIDKey], fields[logging.EventTypeKey], fields[logging.FactIDKey], e.ID, e.Type, e.FactID)
		}
	}
	for msg := range want {
		t.Errorf("the log has no line %q:\n%s", msg, log.String())
	}
}

func TestFlushLeavesARefusedEventInTheOutbox(t *testing.T) {
	source, publisher := &outboxtest.Source{}, &outboxtest.Publisher{}
	waiting := events(t, 3)
	source.Add(waiting...)
	publisher.Refuse = func(e event.Envelope) bool { return e.ID == waiting[1].ID }
	var log bytes.Buffer
	r := relay(source, publisher, &log, time.Now, outbox.Config{})

	n, err := r.Flush(t.Context())
	if n != 2 || !errors.Is(err, outboxtest.ErrRefused) {
		t.Fatalf("Flush = %d, %v, want 2 and the error of the broker", n, err)
	}
	if pending := source.Pending(); !slices.Equal(pending, []uuid.UUID{waiting[1].ID}) {
		t.Errorf("pending = %v, want the refused event alone", pending)
	}
	if !strings.Contains(log.String(), waiting[1].ID.String()) {
		t.Errorf("the log does not name the refused event: %s", log.String())
	}

	// The broker takes it later: the event is published then, once.
	publisher.Refuse = nil
	if n, err := r.Flush(t.Context()); err != nil || n != 1 {
		t.Fatalf("the next Flush = %d, %v, want 1, nil", n, err)
	}
	want := []uuid.UUID{waiting[0].ID, waiting[2].ID, waiting[1].ID}
	if got := ids(publisher.Published()); !slices.Equal(got, want) {
		t.Errorf("published %v, want %v", got, want)
	}
}

func TestFlushStopsWhenABatchIsFullOfRefusedEvents(t *testing.T) {
	source, publisher := &outboxtest.Source{}, &outboxtest.Publisher{}
	source.Add(events(t, 4)...)
	publisher.Refuse = func(event.Envelope) bool { return true }
	var log bytes.Buffer
	n, err := relay(source, publisher, &log, time.Now, outbox.Config{Batch: 2}).Flush(t.Context())
	if n != 0 || err == nil {
		t.Fatalf("Flush = %d, %v, want 0 and an error", n, err)
	}
	if len(source.Pending()) != 4 {
		t.Errorf("pending = %d, want 4", len(source.Pending()))
	}
}

// An event that the broker refuses holds up the later events of its subject,
// and no other event. Once the broker takes it, one Flush publishes the
// events of the subject in their order, one batch after another.
func TestFlushKeepsTheOrderOfASubject(t *testing.T) {
	source, publisher := &outboxtest.Source{}, &outboxtest.Publisher{}
	a := history(t, "reservation-a", 1, 2, 3)
	b := history(t, "reservation-b", 1)
	source.Add(a[0], b[0], a[1], a[2])
	publisher.Refuse = func(e event.Envelope) bool { return e.ID == a[0].ID }
	var log bytes.Buffer
	r := relay(source, publisher, &log, time.Now, outbox.Config{})

	n, err := r.Flush(t.Context())
	if n != 1 || !errors.Is(err, outboxtest.ErrRefused) {
		t.Fatalf("Flush = %d, %v, want 1 and the error of the broker", n, err)
	}
	if got := ids(publisher.Published()); !slices.Equal(got, ids(b)) {
		t.Errorf("published %v, want the event of the other subject %v alone", got, ids(b))
	}
	if pending := source.Pending(); !slices.Equal(pending, ids(a)) {
		t.Errorf("pending = %v, want the three events of the refused subject %v", pending, ids(a))
	}
	for _, later := range a[1:] {
		if strings.Contains(log.String(), later.ID.String()) {
			t.Errorf("the relay tried the event %s while an earlier event of its subject waited:\n%s", later.ID, log.String())
		}
	}

	publisher.Refuse = nil
	if n, err := r.Flush(t.Context()); err != nil || n != 3 {
		t.Fatalf("the next Flush = %d, %v, want 3, nil", n, err)
	}
	want := append(ids(b), ids(a)...)
	if got := ids(publisher.Published()); !slices.Equal(got, want) {
		t.Errorf("published %v, want %v", got, want)
	}
}

// The sequence orders the events of a subject, not the order in which they
// were stored: the ids of two tasks whose clocks differ may say the opposite.
// Events with the same sequence, such as two events of one change, keep the
// order in which they were stored.
func TestFlushPublishesASubjectInTheOrderOfItsSequence(t *testing.T) {
	source, publisher := &outboxtest.Source{}, &outboxtest.Publisher{}
	stored := history(t, "reservation-a", 3, 2, 1, 2)
	source.Add(stored...)
	var log bytes.Buffer
	if n, err := relay(source, publisher, &log, time.Now, outbox.Config{}).Flush(t.Context()); err != nil || n != 4 {
		t.Fatalf("Flush = %d, %v, want 4, nil", n, err)
	}
	want := ids([]event.Envelope{stored[2], stored[1], stored[3], stored[0]})
	if got := ids(publisher.Published()); !slices.Equal(got, want) {
		t.Errorf("published %v, want %v", got, want)
	}
}

func TestFlushReturnsTheErrorOfTheOutbox(t *testing.T) {
	away := errors.New("the database is away")
	source, publisher := &outboxtest.Source{Err: away}, &outboxtest.Publisher{}
	var log bytes.Buffer
	if _, err := relay(source, publisher, &log, time.Now, outbox.Config{}).Flush(t.Context()); !errors.Is(err, away) {
		t.Errorf("Flush = %v, want the error of the outbox", err)
	}
}

func TestRunPublishesWhatArrivesAndRemovesOldEvents(t *testing.T) {
	now := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	source, publisher := &outboxtest.Source{}, &outboxtest.Publisher{}
	// One event was published eight days ago, one yesterday.
	old := events(t, 2)
	source.Now = func() time.Time { return now.Add(-8 * 24 * time.Hour) }
	source.Add(old[0])
	var log bytes.Buffer
	if _, err := relay(source, publisher, &log, time.Now, outbox.Config{}).Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	source.Now = func() time.Time { return now.Add(-24 * time.Hour) }
	source.Add(old[1])
	if _, err := relay(source, publisher, &log, time.Now, outbox.Config{}).Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	source.Now = func() time.Time { return now }

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	r := relay(source, publisher, &log, func() time.Time { return now }, outbox.Config{Interval: time.Millisecond})
	go func() { done <- r.Run(ctx) }()

	arriving := events(t, 2)
	source.Add(arriving...)
	// The relay publishes the two events, and removes the event of eight days
	// ago; the three younger ones stay. It removes old events after it
	// published what waited, so the test waits for both before it stops the
	// relay: a relay that is stopped right after publishing removes nothing.
	deadline := time.After(5 * time.Second)
	for len(publisher.Published()) < 4 || source.Len() != 3 {
		select {
		case <-deadline:
			t.Fatalf("the relay published %d events, want 4, and the outbox holds %d, want 3",
				len(publisher.Published()), source.Len())
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("Run = %v, want nil after the cancellation", err)
	}
	if source.Len() != 3 {
		t.Errorf("the outbox holds %d events after the relay stopped, want 3", source.Len())
	}
}

func TestRunKeepsGoingWhenTheOutboxFails(t *testing.T) {
	source, publisher := &outboxtest.Source{Err: errors.New("the database is away")}, &outboxtest.Publisher{}
	var log bytes.Buffer
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := relay(source, publisher, &log, time.Now, outbox.Config{Interval: time.Millisecond}).Run(ctx); err != nil {
		t.Errorf("Run = %v, want nil", err)
	}
	if !strings.Contains(log.String(), "the database is away") {
		t.Errorf("the failure was not logged: %s", log.String())
	}
}

// waited returns the value of the gauge of the outbox that the test process
// reports now, and false when it reports none.
func waited(t *testing.T) (float64, bool) {
	t.Helper()
	m, ok := telemetrytest.Metric(t, telemetry.OutboxAgeMetric)
	if !ok {
		return 0, false
	}
	gauge, ok := m.Data.(metricdata.Gauge[float64])
	if !ok || m.Unit != "s" {
		t.Fatalf("%s is a %T in %q, want a gauge of float64 in seconds", m.Name, m.Data, m.Unit)
	}
	if len(gauge.DataPoints) != 1 {
		t.Fatalf("the gauge has %d data points, want 1", len(gauge.DataPoints))
	}
	if attrs := gauge.DataPoints[0].Attributes; attrs.Len() != 0 {
		t.Errorf("the gauge has the attributes %v, want none", attrs.ToSlice())
	}
	return gauge.DataPoints[0].Value, true
}

// While the relay runs, the gauge of the outbox tells how long the oldest
// event that waits has waited, 0 once none waits, and nothing once the
// relay stopped (TPL-0035).
func TestTheGaugeTellsHowLongTheOldestEventWaited(t *testing.T) {
	telemetrytest.Install()
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	older, newer := newEvent(t, "a", 1), newEvent(t, "b", 1)
	older.Time, newer.Time = now.Add(-90*time.Second), now.Add(-10*time.Second)
	source := &outboxtest.Source{}
	source.Add(older, newer)
	var refusing atomic.Bool
	refusing.Store(true)
	asked := make(chan struct{}, 1)
	publisher := &outboxtest.Publisher{Refuse: func(event.Envelope) bool {
		select {
		case asked <- struct{}{}:
		default:
		}
		return refusing.Load()
	}}
	var log bytes.Buffer
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- relay(source, publisher, &log, func() time.Time { return now }, outbox.Config{Interval: time.Millisecond}).Run(ctx)
	}()
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the relay did not try to publish")
	}

	if got, ok := waited(t); !ok || got != 90 {
		t.Errorf("the gauge reports %v, %t while the broker refuses, want 90 seconds", got, ok)
	}
	refusing.Store(false)
	deadline := time.After(5 * time.Second)
	for len(source.Pending()) > 0 {
		select {
		case <-deadline:
			t.Fatalf("the relay left %d events in the outbox", len(source.Pending()))
		case <-time.After(time.Millisecond):
		}
	}
	if got, ok := waited(t); !ok || got != 0 {
		t.Errorf("the gauge reports %v, %t once every event left, want 0", got, ok)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run = %v, want nil", err)
	}
	if got, ok := waited(t); ok {
		t.Errorf("the gauge reports %v after the relay stopped, want nothing", got)
	}
}

// When the outbox cannot tell its oldest event, the gauge reports nothing,
// and the relay logs why.
func TestTheGaugeReportsNothingWhenTheOutboxIsAway(t *testing.T) {
	telemetrytest.Install()
	source := &outboxtest.Source{Err: errors.New("the database is away")}
	var log syncBuffer
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- outbox.NewRelay(source, &outboxtest.Publisher{}, slog.New(slog.NewJSONHandler(&log, nil)), time.Now,
			outbox.Config{Interval: time.Millisecond}).Run(ctx)
	}()
	deadline := time.After(5 * time.Second)
	for !strings.Contains(log.String(), "the relay could not publish the outbox") {
		select {
		case <-deadline:
			t.Fatalf("the relay did not run:\n%s", log.String())
		case <-time.After(time.Millisecond):
		}
	}
	if got, ok := waited(t); ok {
		t.Errorf("the gauge reports %v while the outbox is away, want nothing", got)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run = %v, want nil", err)
	}
	if !strings.Contains(log.String(), `"msg":"the relay could not read the age of the oldest event","error":"the database is away"`) {
		t.Errorf("the log does not say why the gauge reports nothing:\n%s", log.String())
	}
}

// syncBuffer is a buffer that a relay writes in while the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// The relay publishes each event in a span of its own, a child of the span
// that recorded the event, whose status tells whether the broker took it;
// an event without a trace is published in a new one (TPL-0035).
func TestFlushPublishesEachEventInTheSpanOfItsTrace(t *testing.T) {
	source, publisher := &outboxtest.Source{}, &outboxtest.Publisher{}
	_, recording := telemetrytest.Start(t, "a request")
	recording.End()
	traced, refused, untraced := newEvent(t, "a", 1), newEvent(t, "b", 1), newEvent(t, "c", 1)
	traceParent := "00-" + recording.SpanContext().TraceID().String() + "-" + recording.SpanContext().SpanID().String() + "-01"
	traced.TraceParent, refused.TraceParent = traceParent, traceParent
	source.Add(traced, refused, untraced)
	publisher.Refuse = func(e event.Envelope) bool { return e.ID == refused.ID }
	var log bytes.Buffer
	if _, err := relay(source, publisher, &log, time.Now, outbox.Config{}).Flush(t.Context()); !errors.Is(err, outboxtest.ErrRefused) {
		t.Fatalf("Flush returned %v, want the error of the broker", err)
	}

	spans := telemetrytest.Named(recording.SpanContext().TraceID(), "publish reservation.ReservationConfirmed.v1")
	if len(spans) != 2 {
		t.Fatalf("the trace of the request has %d spans of a publication, want 2", len(spans))
	}
	for _, s := range spans {
		if s.Parent.SpanID() != recording.SpanContext().SpanID() {
			t.Errorf("a span of a publication has the parent %s, want %s", s.Parent.SpanID(), recording.SpanContext().SpanID())
		}
	}
	if spans[0].Status.Code != codes.Unset || spans[1].Status.Code != codes.Error {
		t.Errorf("the spans have the status %v and %v, want unset, and an error for the refused event", spans[0].Status, spans[1].Status)
	}
	if got := publisher.Published(); len(got) != 2 || got[0].TraceParent != traceParent || got[1].TraceParent != "" {
		t.Errorf("the published events carry %v, want the traceparent of the request as it was recorded", got)
	}
	if !strings.Contains(log.String(), `"trace_id":"`+recording.SpanContext().TraceID().String()+`"`) {
		t.Errorf("the log of the relay does not carry the trace of the request: %s", log.String())
	}
}
