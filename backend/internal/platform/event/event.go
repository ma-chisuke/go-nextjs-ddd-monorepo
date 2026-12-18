// Package event holds the envelope of integration events: the facts that one
// bounded context publishes for the others (TPL-0013). The envelope is
// CloudEvents 1.0 in JSON, with the extension attributes sequence, factid,
// and traceparent (TPL-0031), and the JSON Schema of each type of event in
// contracts/events/<context>/ defines its data.
//
// A context publishes an event by writing it to its outbox (package outbox),
// and handles the events of another context with a Handler. Neither side
// knows the broker between them.
package event

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
)

// The values that every envelope of this system carries.
const (
	// SpecVersion is the version of CloudEvents.
	SpecVersion = "1.0"
	// DataContentType is the media type of the data of an event.
	DataContentType = "application/json"
)

// The forms of the extension attributes.
var (
	// sequenceForm is the form of a sequence: a version from 1, in as many
	// decimal digits as the largest int64 has.
	sequenceForm = regexp.MustCompile(`^[0-9]{19}$`)
	// zeroSequence is the sequence of version 0, which no change gives.
	zeroSequence = Sequence(0)
	// traceParentForm is the form of a W3C traceparent: a version, the id of
	// the trace, the id of the parent, and the flags, in lower case
	// hexadecimal. A later version of the form may append fields.
	traceParentForm = regexp.MustCompile(`^[0-9a-f]{2}-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}(-.*)?$`)
)

// Envelope is one integration event: the CloudEvents attributes that this
// system uses, and the data of the event.
type Envelope struct {
	// SpecVersion is always SpecVersion.
	SpecVersion string `json:"specversion"`
	// ID identifies this envelope: a UUID version 7 (TPL-0012). An envelope
	// that is delivered twice keeps its id.
	ID uuid.UUID `json:"id"`
	// Source names the context that published the event (Source).
	Source string `json:"source"`
	// Type names the event and the version of its data (Type).
	Type string `json:"type"`
	// Time is when the change that the event reports happened, for a person
	// who reads it. No rule compares two of them: Sequence gives the order.
	Time time.Time `json:"time"`
	// Subject is the id of the thing that the event is about, such as the
	// reservation. Sequence counts the changes of it.
	Subject string `json:"subject"`
	// DataContentType is always DataContentType.
	DataContentType string `json:"datacontenttype"`
	// Sequence is the version of the aggregate that Subject names, after the
	// change that the event reports (Sequence): the extension attribute
	// sequence of CloudEvents, which orders events as strings. CloudEvents
	// orders the sequences of one source; this system orders those of one
	// subject, so a consumer that keeps state compares the sequences of a
	// subject, and drops an event whose sequence is lower than the one that
	// it holds.
	Sequence string `json:"sequence"`
	// FactID identifies the fact that the event reports: a UUID version 7.
	// Every envelope of one fact carries the same fact id, such as the two
	// versions of an event, while each has an ID of its own.
	FactID uuid.UUID `json:"factid"`
	// TraceParent is the W3C trace context of the request that caused the
	// change, the extension attribute traceparent of CloudEvents: the store
	// that records the event for the outbox writes it, and the relay and each
	// consumer continue its trace (TPL-0035). It is empty when the change
	// came from no trace.
	TraceParent string `json:"traceparent,omitempty"`
	// Data is what happened, as the JSON Schema of Type defines it.
	Data json.RawMessage `json:"data"`
}

// Handler handles one event of another context. It returns nil when the event
// is handled, also when its fact was handled before: the event is then gone.
// On an error the event comes again later, and after a number of attempts the
// broker sets it aside in the dead-letter queue of the consumer. Delivery is
// at least once, so a handler must be idempotent: it records the fact of each
// event that it handled in the inbox of its context, and skips a fact that is
// there (TPL-0031). A handler answers an event of a type that it does not read
// with an error, so that the event ends in the dead-letter queue, where a
// person finds it: such an event means that the subscription of the consumer
// and its code disagree.
type Handler func(ctx context.Context, e Envelope) error

// Fact is the fact that an envelope reports, as the inbox of a consumer
// records it (TPL-0031).
type Fact struct {
	// ID is the fact id of the envelope. Every envelope of the fact carries
	// it, so a consumer deduplicates by it.
	ID uuid.UUID
	// EventID and EventType are the id and the type of the envelope that
	// brought the fact, for a person who reads the record.
	EventID   uuid.UUID
	EventType string
}

// Fact returns the fact that e reports.
func (e Envelope) Fact() Fact {
	return Fact{ID: e.FactID, EventID: e.ID, EventType: e.Type}
}

// Source returns the source of the events of a context, such as
// "/contexts/reservation".
func Source(contextName string) string {
	return "/contexts/" + contextName
}

// Type returns the type of an event, such as
// "reservation.ReservationConfirmed.v1". The JSON Schema of its data is
// contracts/events/<contextName>/<name>.v<version>.json.
func Type(contextName, name string, version int) string {
	return fmt.Sprintf("%s.%s.v%d", contextName, name, version)
}

// Sequence returns the sequence of a version of an aggregate, such as
// "0000000000000000003" for version 3. The leading zeros make the order of
// two sequences as strings the order of their versions, as the sequence
// extension of CloudEvents asks. A version is 1 or more: Validate refuses
// the sequence of any other.
func Sequence(version int64) string {
	return fmt.Sprintf("%019d", version)
}

// New returns the envelope of an event with data marshaled as JSON. id is
// the id of the envelope and factID the id of the fact that it reports, and
// sequence is the version of the subject after the change (Sequence).
func New(id, factID uuid.UUID, source, eventType, subject, sequence string, at time.Time, data any) (Envelope, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return Envelope{}, fmt.Errorf("event %s: data: %w", eventType, err)
	}
	e := Envelope{
		SpecVersion:     SpecVersion,
		ID:              id,
		Source:          source,
		Type:            eventType,
		Time:            at.UTC(),
		Subject:         subject,
		DataContentType: DataContentType,
		Sequence:        sequence,
		FactID:          factID,
		Data:            raw,
	}
	if err := e.Validate(); err != nil {
		return Envelope{}, err
	}
	return e, nil
}

// Parse reads an envelope from JSON and validates it. A traceparent that is
// not a W3C trace context is dropped, not refused: the trace is no part of
// the fact, and the consumer handles the event in a new trace (TPL-0035).
func Parse(raw []byte) (Envelope, error) {
	var e Envelope
	if err := json.Unmarshal(raw, &e); err != nil {
		return Envelope{}, fmt.Errorf("event: not an envelope: %w", err)
	}
	if !traceParentForm.MatchString(e.TraceParent) {
		e.TraceParent = ""
	}
	if err := e.Validate(); err != nil {
		return Envelope{}, err
	}
	return e, nil
}

// Validate reports what keeps e from being an envelope of this system. It
// does not look into the data: the JSON Schema of the type does that, in the
// tests of the publisher (eventtest).
func (e Envelope) Validate() error {
	var problems []error
	if e.SpecVersion != SpecVersion {
		problems = append(problems, fmt.Errorf("specversion is %q, want %q", e.SpecVersion, SpecVersion))
	}
	if e.ID == uuid.Nil {
		problems = append(problems, errors.New("id is missing"))
	}
	if e.Source == "" {
		problems = append(problems, errors.New("source is missing"))
	}
	if e.Type == "" {
		problems = append(problems, errors.New("type is missing"))
	}
	if e.Subject == "" {
		problems = append(problems, errors.New("subject is missing"))
	}
	if e.Time.IsZero() {
		problems = append(problems, errors.New("time is missing"))
	}
	if e.DataContentType != DataContentType {
		problems = append(problems, fmt.Errorf("datacontenttype is %q, want %q", e.DataContentType, DataContentType))
	}
	switch {
	case e.Sequence == "":
		problems = append(problems, errors.New("sequence is missing"))
	case !sequenceForm.MatchString(e.Sequence) || e.Sequence == zeroSequence:
		problems = append(problems, fmt.Errorf("sequence is %q, want a version from 1 in 19 digits, such as %q", e.Sequence, Sequence(1)))
	}
	if e.FactID == uuid.Nil {
		problems = append(problems, errors.New("factid is missing"))
	}
	if e.TraceParent != "" && !traceParentForm.MatchString(e.TraceParent) {
		problems = append(problems, fmt.Errorf("traceparent is %q, not a W3C trace context", e.TraceParent))
	}
	if len(e.Data) == 0 || !json.Valid(e.Data) {
		problems = append(problems, errors.New("data is not JSON"))
	}
	if len(problems) > 0 {
		return fmt.Errorf("event: invalid envelope: %w", errors.Join(problems...))
	}
	return nil
}
